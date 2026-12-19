package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/translate"
)

func TestSafeUploadExtAllowlist(t *testing.T) {
	for _, want := range []struct{ name, ext string }{
		{"clip.wav", ".wav"},
		{"VOICE.MP3", ".mp3"},
		{"meeting.m4a", ".m4a"},
		{"video.MOV", ".mov"},
		{"audio.opus", ".opus"},
		{"playlist.m3u8", ".bin"},
		{"playlist.m3u", ".bin"},
		{"radio.pls", ".bin"},
		{"script.ffconcat", ".bin"},
		{"notes.txt", ".bin"},
		{"noext", ".bin"},
	} {
		if got := SafeUploadExt(want.name); got != want.ext {
			t.Errorf("SafeUploadExt(%q) = %q, want %q", want.name, got, want.ext)
		}
	}

	// End-to-end: uploading evil.m3u8 must save temp file with .bin extension.
	f := newFake(t)
	_, ts := f.server()
	ct, body := multipartFile(t, "evil.m3u8", []byte("RIFFfake"))
	req, _ := http.NewRequest("POST", ts.URL+"/v1/audio/transcriptions", body)
	req.Header.Set("Content-Type", ct)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	f.mu.Lock()
	gotInput := f.transcribed[len(f.transcribed)-1].Input
	f.mu.Unlock()
	if ext := filepath.Ext(gotInput); ext != ".bin" {
		t.Fatalf("uploaded temp file extension = %q (path %q), want .bin", ext, gotInput)
	}
}

func TestAlignRoutesAndLANIsolation(t *testing.T) {
	f := newFake(t)
	f.update(func(f *fakeBackend) {
		f.takes["sec1"] = core.Take{
			ID: "sec1", Text: "Private secret text.", Model: "kokoro", File: "sec1.wav", CreatedAt: time.Now(),
			Render: &core.TakeRender{Words: []core.Word{{Text: "Private", Start: 0, End: 0.5}}},
		}
	})
	s, ts := f.server()
	s.SetKey("as-test-admin-key")
	share, err := s.StartLAN(0)
	if err != nil {
		t.Fatal(err)
	}
	defer s.StopLAN()
	lan := httptest.NewServer(s.LANHandler(share.Port))
	defer lan.Close()

	// 1. All 4 take timestamps/align routes must reject LAN PIN-only with 403.
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/v1/takes/sec1/timestamps", nil},
		{"GET", "/api/takes/sec1/timestamps", nil},
		{"POST", "/v1/takes/sec1/align", map[string]any{"text": "Tampered!", "force": true}},
		{"POST", "/api/takes/sec1/align", map[string]any{"text": "Tampered!", "force": true}},
	} {
		var ae apiErr
		resp := do(t, lan, tc.method, tc.path, tc.body, &ae, HeaderPIN, share.PIN)
		if resp.StatusCode != http.StatusForbidden || ae.Error.Code != CodeUnauthorized {
			t.Errorf("LAN PIN %s %s: status=%d err=%+v, want 403 unauthorized", tc.method, tc.path, resp.StatusCode, ae)
		}
	}

	// 2. POST /v1/audio/align JSON with take_id or audio_path rejects LAN PIN with 403.
	audioPath := filepath.Join(t.TempDir(), "local.wav")
	if err := os.WriteFile(audioPath, []byte("RIFFfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []map[string]any{
		{"take_id": "sec1", "text": "Tampered!", "save_to_take": true, "force": true},
		{"audio_path": audioPath, "text": "Read local file."},
	} {
		var ae apiErr
		resp := do(t, lan, "POST", "/v1/audio/align", payload, &ae, HeaderPIN, share.PIN)
		if resp.StatusCode != http.StatusForbidden || ae.Error.Code != CodeUnauthorized {
			t.Errorf("LAN PIN POST /v1/audio/align %v: status=%d err=%+v, want 403", payload, resp.StatusCode, ae)
		}
	}
	// Verify take text/words were not tampered.
	f.mu.Lock()
	if got := f.takes["sec1"].Render.Words[0].Text; got != "Private" {
		t.Fatalf("take words tampered to %q", got)
	}
	f.mu.Unlock()

	// 3. LAN PIN multipart upload to POST /v1/audio/align still works (consume access, no DB write).
	var mb bytes.Buffer
	mw := multipart.NewWriter(&mb)
	fw, _ := mw.CreateFormFile("file", "clip.wav")
	fw.Write([]byte("RIFFfake"))
	mw.WriteField("text", "Allowed LAN upload.")
	mw.Close()
	req, _ := http.NewRequest("POST", lan.URL+"/v1/audio/align", &mb)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set(HeaderPIN, share.PIN)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("LAN PIN multipart /v1/audio/align: status=%d, want 200", resp.StatusCode)
	}

	// 4. Loopback and LAN+API key can still access admin align routes.
	if r := do(t, ts, "GET", "/v1/takes/sec1/timestamps", nil, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("loopback GET /v1/takes/sec1/timestamps: %d", r.StatusCode)
	}
	if r := do(t, lan, "GET", "/v1/takes/sec1/timestamps", nil, nil, "Authorization", "Bearer as-test-admin-key"); r.StatusCode != http.StatusOK {
		t.Fatalf("LAN key GET /v1/takes/sec1/timestamps: %d", r.StatusCode)
	}
}

func TestLANTranslationsBlocked(t *testing.T) {
	f := newFake(t)
	called := false
	f.update(func(f *fakeBackend) {
		f.translator = func(req translate.Request) (translate.Result, error) {
			called = true
			return translate.Result{Segments: []translate.Translated{{ID: "0", Text: "Hello"}}}, nil
		}
	})
	s, ts := f.server()
	s.SetKey("as-translate-key")
	share, err := s.StartLAN(0)
	if err != nil {
		t.Fatal(err)
	}
	defer s.StopLAN()
	lan := httptest.NewServer(s.LANHandler(share.Port))
	defer lan.Close()

	// LAN PIN cannot call /v1/audio/translations (protects user's cloud LLM quota).
	ct, body := multipartFile(t, "clip.wav", []byte("RIFFfake"))
	req, _ := http.NewRequest("POST", lan.URL+"/v1/audio/translations", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set(HeaderPIN, share.PIN)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var ae apiErr
	json.NewDecoder(resp.Body).Decode(&ae)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || ae.Error.Code != CodeUnauthorized || called {
		t.Fatalf("LAN PIN /v1/audio/translations: status=%d err=%+v called=%v", resp.StatusCode, ae, called)
	}

	// LAN PIN can still call /v1/audio/transcriptions.
	ct, body = multipartFile(t, "clip.wav", []byte("RIFFfake"))
	req, _ = http.NewRequest("POST", lan.URL+"/v1/audio/transcriptions", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set(HeaderPIN, share.PIN)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("LAN PIN /v1/audio/transcriptions: status=%d", resp.StatusCode)
	}

	// Loopback /v1/audio/translations still works.
	ct, body = multipartFile(t, "clip.wav", []byte("RIFFfake"))
	req, _ = http.NewRequest("POST", ts.URL+"/v1/audio/translations", body)
	req.Header.Set("Content-Type", ct)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !called {
		t.Fatalf("loopback /v1/audio/translations: status=%d called=%v", resp.StatusCode, called)
	}
}

func TestFormFileCleansMultipartTempFiles(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	f := newFake(t)
	_, ts := f.server()

	// Stream a >32 MiB multipart body so ParseMultipartForm spills to $TMPDIR/multipart-*.
	const payloadSize = (33 << 20)
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		fw, err := mw.CreateFormFile("file", "big.wav")
		if err == nil {
			chunk := make([]byte, 64<<10)
			for rem := payloadSize; rem > 0; {
				n := min(rem, len(chunk))
				if _, err = fw.Write(chunk[:n]); err != nil {
					break
				}
				rem -= n
			}
		}
		_ = mw.Close()
		_ = pw.Close()
	}()

	req, _ := http.NewRequest("POST", ts.URL+"/v1/audio/transcriptions", pr)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("large upload status=%d", resp.StatusCode)
	}

	leftovers, _ := filepath.Glob(filepath.Join(tmp, "multipart-*"))
	if len(leftovers) != 0 {
		t.Fatalf("leaked multipart temp files: %v", leftovers)
	}
}

func TestWebSocketTTSNoReaderLeakAndShutdownAndIdle(t *testing.T) {
	f := newFake(t)
	s, ts := f.server()
	addr := strings.TrimPrefix(ts.URL, "http://")

	// 1. Flood >8 text frames and close immediately: reader goroutine must exit cleanly.
	baseG := runtime.NumGoroutine()
	for range 5 {
		ws := dialWS(t, addr, "/ws/tts")
		for range 16 {
			ws.send(wsText, []byte(`{"text":""}`))
		}
		ws.c.Close()
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseG+4 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if cur := runtime.NumGoroutine(); cur > baseG+4 {
		t.Fatalf("possible /ws/tts goroutine leak: before=%d after=%d", baseG, cur)
	}

	// 2. Idle timeout closes silent connection.
	oldIdle := setWSIdleTimeout(150 * time.Millisecond)
	t.Cleanup(func() { setWSIdleTimeout(oldIdle) })

	wsIdle := dialWS(t, addr, "/ws/tts")
	wsIdle.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var one [1]byte
	if _, err := wsIdle.br.Read(one[:]); err == nil {
		t.Fatal("expected idle /ws/tts connection to close")
	}

	// 3. Server.Close tears down active hijacked WebSocket connection promptly.
	setWSIdleTimeout(5 * time.Minute)
	wsStop := dialWS(t, addr, "/ws/tts")
	wsStop.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	s.Close(context.Background())
	if _, err := wsStop.br.Read(one[:]); err == nil {
		t.Fatal("expected /ws/tts connection to close on Server.Close")
	}
}

func TestServerIdleTimeoutKeepAlive(t *testing.T) {
	if serverIdleTimeout != 10*time.Minute {
		t.Fatalf("serverIdleTimeout = %v, want 10m", serverIdleTimeout)
	}
	f := newFake(t)
	s := New(Options{Backend: f, Sched: f.sched, Bus: f.bus, Version: "test"})
	if err := s.Start(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(context.Background()) })
	s.mu.Lock()
	got := s.loop.srv.IdleTimeout
	s.mu.Unlock()
	if got != 10*time.Minute {
		t.Fatalf("loopback http.Server IdleTimeout = %v, want 10m", got)
	}
}
