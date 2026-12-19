package mcp

import (
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/api"
)

// A session connects while open and a request is in flight or recent;
// a stdio shim's session until it closes.
func TestSessionsIdle(t *testing.T) {
	now := time.Unix(1000, 0)
	tr := newSessions()
	tr.now = func() time.Time { return now }
	var timers int
	tr.after = func(time.Duration, func()) { timers++ }
	var changes []bool
	tr.onChange = func(c bool) { changes = append(changes, c) }

	// Requests for a session the SDK never opened do not count.
	tr.begin("ghost", false)
	tr.end("ghost")
	if tr.Connected() {
		t.Fatal("an unopened session counts")
	}

	tr.opened("a")
	if !tr.Connected() {
		t.Fatal("a new session does not count")
	}
	tr.begin("a", false) // a GET stream: lasts while the client runs
	now = now.Add(10 * time.Minute)
	tr.recheck()
	if !tr.Connected() {
		t.Error("a session with a request in flight went idle")
	}
	tr.end("a") // the client quit without DELETE
	if timers == 0 {
		t.Error("no recheck scheduled after the last request")
	}
	now = now.Add(IdleAfter - time.Second)
	tr.recheck()
	if !tr.Connected() {
		t.Error("idle for less than IdleAfter: not connected")
	}
	now = now.Add(2 * time.Second)
	tr.recheck()
	if tr.Connected() {
		t.Error("idle for IdleAfter: still connected")
	}

	// The shim's session stays while open, idle or not.
	tr.opened("s")
	tr.begin("s", true)
	tr.end("s")
	now = now.Add(time.Hour)
	tr.recheck()
	if !tr.Connected() {
		t.Error("an idle stdio session does not count")
	}
	tr.closed("s")
	tr.closed("a")
	if tr.Connected() {
		t.Error("closed sessions count")
	}
	want := []bool{true, false, true, false}
	if len(changes) != len(want) {
		t.Fatalf("changes = %v, want %v", changes, want)
	}
	for i := range want {
		if changes[i] != want[i] {
			t.Fatalf("changes = %v, want %v", changes, want)
		}
	}
	if len(tr.m) != 0 {
		t.Errorf("sessions left: %d", len(tr.m))
	}
}

// Over HTTP: a client connects, and closing it (DELETE) disconnects.
func TestAgentConnected(t *testing.T) {
	m, _, ts := serve(t, newFake(t))
	var mu sync.Mutex
	var got []bool
	m.OnAgentConnected(func(c bool) {
		mu.Lock()
		got = append(got, c)
		mu.Unlock()
	})
	if m.AgentConnected() {
		t.Fatal("connected before any client")
	}
	cs := connect(t, ts.URL, "claude-code", http.Header{HeaderTransport: {"stdio"}})
	waitFor(t, "connected", m.AgentConnected)
	cs.Close()
	waitFor(t, "disconnected after Close", func() bool { return !m.AgentConnected() })
	mu.Lock()
	defer mu.Unlock()
	if len(got) < 2 || !got[0] || got[len(got)-1] {
		t.Errorf("OnAgentConnected saw %v", got)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("not %s within 5 s", what)
}

func TestSessionsActiveClients(t *testing.T) {
	now := time.Unix(2000, 0)
	tr := newSessions()
	tr.now = func() time.Time { return now }
	tr.after = func(time.Duration, func()) {}
	var clientEvents int
	tr.onClients = func() { clientEvents++ }

	// HTTP session active, deduplicated case-insensitively across two sessions.
	tr.opened("h1", "workbuddy")
	tr.opened("h2", "WorkBuddy")
	tr.opened("s1", "dsh")
	tr.begin("s1", true, "dsh")
	tr.end("s1")
	got := tr.ActiveClients()
	if len(got) != 2 || got[0] != "dsh" || !slices.Contains([]string{"workbuddy", "WorkBuddy"}, got[1]) {
		t.Fatalf("ActiveClients = %v, want [dsh, workbuddy]", got)
	}

	// HTTP session expires after IdleAfter; stdio session stays active.
	now = now.Add(IdleAfter + time.Second)
	tr.recheck()
	if got := tr.ActiveClients(); !slices.Equal(got, []string{"dsh"}) {
		t.Fatalf("after HTTP idle: ActiveClients = %v, want [dsh]", got)
	}

	// New HTTP activity with header overrides clientInfo fallback on active session.
	tr.opened("h3", "", "generic-client")
	if got := tr.ActiveClients(); !slices.Equal(got, []string{"dsh", "generic-client"}) {
		t.Fatalf("with info fallback: ActiveClients = %v", got)
	}
	tr.begin("h3", false, "gemini-cli")
	if got := tr.ActiveClients(); !slices.Equal(got, []string{"dsh", "gemini-cli"}) {
		t.Fatalf("with header override: ActiveClients = %v, want [dsh, gemini-cli]", got)
	}
	tr.end("h3")

	// Closing sessions removes them immediately.
	tr.closed("s1")
	if got := tr.ActiveClients(); !slices.Equal(got, []string{"gemini-cli"}) {
		t.Fatalf("after closing stdio: ActiveClients = %v, want [gemini-cli]", got)
	}
	tr.closed("h3")
	if got := tr.ActiveClients(); len(got) != 0 {
		t.Fatalf("after closing all: ActiveClients = %v, want empty", got)
	}
	if clientEvents < 4 {
		t.Errorf("onClients fired %d times, expected >= 4", clientEvents)
	}
}

func TestServerActiveClients(t *testing.T) {
	m, _, ts := serve(t, newFake(t))
	if got := m.ActiveClients(); len(got) != 0 {
		t.Fatalf("initial ActiveClients = %v", got)
	}
	c1 := connect(t, ts.URL, "wb-sdk", http.Header{
		api.HeaderClient: {"workbuddy"},
		HeaderTransport:  {"stdio"},
	})
	waitFor(t, "workbuddy active", func() bool {
		return slices.Equal(m.ActiveClients(), []string{"workbuddy"})
	})
	c2 := connect(t, ts.URL, "gemini-cli", nil)
	waitFor(t, "both active", func() bool {
		return slices.Equal(m.ActiveClients(), []string{"gemini-cli", "workbuddy"})
	})
	c1.Close()
	waitFor(t, "only gemini-cli active", func() bool {
		return slices.Equal(m.ActiveClients(), []string{"gemini-cli"})
	})
	c2.Close()
	waitFor(t, "none active", func() bool {
		return len(m.ActiveClients()) == 0 && !m.AgentConnected()
	})
}

func TestSessionTimeoutAndReserveCleanup(t *testing.T) {
	if defaultSessionTimeout != 24*time.Hour {
		t.Fatalf("defaultSessionTimeout = %v, want 24h", defaultSessionTimeout)
	}
	if defaultMaxSessions != 64 {
		t.Fatalf("defaultMaxSessions = %d, want 64", defaultMaxSessions)
	}

	now := time.Unix(9000, 0)
	tr := newSessions()
	tr.now = func() time.Time { return now }
	tr.after = func(time.Duration, func()) {}
	tr.maxSessions = 2

	// One open session + one stale unopened session fill the cap.
	tr.opened("open-1", "codex")
	tr.remember("stale-1", false, "probe")
	if tr.reserveNew() {
		t.Fatal("reserveNew succeeded while cap was full with fresh unopened session")
	}

	// After IdleAfter, reserveNew evicts the stale unopened session and admits a new one,
	// while preserving the open session (which stays valid until SessionTimeout or DELETE).
	now = now.Add(IdleAfter)
	if !tr.reserveNew() {
		t.Fatal("reserveNew failed to evict stale unopened session after IdleAfter")
	}
	tr.finishNew("open-2", false, "workbuddy")
	tr.opened("open-2", "workbuddy")

	// With two open sessions, cap is enforced even after long idle intervals.
	now = now.Add(2 * time.Hour)
	if tr.reserveNew() {
		t.Fatal("reserveNew bypassed cap while two open sessions held slots")
	}
	tr.closed("open-1")
	if !tr.reserveNew() {
		t.Fatal("reserveNew failed after an open session closed")
	}
	tr.finishNew("", false, "")
}
