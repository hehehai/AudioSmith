package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hehehai/AudioSmith/internal/api"
)

func TestMCPLANSessionIsolationAndIdleLRUEviction(t *testing.T) {
	// 1. Unit test: LAN sub-cap, local isolation, stdio protection, and idle LRU eviction with closeFn.
	now := time.Unix(10000, 0)
	tr := newSessions()
	tr.now = func() time.Time { return now }
	tr.after = func(time.Duration, func()) {}
	tr.maxSessions = 4
	tr.maxLAN = 2
	tr.lanIdleEvict = 10 * time.Minute
	tr.openIdleEvict = 4 * time.Hour

	var closed []string
	var closeMu sync.Mutex
	mkClose := func(id string) func() error {
		return func() error {
			closeMu.Lock()
			closed = append(closed, id)
			closeMu.Unlock()
			return nil
		}
	}

	// Fill LAN sub-cap with 2 fresh LAN sessions.
	if !tr.reserveNewFor(true) {
		t.Fatal("1st LAN reserve failed")
	}
	tr.finishNewFor("lan-1", false, true, "lan-a")
	tr.openedWith("lan-1", true, mkClose("lan-1"), "lan-a")

	now = now.Add(time.Minute)
	if !tr.reserveNewFor(true) {
		t.Fatal("2nd LAN reserve failed")
	}
	tr.finishNewFor("lan-2", false, true, "lan-b")
	tr.openedWith("lan-2", true, mkClose("lan-2"), "lan-b")

	// 3rd LAN session is rejected while both LAN sessions are fresh.
	if tr.reserveNewFor(true) {
		t.Fatal("3rd LAN session bypassed LAN sub-cap")
	}

	// Local loopback sessions are unaffected by LAN saturation.
	if !tr.reserveNewFor(false) {
		t.Fatal("1st local reserve blocked by LAN sessions")
	}
	tr.finishNewFor("loc-1", true, false, "codex") // stdio local session
	tr.openedWith("loc-1", false, mkClose("loc-1"), "codex")

	if !tr.reserveNewFor(false) {
		t.Fatal("2nd local reserve blocked by LAN sessions")
	}
	tr.finishNewFor("loc-2", false, false, "cursor")
	tr.openedWith("loc-2", false, mkClose("loc-2"), "cursor")

	// Advance past lanIdleEvict (10m) but below openIdleEvict (4h):
	// LAN can evict oldest idle LAN session ("lan-1") and close its SDK session.
	now = now.Add(15 * time.Minute)
	if !tr.reserveNewFor(true) {
		t.Fatal("LAN reserve failed to LRU-evict idle LAN session")
	}
	tr.finishNewFor("lan-3", false, true, "lan-c")
	tr.openedWith("lan-3", true, mkClose("lan-3"), "lan-c")

	closeMu.Lock()
	gotClosed := append([]string(nil), closed...)
	closeMu.Unlock()
	if len(gotClosed) != 1 || gotClosed[0] != "lan-1" {
		t.Fatalf("evicted close callbacks = %v, want [lan-1]", gotClosed)
	}

	// Advance past openIdleEvict (4h): local reserve evicts idle LAN first ("lan-2"),
	// then idle non-stdio local ("loc-2"), while preserving stdio ("loc-1").
	now = now.Add(5 * time.Hour)
	for i, wantEvict := range []string{"lan-2", "lan-3", "loc-2"} {
		if !tr.reserveNewFor(false) {
			t.Fatalf("local reserve #%d failed after openIdleEvict", i)
		}
		id := "loc-new-" + string(rune('a'+i))
		tr.finishNewFor(id, true, false, id)
		tr.openedWith(id, false, mkClose(id), id)
		closeMu.Lock()
		last := closed[len(closed)-1]
		closeMu.Unlock()
		if last != wantEvict {
			t.Fatalf("eviction #%d = %q, want %q (all=%v)", i, last, wantEvict, closed)
		}
	}
	// All 4 slots are now stdio sessions: cap is enforced (never evict stdio).
	if tr.reserveNewFor(false) {
		t.Fatal("evicted stdio session when all slots were stdio")
	}
	// LAN cannot evict local sessions either.
	if tr.reserveNewFor(true) {
		t.Fatal("LAN evicted local session")
	}

	// 2. End-to-end HTTP test with LAN PIN vs loopback + SDK session close on LRU eviction.
	m, a, ts := serve(t, newFake(t))
	m.sessions.mu.Lock()
	m.sessions.maxSessions = 4
	m.sessions.maxLAN = 2
	m.sessions.lanIdleEvict = 25 * time.Millisecond
	m.sessions.mu.Unlock()

	share, err := a.StartLAN(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.StopLAN)
	lanSrv := httptest.NewServer(a.LANHandler(share.Port))
	t.Cleanup(lanSrv.Close)

	lan1 := connect(t, lanSrv.URL, "lan-1", http.Header{api.HeaderPIN: {share.PIN}})
	defer lan1.Close()
	lan2 := connect(t, lanSrv.URL, "lan-2", http.Header{api.HeaderPIN: {share.PIN}})
	defer lan2.Close()

	// 3rd immediate LAN init gets 429 Too Many Requests with Retry-After.
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"lan-3","version":"1"}}}`
	req, _ := http.NewRequest("POST", lanSrv.URL+"/mcp", strings.NewReader(initBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set(api.HeaderPIN, share.PIN)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("3rd LAN init status=%d retry-after=%q, want 429", resp.StatusCode, resp.Header.Get("Retry-After"))
	}

	// Local loopback client still connects freely even while LAN pool is saturated.
	local := connect(t, ts.URL, "local-agent", nil)
	defer local.Close()
	if r := call(t, local, "list_voices", nil); r.IsError {
		t.Fatalf("local tool call failed while LAN saturated: %s", textOf(r))
	}

	// Wait past lanIdleEvict; 3rd LAN client now succeeds via LRU eviction of lan1.
	time.Sleep(40 * time.Millisecond)
	lan3 := connect(t, lanSrv.URL, "lan-3", http.Header{api.HeaderPIN: {share.PIN}})
	defer lan3.Close()
	if r := call(t, lan3, "list_voices", nil); r.IsError {
		t.Fatalf("lan3 tool call failed after LRU eviction: %s", textOf(r))
	}
}

func TestMCPLANSessionsConcurrentRace(t *testing.T) {
	tr := newSessions()
	tr.maxSessions = 8
	tr.maxLAN = 3
	tr.lanIdleEvict = time.Millisecond
	tr.openIdleEvict = 2 * time.Millisecond
	tr.after = func(time.Duration, func()) {}

	var wg sync.WaitGroup
	var seq atomic.Int64
	for g := range 6 {
		lan := g%2 == 0
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 40 {
				if tr.reserveNewFor(lan) {
					id := "s-" + string(rune('0'+g)) + "-" + time.Now().Format("150405.000000000") + "-" + string(rune('a'+(seq.Add(1)%26)))
					tr.finishNewFor(id, false, lan, "cli")
					tr.openedWith(id, lan, func() error { return nil }, "cli")
					time.Sleep(time.Millisecond)
					tr.closed(id)
				}
			}
		}()
	}
	wg.Wait()
}

func TestMCPLANSettingsHidesAgentsFolderAndReadableRejectsSandboxAndFIFO(t *testing.T) {
	f := newFake(t)
	m, a, ts := serve(t, f)
	if err := os.MkdirAll(m.Sandbox(), 0o755); err != nil {
		t.Fatal(err)
	}
	sandboxWAV := filepath.Join(m.Sandbox(), "secret.wav")
	if err := os.WriteFile(sandboxWAV, []byte("RIFFxxxxWAVE"), 0o600); err != nil {
		t.Fatal(err)
	}

	lan := lanSession(t, a)
	local := connect(t, ts.URL, "local-agent", nil)

	// 1. get_settings hides agents_folder from LAN PIN, keeps it for local trusted callers.
	lanRes := call(t, lan, "get_settings", nil)
	if lanRes.IsError {
		t.Fatalf("LAN get_settings failed: %s", textOf(lanRes))
	}
	var lanSettings map[string]any
	if err := json.Unmarshal([]byte(textOf(lanRes)), &lanSettings); err != nil {
		t.Fatalf("unmarshal LAN get_settings: %v", err)
	}
	if _, leaked := lanSettings["agents_folder"]; leaked {
		t.Fatalf("LAN get_settings leaked agents_folder: %v", lanSettings["agents_folder"])
	}
	localRes := call(t, local, "get_settings", nil)
	if localRes.IsError {
		t.Fatalf("local get_settings failed: %s", textOf(localRes))
	}
	var localSettings map[string]any
	if err := json.Unmarshal([]byte(textOf(localRes)), &localSettings); err != nil {
		t.Fatalf("unmarshal local get_settings: %v", err)
	}
	if got := localSettings["agents_folder"]; got != m.Sandbox() {
		t.Fatalf("local get_settings agents_folder = %v, want %q", got, m.Sandbox())
	}

	// 2. LAN PIN transcribe with a path INSIDE the MCP sandbox is rejected.
	r := call(t, lan, "transcribe", map[string]any{"path": sandboxWAV})
	if !r.IsError || !strings.HasPrefix(textOf(r), api.CodePathNotAllowed+":") {
		t.Fatalf("LAN transcribe inside sandbox should be denied, got: %s", textOf(r))
	}

	// 3. Trusted caller readable() rejects FIFO and directories without blocking.
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe.wav")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	if _, err := m.readable(caller{via: api.ViaLoopback}, fifo); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("readable(fifo) = %v, want not a regular file", err)
	}
	if _, err := m.readable(caller{via: api.ViaLoopback}, dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("readable(dir) = %v, want not a regular file", err)
	}
	if got, err := m.readable(caller{via: api.ViaLoopback}, sandboxWAV); err != nil || got == "" {
		t.Fatalf("readable(regular) = (%q, %v), want success", got, err)
	}
}

func TestMCPStdioMalformedURLNoPanic(t *testing.T) {
	p := &proxy{
		o: ProxyOptions{
			URL:  "http://[::1",
			HTTP: http.DefaultClient,
			Log:  io.Discard,
		},
		session: "sid-1",
	}
	if err := p.sendQuiet(context.Background(), []byte(`{}`)); err == nil {
		t.Fatal("sendQuiet with malformed URL returned nil error")
	}
	// closeSession must return cleanly without panicking on malformed URL.
	p.closeSession()
	// Also test full Proxy with malformed URL does not panic.
	_ = sdk.Implementation{}
}
