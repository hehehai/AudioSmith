package main

import (
	"context"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// Red wins over violet; no dot when nothing goes on.
func TestTrayDotOf(t *testing.T) {
	for _, c := range []struct {
		busy, agent bool
		want        trayDot
		color       string
	}{
		{false, false, trayDotNone, ""},
		{false, true, trayDotAgent, trayViolet},
		{true, false, trayDotBusy, trayRed},
		{true, true, trayDotBusy, trayRed},
	} {
		d := trayDotOf(c.busy, c.agent)
		if d != c.want || d.color() != c.color {
			t.Errorf("busy %v agent %v: %v %q, want %v %q", c.busy, c.agent, d, d.color(), c.want, c.color)
		}
	}
}

// Running jobs that make something turn the dot red; downloads, moving
// the models and loading one do not; nor do queued jobs.
func TestTrayDotJobs(t *testing.T) {
	a, _, _ := newTestApp(t)
	clear(a.jobList)
	a.updateTray()
	if a.dictTray.dot != trayDotNone {
		t.Fatalf("dot %v with no jobs", a.dictTray.dot)
	}
	job := func(id, kind string, st jobs.State) {
		a.jobsChanged(jobs.Job{ID: id, Spec: jobs.Spec{Kind: kind}, State: st})
	}
	job("d", hub.KindDownload, jobs.StateRunning)
	job("m", kindMoveModels, jobs.StateRunning)
	job("l", proto.MethodModelsLoad, jobs.StateRunning)
	job("q", services.KindRender, jobs.StateQueued)
	if a.dictTray.dot != trayDotNone {
		t.Errorf("dot %v for downloads, loads and queued work", a.dictTray.dot)
	}
	job("r", services.KindRender, jobs.StateRunning)
	if a.dictTray.dot != trayDotBusy || a.dictTray.tip == "AudioSmith" {
		t.Errorf("rendering: dot %v tip %q", a.dictTray.dot, a.dictTray.tip)
	}
	job("r", services.KindRender, jobs.StateSucceeded)
	if a.dictTray.dot != trayDotNone {
		t.Errorf("dot %v after the render", a.dictTray.dot)
	}
	a.llmCalls.Add(1) // the engine's language model writes
	a.updateTray()
	if a.dictTray.dot != trayDotBusy {
		t.Errorf("dot %v while the language model writes", a.dictTray.dot)
	}
	a.llmCalls.Add(-1)
	a.updateTray()
	if a.dictTray.dot != trayDotNone {
		t.Errorf("dot %v after it", a.dictTray.dot)
	}
}

// An MCP client turns the dot violet until it disconnects.
func TestTrayDotAgent(t *testing.T) {
	useMemKeys(t)
	a, _, _ := newTestApp(t)
	clear(a.jobList)
	q := make(chan func(), 64)
	a.postQueue = func(fn func()) { q <- fn }
	a.startAPI(t.TempDir())
	t.Cleanup(a.stopAPI)
	ts := httptest.NewServer(a.apiSrv.Handler())
	t.Cleanup(ts.Close)
	wait := func(what string, want trayDot) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			select {
			case fn := <-q:
				fn()
			case <-time.After(10 * time.Millisecond):
			}
			if a.dictTray.dot == want {
				return
			}
		}
		t.Fatalf("%s: dot %v, want %v", what, a.dictTray.dot, want)
	}
	c := sdk.NewClient(&sdk.Implementation{Name: "claude-code", Version: "1.0"}, nil)
	cs, err := c.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wait("connected", trayDotAgent)
	a.jobsChanged(jobs.Job{ID: "r", Spec: jobs.Spec{Kind: services.KindRender}, State: jobs.StateRunning})
	if a.dictTray.dot != trayDotBusy {
		t.Errorf("generating with an agent: dot %v", a.dictTray.dot)
	}
	a.jobsChanged(jobs.Job{ID: "r", Spec: jobs.Spec{Kind: services.KindRender}, State: jobs.StateSucceeded})
	if a.dictTray.dot != trayDotAgent {
		t.Errorf("after generating with an agent: dot %v", a.dictTray.dot)
	}
	cs.Close()
	wait("disconnected", trayDotNone)
}

func TestSettingsDockAndTrayToggles(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Resize(1100, 1200)
	// Disable Local API so hiding both icons does not already trigger the
	// background keep-alive note before CloseToTray is toggled on.
	a.updateSettings(func(s *settings.Settings) { s.API.Enabled = false })

	var dockCalls, trayCalls []bool
	a.dictTray.setDock = func(show bool) { dockCalls = append(dockCalls, show) }
	a.dictTray.setTray = func(show bool) { trayCalls = append(trayCalls, show) }

	captured := map[string]ui.Element{}
	savedLaid := groupRowLaid
	groupRowLaid = func(key string, _, ctrl ui.Element, _ [2]ui.Element) {
		captured[key] = ctrl
	}
	t.Cleanup(func() { groupRowLaid = savedLaid })
	clickRow := func(key string) {
		t.Helper()
		clear(captured)
		a.bump()
		tt.Frame()
		el, ok := captured[key]
		if !ok || !el.Valid() {
			t.Fatalf("row %q control not found", key)
		}
		r := el.Bounds()
		if r.W == 0 || r.H == 0 {
			t.Fatalf("row %q control not laid out: %+v", key, r)
		}
		tt.ClickAt(r.Center())
		tt.Frame()
	}

	a.navigate("/settings/general")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Show in the menu bar") || !tt.HasText("Show icon in Dock") || !tt.HasText("Keep running when the window closes") {
		t.Fatalf("missing general presence rows: %q", tt.Texts())
	}
	if tt.HasText("Both icons are hidden.") {
		t.Fatalf("unexpected hidden-icons note when both icons are shown")
	}

	// Toggle menu bar off.
	clickRow("show-menu-bar")
	if !a.settings.Get().General.HideMenuBar {
		t.Fatalf("HideMenuBar not saved: form=%v prefs=%+v trayCalls=%v", a.settingsForm.showMenuBar, a.prefs.General, trayCalls)
	}
	if !slices.Equal(trayCalls, []bool{false}) {
		t.Fatalf("trayCalls = %v, want [false]", trayCalls)
	}

	// Toggle Dock off.
	clickRow("show-dock")
	if !a.settings.Get().General.HideDock {
		t.Fatal("HideDock not saved")
	}
	if !slices.Equal(dockCalls, []bool{false}) {
		t.Fatalf("dockCalls = %v, want [false]", dockCalls)
	}
	// Still no note until CloseToTray is also enabled.
	if tt.HasText("Both icons are hidden.") {
		t.Fatalf("unexpected hidden-icons note before CloseToTray is enabled")
	}

	// Enable Keep running when the window closes → note appears and close hides window.
	clickRow("close-tray")
	if !a.settings.Get().General.CloseToTray {
		t.Fatal("CloseToTray not saved")
	}
	if !tt.HasText("Both icons are hidden.") {
		t.Fatalf("expected hidden-icons note when both icons hidden and CloseToTray on: %q", tt.Texts())
	}
	if !a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should be true even when both icons are hidden")
	}
	a.dictTray.quitting = true
	if a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should be false when quitting")
	}
	a.dictTray.quitting = false

	// Toggle Dock back on → note disappears and hook sees true.
	clickRow("show-dock")
	if a.settings.Get().General.HideDock {
		t.Fatal("HideDock not cleared")
	}
	if !slices.Equal(dockCalls, []bool{false, true}) {
		t.Fatalf("dockCalls = %v, want [false true]", dockCalls)
	}
	if tt.HasText("Both icons are hidden.") {
		t.Fatalf("hidden-icons note should disappear when Dock icon is restored")
	}

	// Toggle menu bar back on → hook sees true.
	clickRow("show-menu-bar")
	if a.settings.Get().General.HideMenuBar {
		t.Fatal("HideMenuBar not cleared")
	}
	if !slices.Equal(trayCalls, []bool{false, true}) {
		t.Fatalf("trayCalls = %v, want [false true]", trayCalls)
	}
}

func TestTrayHiddenUpdateSafe(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.updateSettings(func(s *settings.Settings) {
		s.General.HideMenuBar = true
		s.General.HideDock = true
	})
	a.applyTrayVisibility()
	a.applyDockVisibility()
	if a.dictTray.tray != nil {
		t.Fatal("expected nil tray in headless test")
	}
	// None of these may panic when tray is destroyed / nil.
	a.updateTray()
	a.updateTrayMenu()
	a.closeTray()
}

func TestSettingsSearchMatchesDockAndTray(t *testing.T) {
	a, _, _ := newTestApp(t)
	for _, query := range []string{"Dock", "menu bar", "tray", "菜单栏", "托盘"} {
		a.paletteQuery = query
		matches := a.paletteItems()
		found := slices.ContainsFunc(matches, func(c command) bool { return c.id == "go/settings/general" })
		if !found {
			t.Errorf("query %q did not match go/settings/general", query)
		}
	}
}

func TestShouldHideOnClose(t *testing.T) {
	useMemKeys(t)
	a, _, _ := newTestApp(t)
	clear(a.jobList)
	a.actCards = nil
	a.dictTray.quitting = false
	a.prefs.General.CloseToTray = false
	a.prefs.API.Enabled = false

	// 1. CloseToTray=false, API off, no connected agent, no running tasks → quit on close.
	if a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should be false when CloseToTray=false, API disabled, and no active tasks")
	}

	// 2. CloseToTray=false, API enabled → keep running in background so MCP/API is not killed.
	a.prefs.API.Enabled = true
	if !a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should be true when Local API is enabled")
	}
	a.prefs.API.Enabled = false

	// 3. CloseToTray=false, API disabled, but a running job exists → keep running in background.
	a.jobsChanged(jobs.Job{ID: "render-1", Spec: jobs.Spec{Kind: services.KindRender}, State: jobs.StateRunning})
	if !a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should be true while a background job is running")
	}
	a.jobsChanged(jobs.Job{ID: "render-1", Spec: jobs.Spec{Kind: services.KindRender}, State: jobs.StateSucceeded})
	if a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should return to false after the job finishes")
	}

	// 4. Activity cards: live card keeps running, while engine-error or done cards alone do not.
	a.actCards = []actCard{{key: "engine", danger: true}, {key: "speech", done: true}}
	if a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should ignore engine-error and finished activity cards")
	}
	a.actCards = []actCard{{key: "speech", title: "Generating speech"}}
	if !a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should be true while an active activity card is present")
	}
	a.actCards = nil

	// 5. Connected MCP client keeps running even if API.Enabled was toggled off in prefs.
	q := make(chan func(), 64)
	a.postQueue = func(fn func()) { q <- fn }
	drain := func() {
		for {
			select {
			case fn := <-q:
				fn()
			default:
				return
			}
		}
	}
	a.startAPI(t.TempDir())
	t.Cleanup(func() {
		a.stopAPI()
		drain()
	})
	ts := httptest.NewServer(a.apiSrv.Handler())
	t.Cleanup(ts.Close)
	c := sdk.NewClient(&sdk.Implementation{Name: "codex", Version: "1.0"}, nil)
	cs, err := c.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !a.agentConnected(); time.Sleep(10 * time.Millisecond) {
		drain()
	}
	drain()
	if !a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should be true while an MCP agent is connected")
	}
	cs.Close()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && a.agentConnected(); time.Sleep(10 * time.Millisecond) {
		drain()
	}
	drain()
	if a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose should return to false after the MCP agent disconnects")
	}

	// 6. Explicit quit (⌘Q / tray Quit / AppleScript) always quits even with everything active.
	a.prefs.General.CloseToTray = true
	a.prefs.API.Enabled = true
	a.jobsChanged(jobs.Job{ID: "render-2", Spec: jobs.Spec{Kind: services.KindRender}, State: jobs.StateRunning})
	a.dictTray.quitting = true
	if a.shouldHideOnClose() {
		t.Fatal("shouldHideOnClose must be false when quitting=true")
	}
}
