package main

import (
	"image"
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/settings"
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

// regionInkRatio counts the fraction of pixels inside r that differ noticeably
// from the background color bg. Used to verify that a page header stays solid
// (opacity 1) on intermediate frames rather than flashing blank (opacity ~0).
func regionInkRatio(img *image.RGBA, r ui.Rect) float64 {
	b := img.Bounds()
	x0 := max(b.Min.X, int(r.X))
	y0 := max(b.Min.Y, int(r.Y))
	x1 := min(b.Max.X, int(math.Ceil(float64(r.X+r.W))))
	y1 := min(b.Max.Y, int(math.Ceil(float64(r.Y+r.H))))
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	// Sample corner pixel of the region as local background.
	bg := img.RGBAAt(x0, y0)
	ink, total := 0, 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			dr := absInt(int(px.R) - int(bg.R))
			dg := absInt(int(px.G) - int(bg.G))
			db := absInt(int(px.B) - int(bg.B))
			if dr+dg+db > 45 {
				ink++
			}
			total++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(ink) / float64(total)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// TestSidebarFrameSmoothWidthAndNoPageRebuild verifies that toggling between
// the expanded sidebar and the icon rail never unmounts or rebuilds the page
// pane, smoothly interpolates the sidebar width on intermediate frames,
// supports live zero-lag divider dragging in wide mode, and snaps immediately
// under ReduceMotion.
func TestSidebarFrameSmoothWidthAndNoPageRebuild(t *testing.T) {
	a := &app{
		shellState: newShellState(),
		rev:        ui.NewSignal(0),
	}
	a.testMotion = true
	pageBuilds := 0

	tt := ui.NewTester(func() {
		c := ui.Current()
		a.uiCtx = c
		a.sidebarFrame(func() {
			pageBuilds++
			ui.Box().Key("probe-page").Label("probe-page").Style(style.Grow(1), style.MinWidth(0))
		})
	}, 1000, 640)
	defer tt.Close()
	tt.Frame()

	if pageBuilds != 1 {
		t.Fatalf("initial pageBuilds = %d, want 1", pageBuilds)
	}
	wideRect, ok := tt.Find("probe-page")
	if !ok {
		t.Fatal("probe-page not found in wide mode")
	}
	wantWideX := float32(sidebarWidth + 1)
	if math.Abs(float64(wideRect.X-wantWideX)) > 2 {
		t.Fatalf("initial wide page X = %.1f, want ~%.1f", wideRect.X, wantWideX)
	}

	// 1. Collapse to rail with motion enabled: intermediate frame must smoothly
	// interpolate width between railWidth and sideW without rebuilding page().
	a.prefs.Appearance.Rail = true
	a.rev.Set(a.rev.Peek() + 1)
	tt.Advance(60 * time.Millisecond)
	tt.Frame()

	if pageBuilds != 1 {
		t.Fatalf("collapsing to rail rebuilt page(): pageBuilds=%d, want 1", pageBuilds)
	}
	midCollapse, ok := tt.Find("probe-page")
	if !ok {
		t.Fatal("probe-page missing mid-collapse")
	}
	wantRailX := float32(railWidth + 1)
	if !(midCollapse.X > wantRailX+5 && midCollapse.X < wideRect.X-5) {
		t.Fatalf("mid-collapse page X = %.1f, want strictly between %.1f and %.1f", midCollapse.X, wantRailX, wideRect.X)
	}

	settleMotion(tt)
	railRect, ok := tt.Find("probe-page")
	if !ok {
		t.Fatal("probe-page missing after collapse settle")
	}
	if math.Abs(float64(railRect.X-wantRailX)) > 2 {
		t.Fatalf("settled rail page X = %.1f, want ~%.1f", railRect.X, wantRailX)
	}

	// 2. Expand back to full sidebar: intermediate frame interpolates back
	// without rebuilding page().
	a.prefs.Appearance.Rail = false
	a.rev.Set(a.rev.Peek() + 1)
	tt.Advance(60 * time.Millisecond)
	tt.Frame()

	if pageBuilds != 1 {
		t.Fatalf("expanding from rail rebuilt page(): pageBuilds=%d, want 1", pageBuilds)
	}
	midExpand, ok := tt.Find("probe-page")
	if !ok {
		t.Fatal("probe-page missing mid-expand")
	}
	if !(midExpand.X > wantRailX+5 && midExpand.X < wideRect.X-5) {
		t.Fatalf("mid-expand page X = %.1f, want strictly between %.1f and %.1f", midExpand.X, wantRailX, wideRect.X)
	}

	settleMotion(tt)
	expandedRect, ok := tt.Find("probe-page")
	if !ok {
		t.Fatal("probe-page missing after expand settle")
	}
	if math.Abs(float64(expandedRect.X-wantWideX)) > 2 {
		t.Fatalf("settled expanded page X = %.1f, want ~%.1f", expandedRect.X, wantWideX)
	}

	// 3. Drag the divider in wide mode: width updates immediately with zero
	// animation lag and clamps within [MinSidebarWidth, MaxSidebarWidth].
	dragStart := ui.Point{X: a.sideW, Y: 200}
	dragTarget := ui.Point{X: a.sideW + 40, Y: 200}
	tt.PressButton(dragStart, 0, 1)
	tt.MoveTo(dragTarget)
	tt.Frame()
	afterDrag, ok := tt.Find("probe-page")
	if !ok {
		t.Fatal("probe-page missing during divider drag")
	}
	if math.Abs(float64(afterDrag.X-(wantWideX+40))) > 3 {
		t.Fatalf("after drag +40px: page X = %.1f, want ~%.1f (sideW=%.1f)", afterDrag.X, wantWideX+40, a.sideW)
	}
	// Drag past MaxSidebarWidth must clamp.
	tt.MoveTo(ui.Point{X: 600, Y: 200})
	tt.Frame()
	if a.sideW > settings.MaxSidebarWidth+1 {
		t.Fatalf("dragged sideW = %.1f exceeded MaxSidebarWidth (%v)", a.sideW, settings.MaxSidebarWidth)
	}
	tt.ReleaseButton(ui.Point{X: 600, Y: 200}, 0)
	tt.Frame()
	if pageBuilds != 1 {
		t.Fatalf("dragging divider rebuilt page(): pageBuilds=%d, want 1", pageBuilds)
	}

	// 4. ReduceMotion: collapse and expand snap immediately in one frame.
	a.prefs.Appearance.ReduceMotion = true
	a.rev.Set(a.rev.Peek() + 1)
	tt.Frame()

	a.prefs.Appearance.Rail = true
	a.rev.Set(a.rev.Peek() + 1)
	tt.Frame()
	snapRail, _ := tt.Find("probe-page")
	if math.Abs(float64(snapRail.X-wantRailX)) > 2 {
		t.Fatalf("ReduceMotion collapse did not snap: X=%.1f, want ~%.1f", snapRail.X, wantRailX)
	}
	a.prefs.Appearance.Rail = false
	a.rev.Set(a.rev.Peek() + 1)
	tt.Frame()
	snapWide, _ := tt.Find("probe-page")
	if math.Abs(float64(snapWide.X-(a.sideW+1))) > 2 {
		t.Fatalf("ReduceMotion expand did not snap: X=%.1f, want ~%.1f", snapWide.X, a.sideW+1)
	}
	if pageBuilds != 1 {
		t.Fatalf("ReduceMotion toggles rebuilt page(): pageBuilds=%d, want 1", pageBuilds)
	}
}

// TestRouteTabSwitchNoFlashOrSlide verifies that switching tabs within
// Developers (/developers <-> /developers/api <-> /developers/tools) and
// Voices (/voices/discover <-> /voices/mine) keeps the page header and tab bar
// completely solid (opacity 1, zero horizontal slide) on intermediate frames,
// while preserving normal PageAuto transitions for non-tab routes.
func TestRouteTabSwitchNoFlashOrSlide(t *testing.T) {
	a, _, tt := newTestApp(t)
	setMotionMode(a, tt, true)

	// --- 1. Developers: /developers -> /developers/api -> /developers/tools -> /developers ---
	a.navigate("/developers")
	settleMotion(tt)

	baseTabRect, ok := tt.Find(i18n.T("Developer sections"))
	if !ok {
		t.Fatal("Developer sections tab bar not found")
	}
	baseTitleRect, ok := tt.Find(i18n.T("API reference"))
	if !ok {
		t.Fatal("Developers API reference button not found")
	}
	// Header title sits on the left of the tab bar at the same vertical band.
	headerTitleBand := ui.Rect{X: baseTabRect.X - 160, Y: baseTabRect.Y, W: 150, H: baseTabRect.H}
	baseInk := regionInkRatio(tt.Image(), headerTitleBand)
	if baseInk < 0.01 {
		t.Fatalf("baseline Developers header ink ratio too low: %.4f (band=%v)", baseInk, headerTitleBand)
	}

	devSteps := []struct {
		name  string
		click func() error
		want  string
	}{
		{"Local API", func() error { return tt.Click(i18n.T("Local API")) }, "/developers/api"},
		// Click the 3rd segment inside the tab bar directly so we don't hit the
		// sidebar's "Tools" section header of the same label.
		{"Tools", func() error {
			tt.ClickAt(ui.Point{X: baseTabRect.X + baseTabRect.W*5/6, Y: baseTabRect.Y + baseTabRect.H/2})
			return nil
		}, "/developers/tools"},
		{"Overview", func() error { return tt.Click(i18n.T("Overview")) }, "/developers"},
	}
	for _, st := range devSteps {
		if err := st.click(); err != nil {
			t.Fatalf("click Developers tab %q: %v", st.name, err)
		}
		// Inspect the very first intermediate frame (16ms): if PageAuto slid or
		// faded from opacity 0, the header would be shifted or blank white here.
		tt.Advance(16 * time.Millisecond)
		tt.Frame()

		if a.router.Transition != ui.PageAuto {
			t.Fatalf("after %s switch, router.Transition = %v, want restored PageAuto", st.want, a.router.Transition)
		}
		if !tt.Animating() {
			t.Fatalf("mid-frame %s: expected segmentedTabs indicator/panel animation to be running", st.want)
		}
		gotTabRect, ok := tt.Find(i18n.T("Developer sections"))
		if !ok {
			t.Fatalf("mid-frame %s: Developer sections tab bar disappeared", st.want)
		}
		if math.Abs(float64(gotTabRect.X-baseTabRect.X)) > 1 || math.Abs(float64(gotTabRect.Y-baseTabRect.Y)) > 1 {
			t.Fatalf("mid-frame %s: tab bar slid from %v to %v", st.want, baseTabRect, gotTabRect)
		}
		gotBtnRect, ok := tt.Find(i18n.T("API reference"))
		if !ok || math.Abs(float64(gotBtnRect.X-baseTitleRect.X)) > 1 {
			t.Fatalf("mid-frame %s: header action button slid: got=%v (ok=%v) want=%v", st.want, gotBtnRect, ok, baseTitleRect)
		}
		midInk := regionInkRatio(tt.Image(), headerTitleBand)
		if midInk < baseInk*0.6 {
			t.Fatalf("mid-frame %s: Developers header flashed blank (ink=%.4f, base=%.4f)", st.want, midInk, baseInk)
		}

		settleMotion(tt)
		if a.router.Path() != st.want {
			t.Fatalf("settled Developers path = %q, want %q", a.router.Path(), st.want)
		}
	}

	// Browser Back/Forward within Developers tabs must also stay solid.
	a.goBack()
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if gotTabRect, ok := tt.Find(i18n.T("Developer sections")); !ok || math.Abs(float64(gotTabRect.X-baseTabRect.X)) > 1 {
		t.Fatalf("Back within Developers tabs slid header: got=%v (ok=%v) want=%v", gotTabRect, ok, baseTabRect)
	}
	if midInk := regionInkRatio(tt.Image(), headerTitleBand); midInk < baseInk*0.6 {
		t.Fatalf("Back within Developers tabs flashed blank (ink=%.4f, base=%.4f)", midInk, baseInk)
	}
	settleMotion(tt)
	if a.router.Path() != "/developers/tools" {
		t.Fatalf("Back path = %q, want /developers/tools", a.router.Path())
	}

	// --- 2. Voices: /voices/discover <-> /voices/mine ---
	a.navigate("/voices/discover")
	settleMotion(tt)

	voicesTabRect, ok := tt.Find(i18n.T("Discover"))
	if !ok {
		t.Fatal("Voices Discover tab not found")
	}
	voicesTitleBand := ui.Rect{X: voicesTabRect.X - 140, Y: voicesTabRect.Y, W: 120, H: voicesTabRect.H}
	voicesBaseInk := regionInkRatio(tt.Image(), voicesTitleBand)
	if voicesBaseInk < 0.01 {
		t.Fatalf("baseline Voices header ink ratio too low: %.4f", voicesBaseInk)
	}

	for _, st := range []struct {
		click string
		want  string
	}{
		{i18n.T("Mine"), "/voices/mine"},
		{i18n.T("Discover"), "/voices/discover"},
	} {
		if err := tt.Click(st.click); err != nil {
			t.Fatalf("click Voices tab %q: %v", st.click, err)
		}
		tt.Advance(16 * time.Millisecond)
		tt.Frame()

		if a.router.Transition != ui.PageAuto {
			t.Fatalf("after %s switch, router.Transition = %v, want PageAuto", st.want, a.router.Transition)
		}
		if !tt.Animating() {
			t.Fatalf("mid-frame %s: expected Voices segmentedTabs indicator/panel animation to be running", st.want)
		}
		gotDiscover, ok := tt.Find(i18n.T("Discover"))
		if !ok || math.Abs(float64(gotDiscover.X-voicesTabRect.X)) > 1 {
			t.Fatalf("mid-frame %s: Voices tab bar shifted: got=%v (ok=%v) want=%v", st.want, gotDiscover, ok, voicesTabRect)
		}
		if midInk := regionInkRatio(tt.Image(), voicesTitleBand); midInk < voicesBaseInk*0.6 {
			t.Fatalf("mid-frame %s: Voices header flashed blank (ink=%.4f, base=%.4f)", st.want, midInk, voicesBaseInk)
		}

		settleMotion(tt)
		if a.router.Path() != st.want {
			t.Fatalf("settled Voices path = %q, want %q", a.router.Path(), st.want)
		}
	}
}

// TestTransitionStateMapsCleanup verifies that weak-pointer caches in
// ui_transitions.go release entries for collected signals and cap tabSlideLast.
func TestTransitionStateMapsCleanup(t *testing.T) {
	// Populate and drop a batch of ephemeral signals; after GC their entries
	// in collapseOpen should be cleaned up automatically.
	collapseMu.Lock()
	beforeCollapse := len(collapseOpen)
	collapseMu.Unlock()

	func() {
		for range 32 {
			s := ui.NewSignal(false)
			initCollapseState(s)
		}
	}()
	for range 5 {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	collapseMu.Lock()
	afterCollapse := len(collapseOpen)
	collapseMu.Unlock()
	if afterCollapse > beforeCollapse+4 {
		t.Fatalf("collapseOpen leaked ephemeral signals: before=%d after=%d", beforeCollapse, afterCollapse)
	}

	// Verify tabSlideLast never grows unboundedly.
	for i := range maxTabSlideEntries + 20 {
		tabPanelMotion("ephemeral-key-"+itoa(i), 0)
	}
	tabSlideMu.Lock()
	n := len(tabSlideLast)
	tabSlideMu.Unlock()
	if n > maxTabSlideEntries {
		t.Fatalf("tabSlideLast exceeded cap: len=%d cap=%d", n, maxTabSlideEntries)
	}
}
