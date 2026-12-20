package main

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/settings"
	"github.com/hehehai/AudioSmith/internal/voicevox"
)

func rgbaLuma(c color.RGBA) float64 {
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

func TestDarkModeReactiveBackgroundsAndSystemFollow(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/studio")
	tt.Frame()

	// Sample a sidebar pixel (left column, lower blank area) and a canvas pixel (right area).
	sample := func() (side, canvas color.RGBA) {
		img := tt.Image()
		b := img.Bounds()
		// Sidebar is 200px wide on left; sample near bottom-left background away from items.
		side = img.RGBAAt(b.Min.X+12, b.Max.Y-160)
		// Main canvas header/body area on the right.
		canvas = img.RGBAAt(b.Max.X-40, b.Min.Y+80)
		return side, canvas
	}

	// 1. Light mode baseline: both sidebar and canvas are bright.
	a.updateSettings(func(s *settings.Settings) { s.Appearance.Theme = "light" })
	tt.Frame()
	tt.Frame()
	lightSide, lightCanvas := sample()
	if rgbaLuma(lightSide) < 200 || rgbaLuma(lightCanvas) < 200 {
		t.Fatalf("light mode should have bright backgrounds, got side=%v canvas=%v", lightSide, lightCanvas)
	}

	// 2. Explicit Dark mode: BOTH sidebar and canvas must switch to dark reactively!
	a.updateSettings(func(s *settings.Settings) { s.Appearance.Theme = "dark" })
	tt.Frame()
	tt.Frame()
	darkSide, darkCanvas := sample()
	if rgbaLuma(darkSide) > 60 || rgbaLuma(darkCanvas) > 60 {
		t.Fatalf("dark mode backgrounds stuck on light! got side=%v (luma=%.1f) canvas=%v (luma=%.1f)",
			darkSide, rgbaLuma(darkSide), darkCanvas, rgbaLuma(darkCanvas))
	}

	// 3. System mode: must preserve OS dark/light auto-follow via SetThemes!
	a.updateSettings(func(s *settings.Settings) { s.Appearance.Theme = "system" })
	tt.SetDark(false)
	tt.Frame()
	tt.Frame()
	sysLightSide, sysLightCanvas := sample()
	if rgbaLuma(sysLightSide) < 200 || rgbaLuma(sysLightCanvas) < 200 {
		t.Fatalf("system mode + OS light should be bright, got side=%v canvas=%v", sysLightSide, sysLightCanvas)
	}
	tt.SetDark(true)
	tt.Frame()
	tt.Frame()
	sysDarkSide, sysDarkCanvas := sample()
	if rgbaLuma(sysDarkSide) > 60 || rgbaLuma(sysDarkCanvas) > 60 {
		t.Fatalf("system mode + OS dark should auto-follow dark, got side=%v canvas=%v", sysDarkSide, sysDarkCanvas)
	}
}

func TestScaleDoesNotCompoundOnRepeatedApplyTheme(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.updateSettings(func(s *settings.Settings) {
		s.Appearance.Theme = "light"
		s.Appearance.Scale = 1.25
	})
	tt.Frame()
	firstSize := a.uiCtx.Theme().FontSize
	wantSize := ui.LightTheme().FontSize * 1.25
	if math.Abs(float64(firstSize-wantSize)) > 0.2 {
		t.Fatalf("initial scaled FontSize = %.2f, want ~%.2f", firstSize, wantSize)
	}

	// Repeatedly toggle ReduceMotion to re-trigger applyTheme(): FontSize must NOT grow!
	for range 4 {
		a.updateSettings(func(s *settings.Settings) {
			s.Appearance.ReduceMotion = !s.Appearance.ReduceMotion
		})
		tt.Frame()
	}
	afterSize := a.uiCtx.Theme().FontSize
	if math.Abs(float64(afterSize-firstSize)) > 0.2 {
		t.Fatalf("FontSize compounded across applyTheme calls: first=%.2f after=%.2f", firstSize, afterSize)
	}
}

func TestSidebarActiveItemHighContrastAndNeutralIcons(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.updateSettings(func(s *settings.Settings) { s.Appearance.Theme = "light" })
	a.navigate("/studio")
	tt.Frame()

	// Click "Text to speech" in the sidebar so the sidebar holds focus.
	r, ok := tt.Find("Text to speech")
	if !ok {
		t.Fatal("cannot find sidebar item 'Text to speech'")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	tt.Frame()

	img := tt.Image()
	// Inside the focused active item in light mode:
	// - background should be subtle neutral grey (not bright teal),
	// - text/icon must contain dark high-contrast pixels (luma < 90), NEVER white-on-light-grey!
	minLuma := 255.0
	tealPixels := 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			c := img.RGBAAt(x, y)
			if l := rgbaLuma(c); l < minLuma {
				minLuma = l
			}
			// Brand teal (#0d9384) has high G & B relative to R.
			if int(c.G)-int(c.R) > 60 && int(c.B)-int(c.R) > 50 {
				tealPixels++
			}
		}
	}
	if minLuma > 90 {
		t.Fatalf("focused active sidebar item lacks dark high-contrast text/icon in light mode (minLuma=%.1f)", minLuma)
	}
	if tealPixels > 0 {
		t.Fatalf("focused active sidebar item has %d unexpected brand-teal pixels", tealPixels)
	}

	// Unselected sidebar item ("Voices") must also have zero bright-teal icon pixels.
	ur, ok := tt.Find("Voices")
	if !ok {
		t.Fatal("cannot find unselected sidebar item 'Voices'")
	}
	unselectedTeal := 0
	for y := int(ur.Y); y < int(ur.Y+ur.H); y++ {
		for x := int(ur.X); x < int(ur.X+ur.W); x++ {
			c := img.RGBAAt(x, y)
			if int(c.G)-int(c.R) > 60 && int(c.B)-int(c.R) > 50 {
				unselectedTeal++
			}
		}
	}
	if unselectedTeal > 0 {
		t.Fatalf("unselected sidebar item 'Voices' has %d neon-teal icon pixels", unselectedTeal)
	}
}

func TestSixModalsAndPopoversCloseCleanly(t *testing.T) {
	t.Run("removeSharedDialog", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		entry := catalog.Builtin().ForTask(catalog.TaskTTS)[0]
		a.deleting = entry
		a.deleteAsk = true
		a.deleteShared = []string{"Dicta"}
		a.navigate("/settings/models")
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if a.deleteAsk || a.deleteAllAsk {
			t.Fatalf("removeSharedDialog stayed open after Escape: deleteAsk=%v deleteAllAsk=%v", a.deleteAsk, a.deleteAllAsk)
		}
	})

	t.Run("characterAskModal", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.vvAsk = &characterAsk{
			voice: "vv:1",
			name:  "Zundamon",
			terms: voicevox.Terms{Credit: "VOICEVOX:ずんだもん"},
		}
		a.bump()
		tt.Frame()
		if !tt.HasText("Terms of Zundamon") {
			t.Fatal("characterAskModal did not open")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if a.vvAsk != nil {
			t.Fatalf("characterAskModal stayed open after Escape")
		}
	})

	t.Run("onboarding", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.obOpen = true
		a.bump()
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if a.obOpen {
			t.Fatalf("onboarding modal stayed open after Escape")
		}
	})

	t.Run("settingsStorageDialogs", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.resetAsk = "settings"
		a.navigate("/settings/advanced")
		tt.Frame()
		if !tt.HasText("Reset all settings?") {
			t.Fatal("reset settings dialog did not open")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if a.resetAsk != "" {
			t.Fatalf("reset settings dialog stayed open after Escape: resetAsk=%q", a.resetAsk)
		}

		a.resetAsk = "everything"
		a.bump()
		tt.Frame()
		if !tt.HasText("Erase everything?") {
			t.Fatal("erase everything dialog did not open")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if a.resetAsk != "" {
			t.Fatalf("erase everything dialog stayed open after Escape: resetAsk=%q", a.resetAsk)
		}
	})

	t.Run("updatePanel", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.updates.panelOpen = true
		a.bump()
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if a.updates.panelOpen {
			t.Fatalf("updatePanel stayed open after Escape")
		}
	})

	t.Run("voicePicker", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.voices = []core.Voice{{ID: "v1", Name: "Alpha"}}
		a.navigate("/studio")
		tt.Frame()
		// Open the studio voice picker popover via its trigger, then close with Escape.
		if a.voicePickers.open == nil {
			a.voicePickers.open = map[string]bool{}
		}
		a.voicePickers.open["studio-voice"] = true
		a.bump()
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if a.voicePickers.open["studio-voice"] {
			t.Fatalf("voicePicker stayed open after Escape")
		}
	})
}

func TestTooltipDelayFadeRadiiAndReduceMotion(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Frame()
	th := a.uiCtx.Theme()
	if th.TooltipDelay != 750*time.Millisecond {
		t.Fatalf("TooltipDelay = %v, want 750ms", th.TooltipDelay)
	}
	if !th.TooltipRest {
		t.Fatalf("TooltipRest = false, want true")
	}
	if th.TooltipFadeIn != 0 || th.TooltipFadeOut != 0 {
		t.Fatalf("TooltipFadeIn/Out = %v/%v, want 0/0 (no translucent fade ghosts)", th.TooltipFadeIn, th.TooltipFadeOut)
	}
	if th.Radius != radiusControl || th.PopupRadius != radiusMenu || th.DialogRadius != radiusDialog || th.TooltipRadius != radiusTag {
		t.Fatalf("unexpected theme radii: Radius=%v Popup=%v Dialog=%v Tooltip=%v",
			th.Radius, th.PopupRadius, th.DialogRadius, th.TooltipRadius)
	}

	// With testMotion=true and ReduceMotion=false, main router uses PageAuto
	// (sliding deeper/back, fading across top-level pages) and Settings uses
	// PageFade with 150ms animation.
	a.testMotion = true
	a.prefs.Appearance.ReduceMotion = false
	a.applyRouterMotion()
	if a.router.Transition != ui.PageAuto {
		t.Fatalf("expected main router PageAuto, got transition=%v", a.router.Transition)
	}
	if a.setRouter.Transition != ui.PageFade || a.setRouter.Animation == nil || a.setRouter.Animation.Duration != motionPageDur {
		t.Fatalf("expected setRouter PageFade (%v), got transition=%v anim=%+v", motionPageDur, a.setRouter.Transition, a.setRouter.Animation)
	}

	// With ReduceMotion=true, both routers switch to PageNone.
	a.updateSettings(func(s *settings.Settings) { s.Appearance.ReduceMotion = true })
	tt.Frame()
	if a.router.Transition != ui.PageNone || a.setRouter.Transition != ui.PageNone {
		t.Fatalf("expected PageNone when ReduceMotion=true, got main=%v set=%v", a.router.Transition, a.setRouter.Transition)
	}
}

func TestSliderPtrDoesNotBumpAndLocalPtrDoesNotLeak(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/studio")
	tt.Frame()
	basePtrs := len(a.ptrs)
	for range 5 {
		a.bump()
		tt.Frame()
	}
	if got := len(a.ptrs); got != basePtrs {
		t.Fatalf("a.ptrs leaked across bumps: before=%d after=%d", basePtrs, got)
	}
}

func sampleTooltipExtremes(img *image.RGBA, r ui.Rect) (bg, fg s.Color, contrast float64) {
	b := img.Bounds()
	minX := max(b.Min.X, int(math.Floor(float64(r.X)))+2)
	maxX := min(b.Max.X, int(math.Ceil(float64(r.X+r.W)))-2)
	minY := max(b.Min.Y, int(math.Floor(float64(r.Y)))+2)
	maxY := min(b.Max.Y, int(math.Ceil(float64(r.Y+r.H)))-2)
	hist := make(map[s.Color]int)
	var bgCol s.Color
	bestCount := 0
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			c := img.RGBAAt(x, y)
			sc := s.RGBA(c.R, c.G, c.B, float32(c.A)/255)
			hist[sc]++
			if hist[sc] > bestCount {
				bestCount = hist[sc]
				bgCol = sc
			}
		}
	}
	fgCol := bgCol
	bestCR := 1.0
	for sc := range hist {
		if cr := wcagContrast(sc, bgCol); cr > bestCR {
			bestCR = cr
			fgCol = sc
		}
	}
	return bgCol, fgCol, bestCR
}

func absDiff8(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

// TestTooltipInstantOpaqueNoFadeGhostsAcrossThemes verifies that across all
// 8 color themes (light and dark), tooltips appear immediately at full opacity
// with >= 7:1 rendered contrast and vanish cleanly without translucent or
// blank-text fade ghosts when moving rapidly across adjacent rows.
func TestTooltipInstantOpaqueNoFadeGhostsAcrossThemes(t *testing.T) {
	prevTheme := colorThemeID()
	t.Cleanup(func() { setColorTheme(prevTheme) })

	for _, p := range colorThemePresets {
		for _, dark := range []bool{false, true} {
			mode := "light"
			if dark {
				mode = "dark"
			}
			setColorTheme(p.ID)
			var th ui.Theme
			if dark {
				th = *ui.DarkTheme()
			} else {
				th = *ui.LightTheme()
			}
			styleTheme(&th)

			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(&th)
				c.SetTooltipStyle(tooltipStyle())
				k := tok(c.Theme())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.Bg), s.Padding(30), s.Gap(8)).Children(func() {
					ui.ButtonBase().Style(s.Width(220), s.Height(36), s.Background(k.Bg)).Label("row-1").Tooltip("Open the voice's details")
					ui.ButtonBase().Style(s.Width(220), s.Height(36), s.Background(k.Bg)).Label("row-2").Tooltip("Second voice details")
				})
			}, 420, 220)

			tt.Frame()
			r1, ok1 := tt.Find("row-1")
			r2, ok2 := tt.Find("row-2")
			if !ok1 || !ok2 {
				tt.Close()
				t.Fatalf("%s/%s: rows not found", p.ID, mode)
			}

			// Hover row-1 until tooltip appears: must be 100% opaque immediately.
			tt.MoveTo(ui.Point{X: r1.X + 40, Y: r1.Y + 18})
			tt.Advance(tooltipDelay + 16*time.Millisecond)
			if !tt.HasText("Open the voice's details") {
				tt.Close()
				t.Fatalf("%s/%s: tooltip did not show", p.ID, mode)
			}
			if tt.Animating() {
				t.Errorf("%s/%s: tooltip still animating opacity on enter", p.ID, mode)
			}
			tr, ok := tt.Find("Open the voice's details")
			if !ok {
				tt.Close()
				t.Fatalf("%s/%s: tooltip rect not found", p.ID, mode)
			}
			bg, fg, cr := sampleTooltipExtremes(tt.Image(), tr)
			if absDiff8(bg.R, th.Inverse.R) > 3 || absDiff8(bg.G, th.Inverse.G) > 3 || absDiff8(bg.B, th.Inverse.B) > 3 {
				t.Errorf("%s/%s: tooltip bg %v != Inverse %v (translucent fade ghost)", p.ID, mode, bg, th.Inverse)
			}
			if cr < 7.0 {
				t.Errorf("%s/%s: tooltip rendered contrast %.2f < 7.0 (fg=%v bg=%v)", p.ID, mode, cr, fg, bg)
			}

			// Rapidly switch to row-2: old tooltip must be gone immediately (no double ghosts).
			tt.MoveTo(ui.Point{X: r2.X + 40, Y: r2.Y + 18})
			tt.Advance(32 * time.Millisecond)
			if tt.HasText("Open the voice's details") {
				t.Errorf("%s/%s: old tooltip lingered after moving to row-2", p.ID, mode)
			}
			if tt.Animating() {
				t.Errorf("%s/%s: tooltip animating fade ghost across row switch", p.ID, mode)
			}

			// Move off both rows: no lingering tooltip or exit animation.
			tt.MoveTo(ui.Point{X: 5, Y: 5})
			tt.Advance(16 * time.Millisecond)
			if tt.HasText("Open the voice's details") || tt.HasText("Second voice details") {
				t.Errorf("%s/%s: tooltip lingered after pointer left rows", p.ID, mode)
			}
			if tt.Animating() {
				t.Errorf("%s/%s: tooltip animating exit fade after pointer left", p.ID, mode)
			}
			tt.Close()
		}
	}
}
