package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

func TestMCPSessionCapAndUnopenedEviction(t *testing.T) {
	// 1. Unopened remembered session schedules timer and gets evicted after IdleAfter.
	now := time.Unix(5000, 0)
	tr := newSessions()
	tr.now = func() time.Time { return now }
	var pending []func()
	tr.after = func(_ time.Duration, f func()) { pending = append(pending, f) }

	tr.remember("unopened-1", false, "probe")
	if len(pending) != 1 {
		t.Fatalf("expected 1 cleanup timer scheduled for unopened session, got %d", len(pending))
	}
	now = now.Add(IdleAfter + time.Second)
	pending[0]()
	tr.mu.Lock()
	n := len(tr.m)
	tr.mu.Unlock()
	if n != 0 {
		t.Fatalf("unopened session not evicted after IdleAfter: %d left", n)
	}

	// 2. HTTP initialize enforces maxSessions cap with 429 and frees slots on Close.
	m, _, ts := serve(t, newFake(t))
	m.sessions.mu.Lock()
	m.sessions.maxSessions = 2
	m.sessions.mu.Unlock()

	c1 := connect(t, ts.URL, "agent-1", nil)
	c2 := connect(t, ts.URL, "agent-2", nil)
	defer c2.Close()

	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"agent-3","version":"1"}}}`
	req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("3rd concurrent session status=%d, want 429", resp.StatusCode)
	}

	// Closing one session frees a slot for a new connection.
	c1.Close()
	waitFor(t, "slot freed", func() bool {
		m.sessions.mu.Lock()
		defer m.sessions.mu.Unlock()
		return len(m.sessions.m)+m.sessions.pending < 2
	})
	c3 := connect(t, ts.URL, "agent-3", nil)
	defer c3.Close()
}

func TestMCPClientsBoundedAndHeaderTruncated(t *testing.T) {
	m, _, ts := serve(t, newFake(t))
	m.mu.Lock()
	m.maxClients = 8
	m.mu.Unlock()

	cs := connect(t, ts.URL, "base-client", nil)
	for i := range 20 {
		hdr := fmt.Sprintf("client-%02d-%s", i, strings.Repeat("x", 100))
		h := http.Header{}
		h.Set(api.HeaderVia, api.ViaLoopback)
		h.Set(api.HeaderClient, hdr)
		// Call through Server.caller directly with distinct headers to simulate many clients.
		req := &sdk.CallToolRequest{
			Extra: &sdk.RequestExtra{Header: h},
		}
		c := m.caller(req)
		if len(c.id) > maxClientIDLen {
			t.Fatalf("client id length %d exceeds %d", len(c.id), maxClientIDLen)
		}
		time.Sleep(time.Millisecond)
	}
	_ = cs
	clients := m.Clients()
	if len(clients) != 8 {
		t.Fatalf("len(Clients()) = %d, want capped at 8", len(clients))
	}
	// Oldest entries (client-00..) must have been evicted; newest (client-19..) kept.
	for _, cl := range clients {
		if strings.HasPrefix(cl.ID, "client-00-") {
			t.Errorf("oldest client %q was not evicted", cl.ID)
		}
	}
}

func TestMCPLANSandboxIsolationSpeechAndMusic(t *testing.T) {
	// 1. Speech over LAN PIN
	f := newFake(t)
	m, a, _ := serve(t, f)
	if err := os.MkdirAll(m.Sandbox(), 0o755); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(m.Sandbox(), "victim.wav")
	if err := os.WriteFile(victim, []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	lan := lanSession(t, a)

	// Custom filename or output:"file" must be rejected over LAN PIN.
	for _, args := range []map[string]any{
		{"text": "Hello", "output": "file", "filename": "victim.wav"},
		{"text": "Hello", "output": "both", "filename": "victim.wav"},
		{"text": "Hello", "output": "file"},
	} {
		r := call(t, lan, "generate_speech", args)
		if !r.IsError || !strings.HasPrefix(textOf(r), api.CodeUnauthorized+":") {
			t.Errorf("LAN generate_speech %v: got %q, want unauthorized", args, textOf(r))
		}
	}
	if got, _ := os.ReadFile(victim); string(got) != "ORIGINAL" {
		t.Fatalf("victim.wav was overwritten: %q", got)
	}

	// Default output (empty -> settings default "both") degrades safely to inline with no host File path.
	r := call(t, lan, "generate_speech", map[string]any{"text": "Safe LAN speech"})
	if r.IsError {
		t.Fatalf("LAN generate_speech inline failed: %s", textOf(r))
	}
	var sp speechOut
	json.Unmarshal([]byte(textOf(r)), &sp)
	if sp.File != "" || sp.SubtitleFile != "" {
		t.Fatalf("LAN generate_speech leaked host file path: %+v", sp)
	}

	// 2. Music over LAN PIN: generate_music & polish_music
	fb := newFake(t)
	wavPath := filepath.Join(t.TempDir(), "src.wav")
	if err := os.WriteFile(wavPath, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	mf := &musicMCPFake{fake: fb, wavPath: wavPath}
	apiSrv := api.New(api.Options{Backend: mf, Sched: fb.sched, Bus: fb.bus, Version: "test"})
	mcpSrv := New(Options{API: apiSrv, Backend: mf, Version: "test"})
	apiSrv.MountMCP(mcpSrv.Handler())
	t.Cleanup(func() { apiSrv.Close(context.Background()) })

	if err := os.MkdirAll(mcpSrv.Sandbox(), 0o755); err != nil {
		t.Fatal(err)
	}
	sbFile := filepath.Join(mcpSrv.Sandbox(), "agent-track.wav")
	if err := os.WriteFile(sbFile, []byte("AGENT_TRACK"), 0o644); err != nil {
		t.Fatal(err)
	}
	lanM := lanSession(t, apiSrv)

	// polish_music with sandbox path must be rejected over LAN PIN.
	if r := call(t, lanM, "polish_music", map[string]any{"path": "agent-track.wav"}); !r.IsError || !strings.HasPrefix(textOf(r), api.CodeUnauthorized+":") {
		t.Fatalf("LAN polish_music(path): %s", textOf(r))
	}
	// generate_music with filename/file mode rejected over LAN PIN.
	if r := call(t, lanM, "generate_music", map[string]any{"prompt": "piano", "output": "file", "filename": "agent-track.wav"}); !r.IsError || !strings.HasPrefix(textOf(r), api.CodeUnauthorized+":") {
		t.Fatalf("LAN generate_music(file): %s", textOf(r))
	}
	if got, _ := os.ReadFile(sbFile); string(got) != "AGENT_TRACK" {
		t.Fatalf("agent-track.wav was overwritten: %q", got)
	}
	// generate_music default mode returns inline without leaking host File path.
	r = call(t, lanM, "generate_music", map[string]any{"prompt": "piano"})
	if r.IsError {
		t.Fatalf("LAN generate_music inline failed: %s", textOf(r))
	}
	var mo musicOut
	json.Unmarshal([]byte(textOf(r)), &mo)
	if mo.File != "" {
		t.Fatalf("LAN generate_music leaked host File: %+v", mo)
	}
}

func TestMCPMaxInlineStatGuard(t *testing.T) {
	// Create a >maxInline sparse file so os.Stat catches it without reading 20+ MiB into RAM.
	fb := newFake(t)
	bigWAV := filepath.Join(t.TempDir(), "huge.wav")
	fh, err := os.Create(bigWAV)
	if err != nil {
		t.Fatal(err)
	}
	if err := fh.Truncate(maxInline + 4096); err != nil {
		fh.Close()
		t.Fatal(err)
	}
	fh.Close()

	mf := &musicMCPFake{fake: fb, wavPath: bigWAV}
	apiSrv := api.New(api.Options{Backend: mf, Sched: fb.sched, Bus: fb.bus, Version: "test"})
	mcpSrv := New(Options{API: apiSrv, Backend: mf, Version: "test"})
	apiSrv.MountMCP(mcpSrv.Handler())
	ts := httptest.NewServer(apiSrv.Handler())
	t.Cleanup(func() {
		ts.Close()
		apiSrv.Close(context.Background())
	})
	cs := connect(t, ts.URL, "claude-code", nil)
	r := call(t, cs, "generate_music", map[string]any{"prompt": "long symphony", "output": "inline"})
	if r.IsError {
		t.Fatalf("generate_music huge: %s", textOf(r))
	}
	for _, c := range r.Content {
		if _, isAudio := c.(*sdk.AudioContent); isAudio {
			t.Fatal("oversized file should not be returned as inline AudioContent")
		}
	}
	var mo musicOut
	json.Unmarshal([]byte(textOf(r)), &mo)
	if mo.File == "" || !strings.Contains(mo.Note, "too long") {
		t.Fatalf("expected file fallback note for oversized track, got %+v", mo)
	}
}

func TestMCPBuildAlignOutSlimming(t *testing.T) {
	f := newAlignFake(t)
	m, _, _ := serveAlign(t, f)

	// Build a 100-word alignment with nested segment words.
	words := make([]core.Word, 100)
	parts := make([]string, 100)
	for i := range words {
		w := fmt.Sprintf("word%03d", i)
		parts[i] = w
		words[i] = core.Word{Text: w, Start: float64(i) * 0.2, End: float64(i+1) * 0.2}
	}
	text := strings.Join(parts, " ")
	al := services.AlignOutput{
		Text:     text,
		Language: "en",
		Model:    services.DefaultAlignerRepo,
		Duration: 20.0,
		Words:    words,
		Segments: []core.Segment{{Start: 0, End: 20.0, Text: text, Words: words}},
	}

	// Baseline (unslimmed: Words + Segments with nested Words + Formatted)
	legacyRaw, _ := json.Marshal(struct {
		Words     []core.Word    `json:"words"`
		Segments  []core.Segment `json:"segments"`
		Formatted string         `json:"formatted"`
	}{Words: words, Segments: al.Segments, Formatted: "00:00:00,000 --> 00:00:20,000\n" + text})

	// 1. JSON inline mode: keeps Words, strips duplicate nested Words inside Segments.
	outJSON, err := m.buildAlignOut(al, "t1", false, services.AlignFormatJSON, false, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(outJSON.Words) != 100 || len(outJSON.Segments) != 1 || len(outJSON.Segments[0].Words) != 0 {
		t.Fatalf("json inline slimming failed: words=%d segs=%d segWords=%d", len(outJSON.Words), len(outJSON.Segments), len(outJSON.Segments[0].Words))
	}
	slimJSONRaw, _ := json.Marshal(outJSON)
	if len(slimJSONRaw) >= len(legacyRaw)*70/100 {
		t.Fatalf("expected >=30%% JSON slimming: slim=%d legacy=%d", len(slimJSONRaw), len(legacyRaw))
	}

	// 2. Non-JSON format (srt): omits redundant Words and Segments, keeps Formatted + WordCount.
	outSRT, err := m.buildAlignOut(al, "t1", false, services.AlignFormatSRT, false, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if outSRT.WordCount != 100 || len(outSRT.Words) != 0 || len(outSRT.Segments) != 0 || !strings.Contains(outSRT.Formatted, "-->") {
		t.Fatalf("srt slimming failed: %+v", outSRT)
	}

	// 3. JSON with save=true: writes file and omits redundant inline Words/Segments.
	outSaved, err := m.buildAlignOut(al, "t1", false, services.AlignFormatJSON, true, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if outSaved.File == "" || len(outSaved.Words) != 0 || len(outSaved.Segments) != 0 || outSaved.WordCount != 100 {
		t.Fatalf("json save=true slimming failed: %+v", outSaved)
	}

	// 4. Over maxInlineAlignWords automatically saves to file and omits inline Words.
	bigWords := make([]core.Word, maxInlineAlignWords+5)
	for i := range bigWords {
		bigWords[i] = core.Word{Text: "w", Start: float64(i) * 0.1, End: float64(i+1) * 0.1}
	}
	bigAl := services.AlignOutput{Text: "many words", Language: "en", Duration: 300, Words: bigWords}
	outBig, err := m.buildAlignOut(bigAl, "t2", false, services.AlignFormatJSON, false, "t2")
	if err != nil {
		t.Fatal(err)
	}
	if outBig.File == "" || len(outBig.Words) != 0 || outBig.Note == "" {
		t.Fatalf("oversized alignment should auto-save to file: %+v", outBig)
	}
}
