package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/actnowkit/shortcuts"
)

// TestPointerPassThroughOpaqueSurface verifies that opaqueSurface blocks
// hover, tooltips, and clicks over blank areas of an absolute overlay
// without turning the cursor into a pointer hand or interfering with
// child controls.
func TestPointerPassThroughOpaqueSurface(t *testing.T) {
	underHovered := false
	underClicks := 0
	innerClicks := 0
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(320), style.Height(160)).Children(func() {
			ui.ButtonBase().Key("under-btn").Label("Under button").Tooltip("Under tip").
				Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(300), style.Height(120), style.Cursor(style.CursorPointer)).
				OnHover(func(in bool) { underHovered = in }).
				OnClick(func() { underClicks++ }).
				Children(func() { ui.Text("Underlying row") })

			card := opaqueSurface(ui.Column().Key("over-card").Label("Overlay card").Style(
				style.Position(style.Absolute),
				style.Left(100), style.Top(0), style.Width(200), style.Height(120),
				style.Padding(12), style.Gap(8),
				style.Background(style.RGB(255, 255, 255)),
			))
			card.Children(func() {
				ui.Text("Blank area text")
				ui.Button("Inner action").OnClick(func() { innerClicks++ })
			})
		})
	}, 360, 200)
	tt.Frame()

	// Move to blank area of the overlay card that overlaps the underlying button.
	blankPt := ui.Point{X: 260, Y: 100}
	tt.MoveTo(blankPt)
	tt.Advance(time.Second)
	if underHovered {
		t.Fatal("underlying button hovered through opaqueSurface")
	}
	if tt.HasText("Under tip") {
		t.Fatal("underlying tooltip appeared through opaqueSurface")
	}
	if cur := tt.Cursor(); cur == style.CursorPointer {
		t.Fatalf("cursor over opaqueSurface blank area = %v, want non-pointer", cur)
	}
	tt.ClickAt(blankPt)
	tt.Frame()
	if underClicks != 0 {
		t.Fatalf("click passed through opaqueSurface: underClicks = %d", underClicks)
	}

	// Child button inside opaqueSurface remains interactive.
	if err := tt.Click("Inner action"); err != nil {
		t.Fatalf("click inner button: %v", err)
	}
	tt.Frame()
	if innerClicks != 1 || underClicks != 0 {
		t.Fatalf("innerClicks=%d underClicks=%d, want 1, 0", innerClicks, underClicks)
	}

	// Uncovered region of underlying button still responds normally.
	uncovered := ui.Point{X: 30, Y: 60}
	tt.MoveTo(uncovered)
	tt.Advance(time.Second)
	if !underHovered {
		t.Fatal("uncovered underlying button did not hover")
	}
	if !tt.HasText("Under tip") {
		t.Fatal("uncovered underlying tooltip did not appear")
	}
	tt.ClickAt(uncovered)
	tt.Frame()
	if underClicks != 1 {
		t.Fatalf("uncovered click: underClicks = %d, want 1", underClicks)
	}
}

// TestPointerPassThroughVoiceDetailDrawer reproduces the Discover page bug:
// with the floating Voice details drawer open over the voice list, hovering
// or clicking blank areas of the drawer must not highlight underlying rows,
// pop up "Open the voice's details", or switch the selected voice.
func TestPointerPassThroughVoiceDetailDrawer(t *testing.T) {
	a, _ := newVoiceTestApp(t)
	tt := ui.NewTester(a.view, 1180, 900)
	a.navigate("/voices/discover")
	tt.Frame()

	items := a.gallery.page.Items
	if len(items) < 4 {
		t.Fatalf("expected at least 4 discover voices, got %d", len(items))
	}
	// First verify that BEFORE opening the drawer, hovering the exact same
	// coordinate triggers the underlying row's tooltip.
	// Open once to measure the drawer bounds, close it, verify the tooltip
	// shows underneath, then reopen and verify the drawer blocks it.
	first := items[0]
	a.openArchetype(first.ID)
	tt.Frame()
	tt.Frame()

	drawerRect, ok := tt.Find("Voice details")
	if !ok {
		t.Fatal("Voice details floating drawer not found")
	}

	// Find another voice row underneath the floating drawer and compute an
	// overlap point on a blank area of the drawer (not on a drawer button).
	var overlapPt ui.Point
	var foundOverlap bool
	for _, it := range items[1:] {
		r, ok := tt.Find(it.Name.In("en"))
		if !ok {
			continue
		}
		if r.Y+r.H <= drawerRect.Y+60 || r.Y >= drawerRect.Y+drawerRect.H-20 {
			continue
		}
		if r.X+r.W <= drawerRect.X+16 {
			continue
		}
		pt := ui.Point{
			X: min(drawerRect.X+drawerRect.W-10, r.X+r.W-6),
			Y: r.Y + r.H/2,
		}
		if pt.X > drawerRect.X+4 && pt.X < drawerRect.X+drawerRect.W-2 {
			overlapPt = pt
			foundOverlap = true
			break
		}
	}
	if !foundOverlap {
		t.Fatalf("no underlying voice row overlapped drawer %+v", drawerRect)
	}

	// Close drawer and confirm the coordinate truly hits the underlying row.
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("close drawer for baseline check: %v", err)
	}
	tt.Frame()
	tt.Frame()
	tt.MoveTo(overlapPt)
	tt.Advance(time.Second)
	if !tt.HasText("Open the voice's details") {
		t.Fatalf("baseline check failed: underlying row tooltip did not show at %+v before drawer opened", overlapPt)
	}

	// Reopen drawer over the exact same coordinate; tooltip must clear and stay blocked.
	a.openArchetype(first.ID)
	tt.Frame()
	tt.Frame()
	tt.MoveTo(ui.Point{X: overlapPt.X + 1, Y: overlapPt.Y})
	tt.MoveTo(overlapPt)
	tt.Advance(time.Second)
	if tt.HasText("Open the voice's details") {
		t.Fatalf("underlying row tooltip leaked through Voice details drawer at %+v", overlapPt)
	}
	if cur := tt.Cursor(); cur == style.CursorPointer {
		t.Fatalf("cursor over drawer blank area = %v, want non-pointer", cur)
	}

	tt.ClickAt(overlapPt)
	tt.Frame()
	if a.gallery.detail != first.ID {
		t.Fatalf("click passed through drawer: detail changed from %q to %q", first.ID, a.gallery.detail)
	}

	// Drawer's own controls (favorite & close) still work normally.
	if err := tt.Click("Add to favorites"); err != nil {
		t.Fatalf("click drawer favorite button: %v", err)
	}
	tt.Frame()
	if !a.gallery.favs.Has(first.ID) {
		t.Fatalf("favorite did not toggle for %q", first.ID)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("click drawer close button: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if a.gallery.detail != "" {
		t.Fatalf("drawer did not close: detail = %q", a.gallery.detail)
	}
}

// TestPointerPassThroughFamilyConflictCard verifies that the floating
// family-conflict-card in ui.Overlay blocks hover/tooltips/clicks over its
// blank area while its own action buttons remain clickable.
func TestPointerPassThroughFamilyConflictCard(t *testing.T) {
	a, _ := newVoiceTestApp(t)
	tt := ui.NewTester(a.view, 1180, 900)
	a.navigate("/voices/discover")
	a.famPrompt = &shortcuts.Conflict{
		Mine:   shortcuts.Shortcut{ID: "dictation", Title: "Dictation", Keys: "Shift+Command+Space", Enabled: true},
		Other:  shortcuts.Holder{BundleID: "dev.hehehai.auralink", Name: "Auralink"},
		Theirs: shortcuts.Shortcut{ID: "transcribe", Title: "Transcribe", Keys: "Shift+Command+Space", Enabled: true},
		Prompt: true,
	}
	a.bump()
	tt.Frame()
	tt.Frame()

	ignoreRect, ok := tt.Find("Ignore")
	if !ok {
		t.Fatal("family-conflict-card Ignore button not found")
	}
	// Point on the card's blank area above the Ignore button.
	cardBlank := ui.Point{X: ignoreRect.X + 4, Y: ignoreRect.Y - 12}
	tt.MoveTo(cardBlank)
	tt.Advance(time.Second)
	if tt.HasText("Open the voice's details") {
		t.Fatal("underlying tooltip leaked through family-conflict-card")
	}
	detailBefore := a.gallery.detail
	tt.ClickAt(cardBlank)
	tt.Frame()
	if a.gallery.detail != detailBefore {
		t.Fatalf("click leaked through family-conflict-card: detail=%q", a.gallery.detail)
	}
	if err := tt.Click("Ignore"); err != nil {
		t.Fatalf("click Ignore on family-conflict-card: %v", err)
	}
	tt.Frame()
	if a.famPrompt != nil {
		t.Fatal("family-conflict-card did not dismiss on Ignore")
	}
}

// TestPointerPassThroughModalDialog verifies that when modalDialogBase
// (Settings) is open, hovering or clicking over the modal panel's blank
// area or the backdrop does not pass through to underlying Discover rows.
func TestPointerPassThroughModalDialog(t *testing.T) {
	a, _ := newVoiceTestApp(t)
	tt := ui.NewTester(a.view, 1200, 900)
	a.navigate("/voices/discover")
	tt.Frame()

	// Locate a Discover voice row near the middle of the window where the
	// Settings modal panel will cover it, and confirm it shows its tooltip
	// before the modal opens.
	var panelPt ui.Point
	var found bool
	for _, it := range a.gallery.page.Items {
		r, ok := tt.Find(it.Name.In("en"))
		if ok && r.W > 40 && r.H > 20 && r.Y > 200 && r.Y < 700 {
			panelPt = ui.Point{X: r.X + 40, Y: r.Y + r.H/2}
			found = true
			break
		}
	}
	if !found {
		t.Fatal("no discover voice row found in modal overlap region")
	}
	tt.MoveTo(panelPt)
	tt.Advance(time.Second)
	if !tt.HasText("Open the voice's details") {
		t.Fatalf("baseline check failed: row tooltip did not show at %+v before modal opened", panelPt)
	}

	// Open Settings modal dialog (uses modalDialogBase).
	a.settingsOpen = true
	a.bump()
	tt.Frame()
	tt.Frame()

	// Hover and click over the exact same coordinate now covered by the modal.
	tt.MoveTo(ui.Point{X: panelPt.X + 1, Y: panelPt.Y})
	tt.MoveTo(panelPt)
	tt.Advance(time.Second)
	if tt.HasText("Open the voice's details") {
		t.Fatalf("underlying tooltip leaked through modal dialog at %+v", panelPt)
	}
	tt.ClickAt(panelPt)
	tt.Frame()
	if a.gallery.detail != "" {
		t.Fatalf("click inside modal leaked to discover row: detail=%q", a.gallery.detail)
	}

	// Hover over the backdrop outside the modal panel (near top-left corner).
	backdropPt := ui.Point{X: 12, Y: 12}
	tt.MoveTo(backdropPt)
	tt.Advance(time.Second)
	if tt.HasText("Open the voice's details") {
		t.Fatal("underlying tooltip leaked through modal backdrop")
	}
	// Clicking the backdrop dismisses the modal without clicking underneath.
	tt.ClickAt(backdropPt)
	tt.Frame()
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("clicking modal backdrop did not dismiss Settings modal")
	}
	if a.gallery.detail != "" {
		t.Fatalf("backdrop click leaked to discover row: detail=%q", a.gallery.detail)
	}
}
