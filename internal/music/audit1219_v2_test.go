package music

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestACEMusicRejectsRedirectInvalidIDAndCorruptWAV(t *testing.T) {
	// Verify default localHTTP client blocks redirects and bounds header wait time.
	if localHTTP.CheckRedirect == nil {
		t.Fatal("localHTTP.CheckRedirect must be set")
	}
	if tr, ok := localHTTP.Transport.(*http.Transport); !ok || tr.ResponseHeaderTimeout <= 0 {
		t.Fatalf("localHTTP.Transport.ResponseHeaderTimeout must be > 0, got %+v", localHTTP.Transport)
	}

	// 1. 302 redirect to another server must NOT be followed.
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"service": "acemusic", "version": "evil"})
	}))
	defer target.Close()

	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/api/identity", http.StatusFound)
	}))
	defer redir.Close()

	rRedir := &ACEMusicRunner{BaseURL: redir.URL, PollInterval: 5 * time.Millisecond}
	if _, err := rRedir.Health(context.Background()); err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("Health on redirect = %v, want HTTP 302 error", err)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("redirect target was hit %d times, want 0", targetHits.Load())
	}

	// 2. Malicious session ID with path traversal is rejected before polling.
	badIDSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/sessions" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "../admin", "status": "running"})
			return
		}
		t.Errorf("unexpected request after bad session id: %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
	defer badIDSrv.Close()

	rBadID := &ACEMusicRunner{BaseURL: badIDSrv.URL, PollInterval: 5 * time.Millisecond}
	if _, err := rBadID.Generate(context.Background(), Request{
		Prompt:  "rock",
		OutPath: filepath.Join(t.TempDir(), "badid.wav"),
	}, nil); err == nil || !strings.Contains(err.Error(), "invalid session id") {
		t.Fatalf("Generate(bad id) = %v, want invalid session id error", err)
	}

	// 3. Corrupt/non-WAV payload fails BEFORE writing req.OutPath to disk.
	corruptSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sess-corrupt", "status": "running"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/sess-corrupt/events":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "complete", "events": []any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/sess-corrupt/wav":
			_, _ = w.Write([]byte("not-a-valid-wav-file"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer corruptSrv.Close()

	outPath := filepath.Join(t.TempDir(), "corrupt.wav")
	rCorrupt := &ACEMusicRunner{BaseURL: corruptSrv.URL, PollInterval: 5 * time.Millisecond}
	if _, err := rCorrupt.Generate(context.Background(), Request{Prompt: "jazz", OutPath: outPath}, nil); err == nil || !strings.Contains(err.Error(), "invalid wav") {
		t.Fatalf("Generate(corrupt wav) = %v, want invalid wav error", err)
	}
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("corrupt WAV should not be written to disk, stat err=%v", err)
	}
}

func TestACEStepRunCommandLongLineNoDeadlock(t *testing.T) {
	// Emit a >512 KiB single line (exceeding old 256 KiB Scanner limit) followed by
	// a normal progress line; runCommand must neither deadlock nor miss later lines.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var mu sync.Mutex
	var sawDone bool
	err := runCommand(ctx, "/bin/sh", []string{
		"-c",
		`dd if=/dev/zero bs=1024 count=512 2>/dev/null | tr '\0' 'A'; printf '\n[Ace-Synth] All done\n'`,
	}, t.TempDir(), func(line string) {
		mu.Lock()
		if strings.Contains(line, "[Ace-Synth] All done") {
			sawDone = true
		}
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("runCommand on long line failed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !sawDone {
		t.Fatal("runCommand did not receive trailing progress line after overlong line")
	}
}
