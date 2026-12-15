package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

func setMotionMode(a *app, tt *ui.Tester, enabled bool) {
	a.testMotion = enabled
	a.prefs.Appearance.ReduceMotion = !enabled
	a.applyRouterMotion()
	a.bump()
	tt.Frame()
}

func settleMotion(tt *ui.Tester) {
	tt.Advance(40 * time.Millisecond)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
}

// TestTransitionsTabsAndSegmented verifies sliding-indicator segmented controls,
// underline tabs, and directional tab panel transitions in both normal motion
// and ReduceMotion modes without panicking or breaking tab state.
func TestTransitionsTabsAndSegmented(t *testing.T) {
	for _, tc := range []struct {
		name   string
		motion bool
	}{
		{"normal-motion", true},
		{"reduce-motion", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, tt := newTestApp(t)
			setMotionMode(a, tt, tc.motion)

			// Home underlineTabs (Recent <-> Samples).
			a.navigate("/home")
			frames(tt)
			if err := tt.Click(i18n.T("Samples")); err != nil {
				t.Fatalf("click Home Samples: %v", err)
			}
			settleMotion(tt)
			if a.homeUI.tab != 1 {
				t.Fatalf("home tab = %d, want 1", a.homeUI.tab)
			}
			if err := tt.Click(i18n.T("Recent")); err != nil {
				t.Fatalf("click Home Recent: %v", err)
			}
			settleMotion(tt)
			if a.homeUI.tab != 0 {
				t.Fatalf("home tab = %d, want 0", a.homeUI.tab)
			}

			// Studio Settings <-> History segmented tabs + animatedTabContent.
			a.navigate("/studio")
			frames(tt)
			if err := tt.Click(i18n.T("History")); err != nil {
				t.Fatalf("click Studio History: %v", err)
			}
			settleMotion(tt)
			if a.ttsUI.tab != studioTabHistory {
				t.Fatalf("studio tab = %d, want %d", a.ttsUI.tab, studioTabHistory)
			}
			// Same-tab bump must not panic or change tab.
			a.bump()
			settleMotion(tt)
			// Click the "Settings" segment directly to the left of "History"
			// (avoiding the sidebar's "Settings" nav item).
			histRect, ok := tt.Find(i18n.T("History"))
			if !ok {
				t.Fatal("cannot find Studio History segment")
			}
			tt.ClickAt(ui.Point{X: histRect.X - 20, Y: histRect.Y + histRect.H/2})
			settleMotion(tt)
			if a.ttsUI.tab != studioTabSettings {
				t.Fatalf("studio tab = %d, want %d", a.ttsUI.tab, studioTabSettings)
			}

			// Voices Discover <-> Mine route-backed segmentedTabs.
			a.navigate("/voices/discover")
			frames(tt)
			if err := tt.Click(i18n.T("Mine")); err != nil {
				t.Fatalf("click Voices Mine: %v", err)
			}
			settleMotion(tt)
			if a.router.Path() != "/voices/mine" {
				t.Fatalf("voices path = %q, want /voices/mine", a.router.Path())
			}
			if err := tt.Click(i18n.T("Discover")); err != nil {
				t.Fatalf("click Voices Discover: %v", err)
			}
			settleMotion(tt)
			if a.router.Path() != "/voices/discover" {
				t.Fatalf("voices path = %q, want /voices/discover", a.router.Path())
			}

			// Music Vocal song <-> Instrumental & Settings <-> History.
			a.navigate("/music")
			frames(tt)
			if err := tt.Click(i18n.T("Instrumental")); err != nil {
				t.Fatalf("click Instrumental: %v", err)
			}
			settleMotion(tt)
			if a.musicMode != musicModeInstrumental {
				t.Fatalf("musicMode = %d, want %d", a.musicMode, musicModeInstrumental)
			}
			if err := tt.Click(i18n.T("Vocal song")); err != nil {
				t.Fatalf("click Vocal song: %v", err)
			}
			settleMotion(tt)
			if a.musicMode != musicModeVocal {
				t.Fatalf("musicMode = %d, want %d", a.musicMode, musicModeVocal)
			}
		})
	}
}

// TestTransitionsCollapsibleAdvanced verifies Advanced collapsible sections
// expand and collapse smoothly in both normal motion and ReduceMotion modes.
func TestTransitionsCollapsibleAdvanced(t *testing.T) {
	for _, tc := range []struct {
		name   string
		motion bool
	}{
		{"normal-motion", true},
		{"reduce-motion", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, tt := newTestApp(t)
			setMotionMode(a, tt, tc.motion)

			a.navigate("/studio")
			frames(tt)
			if a.advancedOpen("studio") {
				t.Fatal("studio advanced expected closed initially")
			}
			if err := tt.Click(i18n.T("Advanced")); err != nil {
				t.Fatalf("open Advanced: %v", err)
			}
			settleMotion(tt)
			if !a.advancedOpen("studio") {
				t.Fatal("studio advanced did not open")
			}
			if !tt.HasText(i18n.T("Restore recommended")) {
				t.Fatalf("open Advanced missing Restore recommended button")
			}

			if err := tt.Click(i18n.T("Advanced")); err != nil {
				t.Fatalf("close Advanced: %v", err)
			}
			settleMotion(tt)
			if a.advancedOpen("studio") {
				t.Fatal("studio advanced did not close")
			}
			if tt.HasText(i18n.T("Restore recommended")) {
				t.Fatalf("closed Advanced still shows Restore recommended")
			}
		})
	}
}

// TestTransitionsSidebarAndMoreFold verifies Rail <-> Full sidebar transitions,
// Tools section collapse/expand, and More fold collapse/expand in both normal
// motion and ReduceMotion modes.
func TestTransitionsSidebarAndMoreFold(t *testing.T) {
	for _, tc := range []struct {
		name   string
		motion bool
	}{
		{"normal-motion", true},
		{"reduce-motion", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, tt := newTestApp(t)
			setMotionMode(a, tt, tc.motion)

			// 1. More fold expand and collapse.
			if tt.HasText(i18n.T("Workflows")) {
				t.Fatal("Workflows visible before More expanded")
			}
			if err := tt.Click(i18n.T("More")); err != nil {
				t.Fatalf("click More: %v", err)
			}
			settleMotion(tt)
			if !a.moreExpanded || !tt.HasText(i18n.T("Workflows")) || !tt.HasText(i18n.T("Collapse")) {
				t.Fatalf("More did not expand: expanded=%v texts=%q", a.moreExpanded, tt.Texts())
			}
			if err := tt.Click(i18n.T("Collapse")); err != nil {
				t.Fatalf("click Collapse: %v", err)
			}
			settleMotion(tt)
			if a.moreExpanded || tt.HasText(i18n.T("Workflows")) || tt.HasText(i18n.T("Collapse")) {
				t.Fatalf("More did not collapse: expanded=%v", a.moreExpanded)
			}

			// 2. Tools section collapse and expand.
			if err := tt.Click(i18n.T("Tools")); err != nil {
				t.Fatalf("close Tools section: %v", err)
			}
			settleMotion(tt)
			if tt.HasText(i18n.T("Voice isolator")) {
				t.Fatal("Tools section still shows Voice isolator after collapse")
			}
			if err := tt.Click(i18n.T("Tools")); err != nil {
				t.Fatalf("reopen Tools section: %v", err)
			}
			settleMotion(tt)
			if !tt.HasText(i18n.T("Voice isolator")) {
				t.Fatal("Tools section did not reopen Voice isolator")
			}

			// 3. Full sidebar -> Icon rail -> Full sidebar.
			if err := tt.Click(i18n.T("Show icons only")); err != nil {
				t.Fatalf("collapse to rail: %v", err)
			}
			settleMotion(tt)
			if !a.railMode() || tt.HasText(i18n.T("Tools")) {
				t.Fatalf("rail mode did not activate: rail=%v", a.railMode())
			}
			if err := tt.Click(i18n.T("Show the sidebar")); err != nil {
				t.Fatalf("expand sidebar: %v", err)
			}
			settleMotion(tt)
			if a.railMode() || !tt.HasText(i18n.T("Tools")) {
				t.Fatalf("sidebar did not expand back: rail=%v", a.railMode())
			}
		})
	}
}

// TestTransitionsRouterAndHiddenZeroRebuild verifies main & settings router
// transitions, ReduceMotion disabling, styleMenu safety, and that enabling
// transitions never causes rebuilds while the main window is hidden.
func TestTransitionsRouterAndHiddenZeroRebuild(t *testing.T) {
	a, _, tt := newTestApp(t)
	useTestClock(a, tt)

	// Verify router motion configuration in normal vs ReduceMotion mode.
	setMotionMode(a, tt, true)
	if a.router.Transition != ui.PageAuto {
		t.Fatalf("main router transition = %v, want PageAuto", a.router.Transition)
	}
	if a.setRouter.Transition != ui.PageFade {
		t.Fatalf("settings router transition = %v, want PageFade", a.setRouter.Transition)
	}

	// Navigate across peer pages and Settings sections with motion active.
	for _, path := range []string{"/studio", "/music", "/transcripts", "/voices/discover", "/home"} {
		a.navigate(path)
		settleMotion(tt)
		if a.router.Path() != path {
			t.Fatalf("router path = %q, want %q", a.router.Path(), path)
		}
	}
	for _, sp := range []struct {
		nav, want string
	}{
		{"/settings/general", "/general"},
		{"/settings/models", "/models"},
		{"/settings/engine", "/engine"},
	} {
		a.navigate(sp.nav)
		settleMotion(tt)
		if a.setRouter.Path() != sp.want {
			t.Fatalf("setRouter path = %q, want %q", a.setRouter.Path(), sp.want)
		}
	}
	a.settingsOpen = false
	a.bump()
	settleMotion(tt)

	// Hidden window must still produce 0 page rebuilds with motion enabled.
	builds := 0
	a.onPageBuild = func() { builds++ }
	tt.SetWindowHidden(true)
	revBefore := a.rev.Peek()
	for range 16 {
		a.post(func() { a.bumpLater() })
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if builds != 0 || a.rev.Peek() != revBefore {
		t.Fatalf("hidden with motion enabled: builds=%d rev+%d, want 0/0", builds, a.rev.Peek()-revBefore)
	}
	tt.SetWindowHidden(false)
	frames(tt)
	if builds != 1 {
		t.Fatalf("after unhide: builds=%d, want 1", builds)
	}

	// ReduceMotion turns off both routers cleanly.
	setMotionMode(a, tt, false)
	if a.router.Transition != ui.PageNone || a.setRouter.Transition != ui.PageNone {
		t.Fatalf("ReduceMotion transitions = %v/%v, want PageNone/PageNone", a.router.Transition, a.setRouter.Transition)
	}

	// styleMenu handles nil safely.
	styleMenu(nil)
}
