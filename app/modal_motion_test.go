package main

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

func advanceToRest(tt *ui.Tester, maxSteps int) int {
	steps := 0
	for steps < maxSteps && tt.Animating() {
		tt.Advance(25 * time.Millisecond)
		steps++
	}
	return steps
}

// TestSettingsDialogNoFlickerOnBumpAndSectionSwitch verifies that opening
// Settings mounts DialogBase persistently: repeated a.bump() calls (such as
// async refreshModels callbacks) and switching sections in the left sidebar
// never tear down the outer dialog or replay its enter animation. It also
// checks Escape dismissal and forgetOtherShown().
func TestSettingsDialogNoFlickerOnBumpAndSectionSwitch(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.testMotion = true
	a.applyRouterMotion()
	// Disable inner section page fade so any animation after opening can
	// only come from the outer modal re-entering.
	a.setRouter.Transition = ui.PageNone
	a.setRouter.Animation = nil

	a.openSettings("/general")
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("opening Settings with motion enabled should start enter transition")
	}
	if steps := advanceToRest(tt, 30); steps == 0 || tt.Animating() {
		t.Fatalf("Settings enter transition did not settle (steps=%d, animating=%v)", steps, tt.Animating())
	}

	// Capture outer dialog geometry and a backdrop pixel once settled.
	settledBounds, ok := tt.Find("Settings")
	if !ok {
		t.Fatal("Settings dialog not found after opening")
	}

	// Simulate repeated background a.bump() calls (e.g. refreshModels callbacks).
	for i := range 5 {
		a.bump()
		tt.Frame()
		if tt.Animating() {
			t.Fatalf("bump #%d re-triggered modal animation (outer DialogBase was rebuilt)", i+1)
		}
		got, ok := tt.Find("Settings")
		if !ok || got != settledBounds {
			t.Fatalf("bump #%d shifted or hid Settings dialog: got=%v (ok=%v), want=%v", i+1, got, ok, settledBounds)
		}
	}

	// Switch settings sections via navigate + bump: outer dialog must stay
	// mounted without replaying enter animation.
	for _, path := range []string{"/settings/models", "/settings/advanced", "/settings/about", "/settings/general"} {
		a.navigate(path)
		a.bump()
		tt.Frame()
		if tt.Animating() {
			t.Fatalf("switching to %s re-triggered outer modal animation", path)
		}
	}

	// Verify forgetOtherShown runs when Settings closes via Escape.
	a.otherShown = []string{"test-slot"}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("closing Settings via Escape should start exit transition")
	}
	if steps := advanceToRest(tt, 30); steps == 0 || tt.Animating() {
		t.Fatalf("Settings exit transition did not settle (steps=%d, animating=%v)", steps, tt.Animating())
	}
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("a.settingsOpen remained true after Escape")
	}
	if len(a.otherShown) != 0 {
		t.Fatalf("forgetOtherShown did not clear a.otherShown on close: %v", a.otherShown)
	}
}

// TestModalMotionAndReduceMotion verifies that modals (Settings, Command
// palette, Shortcut sheet) play smooth enter/exit transitions when motion is
// enabled and skip transitions when ReduceMotion is enabled (both app setting
// and OS preference).
func TestModalMotionAndReduceMotion(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.testMotion = true
	a.applyRouterMotion()

	checkEnterExit := func(name string, openFn func(), wantAnim bool) {
		t.Helper()
		openFn()
		tt.Frame()
		if got := tt.Animating(); got != wantAnim {
			t.Fatalf("%s open: animating=%v, want %v", name, got, wantAnim)
		}
		advanceToRest(tt, 30)

		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if got := tt.Animating(); got != wantAnim {
			t.Fatalf("%s close (Escape): animating=%v, want %v", name, got, wantAnim)
		}
		advanceToRest(tt, 30)
		tt.Frame()
	}

	// 1. Motion enabled: enter and exit animate smoothly.
	checkEnterExit("settings", func() { a.openSettings("/general") }, true)
	checkEnterExit("palette", func() { a.paletteOpen = true; a.bump() }, true)
	checkEnterExit("shortcut-sheet", func() { a.sheetOpen = true; a.bump() }, true)

	// 2. App ReduceMotion enabled: enter and exit complete immediately.
	a.updateSettings(func(s *settings.Settings) { s.Appearance.ReduceMotion = true })
	tt.Frame()
	checkEnterExit("settings (app ReduceMotion)", func() { a.openSettings("/general") }, false)
	checkEnterExit("palette (app ReduceMotion)", func() { a.paletteOpen = true; a.bump() }, false)

	// 3. OS ReduceMotion enabled (with app setting off): also suppresses motion.
	a.updateSettings(func(s *settings.Settings) { s.Appearance.ReduceMotion = false })
	tt.SetReduceMotion(true)
	tt.Frame()
	checkEnterExit("settings (OS ReduceMotion)", func() { a.openSettings("/general") }, false)
	tt.SetReduceMotion(false)
}

// TestModalBackdropBlurAndTint verifies that applyModalBackdrop blurs high-
// contrast edges behind the modal scrim and applies a soft dimming veil
// without obscuring the dialog panel itself.
func TestModalBackdropBlurAndTint(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		// Split canvas: bright white left half, pure black right half so a
		// sharp vertical edge sits at x=100.
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Box().Style(style.Width(100), style.Height(style.Fill), style.Background(style.RGB(255, 255, 255)))
			ui.Box().Style(style.Width(100), style.Height(style.Fill), style.Background(style.RGB(0, 0, 0)))
		})
		modalDialogBase(open, func(backdrop, panel ui.Element) {
			panel.Style(
				style.Width(40), style.Height(40),
				style.Background(style.RGB(255, 255, 255)),
			)
		})
	}, 200, 200)

	// Before opening: sharp step at x=100 near top (y=20, well outside centered panel).
	before := tt.Image()
	if l := before.RGBAAt(98, 20); l != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("before open left of edge = %v, want white", l)
	}
	if r := before.RGBAAt(102, 20); r != (color.RGBA{0, 0, 0, 255}) {
		t.Fatalf("before open right of edge = %v, want black", r)
	}

	// Open modal: backdrop should blur across the x=100 edge and softly dim the white side.
	open.Set(true)
	tt.Frame()
	after := tt.Image()

	// Far-left white area should be softly dimmed by the scrim tint (~26% black -> ~189).
	farLeft := after.RGBAAt(10, 20)
	if farLeft.R >= 245 || farLeft.R <= 120 {
		t.Fatalf("dimmed white backdrop pixel at (10,20) = %v, want softly dimmed (~188)", farLeft)
	}

	// Just right of the x=100 edge (originally pure black 0,0,0) should now
	// have bled brightness from the blurred white left half.
	nearEdgeRight := after.RGBAAt(101, 20)
	if nearEdgeRight.R == 0 {
		t.Fatalf("pixel at (101,20) right of sharp edge stayed pure black %v; backdrop blur did not apply", nearEdgeRight)
	}

	// Center of the dialog panel (100, 100) must remain crisp white, un-dimmed.
	panelCenter := after.RGBAAt(100, 100)
	if panelCenter != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("dialog panel center = %v, want crisp white (backdrop must draw behind panel)", panelCenter)
	}
}

// TestModalPageDialogsNoFlickerAndNoTabOverlap verifies that dialogs lifted
// from page views into shell.go (Local AI, Style library, Enhance sound)
// stay mounted persistently across tab switches and a.bump() calls without
// replaying the outer DialogBase enter transition, and that Local AI's tab
// row sits strictly above its caption text without vertical overlap.
func TestModalPageDialogsNoFlickerAndNoTabOverlap(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.testMotion = true
	a.applyRouterMotion()
	a.navigate("/music")
	a.musicPrompt = "Plucked strings"
	a.musicLyrics = "[Verse]\nOne, two"
	engine := a.localLLMEntry()
	a.setLocal(engine, hub.Local{State: hub.Downloaded}, nil)
	a.bump()
	tt.Frame()
	advanceToRest(tt, 30)

	// 1. Local AI dialog: open, settle, switch all 5 tabs, check no flicker & no overlap.
	a.musicWriter.open = true
	a.bump()
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("opening Local AI dialog should start enter transition")
	}
	if steps := advanceToRest(tt, 30); steps == 0 || tt.Animating() {
		t.Fatalf("Local AI enter transition did not settle (steps=%d, animating=%v)", steps, tt.Animating())
	}

	captionRect, ok := tt.Find("Uses the current song and your idea.")
	if !ok {
		t.Fatalf("Local AI caption not found: %q", tt.Texts())
	}
	tabLabels := []string{
		writeLyrics.label(),
		writeSection.label(),
		writeRhyme.label(),
		refineStyle.label(),
		addInstruments.label(),
	}
	for _, label := range tabLabels {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("Local AI tab %q not found", label)
		}
		if r.Y+r.H >= captionRect.Y {
			t.Fatalf("Local AI tab %q overlaps or touches caption: tab bottom=%.1f, caption top=%.1f",
				label, r.Y+r.H, captionRect.Y)
		}
	}

	for _, label := range tabLabels[1:] {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click Local AI tab %q: %v", label, err)
		}
		tt.Frame()
		if tt.Animating() {
			t.Fatalf("switching Local AI tab to %q re-triggered outer modal animation", label)
		}
	}
	for i := range 3 {
		a.bump()
		tt.Frame()
		if tt.Animating() {
			t.Fatalf("Local AI bump #%d re-triggered outer modal animation", i+1)
		}
	}
	a.musicWriter.open = false
	a.bump()
	tt.Frame()
	advanceToRest(tt, 30)

	// 2. Style library dialog: open, settle, toggle filter/favorites + bump, check no flicker.
	a.musicStyles.open = true
	a.bump()
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("opening Style library should start enter transition")
	}
	if steps := advanceToRest(tt, 30); steps == 0 || tt.Animating() {
		t.Fatalf("Style library enter transition did not settle (steps=%d, animating=%v)", steps, tt.Animating())
	}
	a.musicStyles.starred = true
	a.bump()
	tt.Frame()
	if tt.Animating() {
		t.Fatal("toggling Style library Favorites re-triggered outer modal animation")
	}
	a.musicStyles.starred = false
	a.bump()
	tt.Frame()
	if tt.Animating() {
		t.Fatal("clearing Style library Favorites re-triggered outer modal animation")
	}
	a.musicStyles.open = false
	a.bump()
	tt.Frame()
	advanceToRest(tt, 30)

	// 3. Enhance sound (musicPolish) dialog: open, settle, toggle fine-tune + bump, check no flicker.
	a.musicPolish = &musicPolishDialog{
		source: core.Take{ID: "t1", Text: "Plucked strings", Music: &core.TakeMusicMeta{Prompt: "Plucked strings"}},
		opt:    services.MusicPreset(services.MusicStandard),
	}
	a.bump()
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("opening Enhance sound should start enter transition")
	}
	if steps := advanceToRest(tt, 30); steps == 0 || tt.Animating() {
		t.Fatalf("Enhance sound enter transition did not settle (steps=%d, animating=%v)", steps, tt.Animating())
	}
	a.musicPolish.adjust = true
	a.bump()
	tt.Frame()
	if tt.Animating() {
		t.Fatal("toggling Fine-tune in Enhance sound re-triggered outer modal animation")
	}
	polishHead, ok := tt.Find("Enhance sound")
	if !ok {
		t.Fatal("Enhance sound heading not found after opening")
	}
	// Changing preset animates the inner segmentedTabs indicator, but the
	// outer DialogBase must stay mounted without replaying modal enter motion.
	a.musicPolish.opt = services.MusicPreset(services.MusicSoft)
	a.bump()
	tt.Frame()
	gotHead, ok := tt.Find("Enhance sound")
	if !ok || gotHead != polishHead {
		t.Fatalf("changing preset shifted Enhance sound heading (outer DialogBase rebuilt): got=%+v (ok=%v), want=%+v",
			gotHead, ok, polishHead)
	}
	advanceToRest(tt, 30)
	for i := range 3 {
		a.bump()
		tt.Frame()
		if tt.Animating() {
			t.Fatalf("Enhance sound bump #%d re-triggered outer modal animation", i+1)
		}
	}
	a.musicPolish = nil
	a.bump()
	tt.Frame()
	advanceToRest(tt, 30)
}
