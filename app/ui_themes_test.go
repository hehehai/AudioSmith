package main

import (
	"math"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/settings"
)

func TestColorThemePresetsAndDefaultUnchanged(t *testing.T) {
	t.Cleanup(func() {
		setColorTheme("")
		setAccent("teal")
	})

	if len(colorThemePresets) != 8 {
		t.Fatalf("len(colorThemePresets) = %d, want 8", len(colorThemePresets))
	}
	gotIDs := make([]string, len(colorThemePresets))
	for i, p := range colorThemePresets {
		gotIDs[i] = p.ID
	}
	if !slices.Equal(gotIDs, settings.ColorThemes) {
		t.Fatalf("preset IDs = %v, want %v", gotIDs, settings.ColorThemes)
	}
	if got := colorThemeNamed("unknown-theme").ID; got != "" {
		t.Fatalf("unknown colorThemeNamed = %q, want empty", got)
	}

	// Switch to a tinted theme then back to "" and verify exact default colours.
	setColorTheme("pine")
	setColorTheme("")

	light := tok(&ui.Theme{Dark: false})
	if light.G != lightGreys {
		t.Fatalf("default light greys changed: got %v", light.G)
	}
	if light.Bg != s.Hex("#ffffff") || light.Sidebar != s.Hex("#f7f7f7") || light.Line != s.Hex("#ebebeb") {
		t.Fatalf("default light surfaces changed: bg=%v side=%v line=%v", light.Bg, light.Sidebar, light.Line)
	}
	if light.Text != s.Hex("#111111") || light.Text2 != s.Hex("#6e6e6e") || light.Text3 != s.Hex("#a3a3a3") {
		t.Fatalf("default light texts changed: %v %v %v", light.Text, light.Text2, light.Text3)
	}
	if light.Accent != s.Hex("#0d9384") || light.OnAccent != s.Hex("#ffffff") {
		t.Fatalf("default light accent changed: acc=%v on=%v", light.Accent, light.OnAccent)
	}
	if light.AccentInk != s.Hex("#0d9384").Mix(s.Hex("#000000"), 0.18) {
		t.Fatalf("default light AccentInk changed: %v", light.AccentInk)
	}

	dark := tok(&ui.Theme{Dark: true})
	if dark.G != darkGreys {
		t.Fatalf("default dark greys changed: got %v", dark.G)
	}
	if dark.Bg != s.Hex("#151515") || dark.Sidebar != s.Hex("#1c1c1c") || dark.Line != s.Hex("#2b2b2b") {
		t.Fatalf("default dark surfaces changed: bg=%v side=%v line=%v", dark.Bg, dark.Sidebar, dark.Line)
	}
	if dark.Text != s.Hex("#f2f2f2") || dark.Text2 != s.Hex("#a3a3a3") || dark.Text3 != s.Hex("#6b6b6b") {
		t.Fatalf("default dark texts changed: %v %v %v", dark.Text, dark.Text2, dark.Text3)
	}
	if dark.Accent != s.Hex("#2bb3a3") || dark.OnAccent != s.Hex("#06201c") {
		t.Fatalf("default dark accent changed: acc=%v on=%v", dark.Accent, dark.OnAccent)
	}

	// setAccent continues to work for snapshot tests when colorTheme == "".
	setAccent("indigo")
	if got := tok(&ui.Theme{Dark: false}).Accent; got != s.Hex("#5752e0") {
		t.Fatalf("setAccent(indigo) light = %v, want #5752e0", got)
	}
	if got := tok(&ui.Theme{Dark: true}).Accent; got != s.Hex("#7d79f2") {
		t.Fatalf("setAccent(indigo) dark = %v, want #7d79f2", got)
	}
	setAccent("teal")
}

func TestColorThemeWCAGContrastAndDistinctness(t *testing.T) {
	t.Cleanup(func() {
		setColorTheme("")
		setAccent("teal")
	})

	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		seenBg := map[s.Color]string{}
		seenAccent := map[s.Color]string{}

		for _, p := range colorThemePresets {
			setColorTheme(p.ID)
			th := ui.LightTheme()
			if dark {
				th = ui.DarkTheme()
			}
			styleTheme(th)
			k := tok(th)

			name := p.ID
			if name == "" {
				name = "default"
			}
			if prev, dup := seenAccent[k.Accent]; dup {
				t.Errorf("%s/%s: duplicate Accent %v with %s", name, mode, k.Accent, prev)
			}
			seenAccent[k.Accent] = name
			if prev, dup := seenBg[k.Bg]; dup {
				t.Errorf("%s/%s: duplicate Bg %v with %s", name, mode, k.Bg, prev)
			}
			seenBg[k.Bg] = name

			if c := wcagContrast(k.Text, k.Bg); c < 7.0 {
				t.Errorf("%s/%s: Text/Bg contrast %.2f < 7.0", name, mode, c)
			}
			if c := wcagContrast(k.Text2, k.Bg); c < wcagAA {
				t.Errorf("%s/%s: Text2/Bg contrast %.2f < %.1f", name, mode, c, wcagAA)
			}
			if c := wcagContrast(k.AccentInk, k.Bg); c < wcagAA {
				t.Errorf("%s/%s: AccentInk/Bg contrast %.2f < %.1f", name, mode, c, wcagAA)
			}
			if p.ID != "" {
				if c := wcagContrast(k.Text2, k.G[3]); c < wcagAA {
					t.Errorf("%s/%s: Text2/G[3] contrast %.2f < %.1f", name, mode, c, wcagAA)
				}
				if c := wcagContrast(k.Text3, k.Bg); c < 3.0 {
					t.Errorf("%s/%s: Text3/Bg contrast %.2f < 3.0", name, mode, c)
				}
				if c := wcagContrast(k.Text3, k.Sidebar); c < 3.0 {
					t.Errorf("%s/%s: Text3/Sidebar contrast %.2f < 3.0", name, mode, c)
				}
				if c := wcagContrast(th.AccentText, th.Accent); c < wcagAA {
					t.Errorf("%s/%s: AccentText/Accent contrast %.2f < %.1f", name, mode, c, wcagAA)
				}
				// Tinted neutrals must carry visible tint (not pure grey).
				if k.Sidebar.R == k.Sidebar.G && k.Sidebar.G == k.Sidebar.B {
					t.Errorf("%s/%s: Sidebar %v has no hue tint", name, mode, k.Sidebar)
				}
			}
		}
	}
}

func TestColorThemeSettingsCardsAndLiveSwitch(t *testing.T) {
	t.Cleanup(func() {
		setColorTheme("")
		setAccent("teal")
		i18n.SetLocale("en")
	})
	origH := settingsH
	settingsH = 1200
	t.Cleanup(func() { settingsH = origH })

	a, _, tt := newTestApp(t)
	tt.Resize(1100, 1260)
	a.updateSettings(func(s *settings.Settings) {
		s.Appearance.Theme = "light"
		s.Appearance.ColorTheme = ""
	})
	a.navigate("/settings/general")
	settle(tt)

	clickCard := func(p colorThemePreset) {
		t.Helper()
		name := p.Name()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("theme card %q not found in %q", name, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		settle(tt)
	}

	// Sequence exercises light->light (snow->sakura), light->dark (midnight),
	// dark->dark (pine->graphite->sunset), dark->light (ocean), and reset to default.
	order := []struct {
		id       string
		wantMode string
		wantDark bool
	}{
		{"snow", "light", false},
		{"sakura", "light", false},
		{"midnight", "dark", true},
		{"pine", "dark", true},
		{"graphite", "dark", true},
		{"sunset", "dark", true},
		{"ocean", "light", false},
		{"", "light", false},
	}

	var prevBg, prevAccent s.Color
	for _, step := range order {
		p := colorThemeNamed(step.id)
		clickCard(p)

		if got := a.prefs.Appearance.ColorTheme; got != step.id {
			t.Fatalf("after clicking %q: ColorTheme = %q, want %q", p.Name(), got, step.id)
		}
		if got := a.prefs.Appearance.Theme; got != step.wantMode {
			t.Fatalf("after clicking %q: Theme = %q, want %q", p.Name(), got, step.wantMode)
		}
		wantThemeIdx := slices.Index(settings.Themes, step.wantMode)
		if a.theme != wantThemeIdx {
			t.Fatalf("after clicking %q: a.theme = %d, want %d", p.Name(), a.theme, wantThemeIdx)
		}
		th := a.uiCtx.Theme()
		if th.Dark != step.wantDark {
			t.Fatalf("after clicking %q: c.Theme().Dark = %v, want %v", p.Name(), th.Dark, step.wantDark)
		}
		wantTok := makeTokensFor(step.id, "teal", step.wantDark)
		if th.Background != wantTok.Bg {
			t.Fatalf("after clicking %q: Background = %v, want %v", p.Name(), th.Background, wantTok.Bg)
		}
		if th.Accent != wantTok.Accent {
			t.Fatalf("after clicking %q: Accent = %v, want %v", p.Name(), th.Accent, wantTok.Accent)
		}
		if prevBg.IsSet() && th.Background == prevBg && th.Accent == prevAccent {
			t.Fatalf("after clicking %q: theme colours did not update", p.Name())
		}
		prevBg, prevAccent = th.Background, th.Accent
	}

	// Verify rendered sidebar pixels update immediately across same-polarity dark->dark switch.
	a.settingsOpen = false
	a.bump()
	settle(tt)
	a.chooseColorTheme(colorThemeNamed("midnight"))
	settle(tt)
	imgMidnight := tt.Image()
	midPx := pixelAt(imgMidnight, 20, 300)
	a.chooseColorTheme(colorThemeNamed("pine"))
	settle(tt)
	imgPine := tt.Image()
	pinePx := pixelAt(imgPine, 20, 300)
	if colorDiff(midPx, pinePx) < 8 {
		t.Fatalf("sidebar pixel did not refresh on dark->dark switch (midnight %v vs pine %v)", midPx, pinePx)
	}

	// System mode: clicking any theme keeps Appearance.Theme == "system" and follows window polarity.
	a.navigate("/settings/general")
	a.updateSettings(func(s *settings.Settings) {
		s.Appearance.Theme = "system"
		s.Appearance.ColorTheme = ""
	})
	tt.SetDark(false)
	settle(tt)

	clickCard(colorThemeNamed("midnight"))
	if a.prefs.Appearance.Theme != "system" {
		t.Fatalf("system mode altered by clicking midnight: %q", a.prefs.Appearance.Theme)
	}
	if a.prefs.Appearance.ColorTheme != "midnight" {
		t.Fatalf("system mode ColorTheme = %q, want midnight", a.prefs.Appearance.ColorTheme)
	}
	wantLightMid := makeTokensFor("midnight", "teal", false)
	if got := a.uiCtx.Theme().Background; got != wantLightMid.Bg {
		t.Fatalf("system light midnight Bg = %v, want %v", got, wantLightMid.Bg)
	}
	if got := a.uiCtx.Theme().Accent; got != wantLightMid.Accent {
		t.Fatalf("system light midnight Accent = %v, want %v", got, wantLightMid.Accent)
	}
}

func TestColorThemeGridLayoutAllLocales(t *testing.T) {
	t.Cleanup(func() {
		setColorTheme("")
		setAccent("teal")
		i18n.SetLocale("en")
	})
	origH := settingsH
	settingsH = 1200
	t.Cleanup(func() { settingsH = origH })

	for _, loc := range []string{"en", "zh-Hans", "ja", "es"} {
		t.Run(loc, func(t *testing.T) {
			a, _, tt := newTestApp(t)
			tt.Resize(1100, 1260)
			a.updateSettings(func(s *settings.Settings) {
				s.General.Language = loc
				s.Appearance.Theme = "light"
				s.Appearance.ColorTheme = "snow"
			})
			a.navigate("/settings/general")

			els := map[string]ui.Element{}
			themeCardLaid = func(id string, el ui.Element) {
				els[id] = el
			}
			t.Cleanup(func() { themeCardLaid = nil })

			settle(tt)
			clear(els)
			a.bump()
			tt.Frame()

			if len(els) != 8 {
				t.Fatalf("%s: captured %d theme cards, want 8", loc, len(els))
			}

			var rects [8]ui.Rect
			var minW, maxW float32 = 1e9, 0
			for i, p := range colorThemePresets {
				el, ok := els[p.ID]
				if !ok {
					t.Fatalf("%s: missing element for card %q", loc, p.ID)
				}
				r := el.Bounds()
				if r.W < 80 || r.H < 70 {
					t.Fatalf("%s: card %q too small: %+v", loc, p.ID, r)
				}
				if r.X < 0 || r.X+r.W > 1100 {
					t.Fatalf("%s: card %q clipped horizontally: %+v", loc, p.ID, r)
				}
				if labelR, ok := tt.Find(p.Name()); ok {
					if labelR.X < r.X-1 || labelR.X+labelR.W > r.X+r.W+1 || labelR.Y < r.Y-1 || labelR.Y+labelR.H > r.Y+r.H+1 {
						t.Errorf("%s: label %q (%+v) extends outside card %q (%+v)", loc, p.Name(), labelR, p.ID, r)
					}
				}
				rects[i] = r
				minW = min(minW, r.W)
				maxW = max(maxW, r.W)
				if !tt.HasText(p.Name()) {
					t.Errorf("%s: card label %q not rendered", loc, p.Name())
				}
			}
			if maxW-minW > 1.0 {
				t.Errorf("%s: 4x2 card widths unequal: min=%.2f max=%.2f (diff=%.2f > 1px)", loc, minW, maxW, maxW-minW)
			}

			// Row 0 (0..3) and Row 1 (4..7): aligned Y, strictly non-overlapping X, Row 1 below Row 0.
			for row := range 2 {
				baseY := rects[row*4].Y
				for col := range 4 {
					r := rects[row*4+col]
					if math.Abs(float64(r.Y-baseY)) > 1.0 {
						t.Errorf("%s: row %d col %d Y=%.2f differs from base %.2f", loc, row, col, r.Y, baseY)
					}
					if col > 0 {
						prev := rects[row*4+col-1]
						if prev.X+prev.W > r.X+0.5 {
							t.Errorf("%s: row %d overlap col %d (%+v) vs col %d (%+v)", loc, row, col-1, prev, col, r)
						}
					}
				}
			}
			if rects[0].Y+rects[0].H > rects[4].Y+0.5 {
				t.Errorf("%s: row 0 (%+v) overlaps row 1 (%+v)", loc, rects[0], rects[4])
			}
		})
	}
}

func TestColorThemeCommandPaletteAndFeedbackWindow(t *testing.T) {
	t.Cleanup(func() {
		setColorTheme("")
		setAccent("teal")
		i18n.SetLocale("en")
	})

	f := newFeedbackTest(t)
	f.a.updateSettings(func(s *settings.Settings) {
		s.Appearance.Theme = "dark"
		s.Appearance.ColorTheme = ""
	})
	f.frames()

	// All 8 color-theme commands must appear in the command palette.
	cmds := f.a.commands()
	byID := map[string]command{}
	for _, cmd := range cmds {
		byID[cmd.id] = cmd
	}
	for _, p := range colorThemePresets {
		id := "color-theme/default"
		if p.ID != "" {
			id = "color-theme/" + p.ID
		}
		cmd, ok := byID[id]
		if !ok {
			t.Fatalf("missing palette command %q", id)
		}
		if p.ID == "" && cmd.enabled {
			t.Errorf("active default theme command should be disabled")
		}
		if p.ID != "" && !cmd.enabled {
			t.Errorf("inactive theme command %q should be enabled", id)
		}
	}

	// Executing a palette command switches both main window and feedback window palettes.
	byID["color-theme/pine"].run()
	f.frames()
	if f.a.prefs.Appearance.ColorTheme != "pine" {
		t.Fatalf("after command color-theme/pine: got %q", f.a.prefs.Appearance.ColorTheme)
	}
	wantDark := makeTokensFor("pine", "teal", true)
	wantLight := makeTokensFor("pine", "teal", false)
	if f.a.fbDark.Accent != wantDark.Accent || f.a.fbDark.Background != wantDark.Bg {
		t.Fatalf("feedback dark palette did not sync to pine: acc=%v bg=%v, want acc=%v bg=%v",
			f.a.fbDark.Accent, f.a.fbDark.Background, wantDark.Accent, wantDark.Bg)
	}
	if f.a.fbLight.Accent != wantLight.Accent || f.a.fbLight.Background != wantLight.Bg {
		t.Fatalf("feedback light palette did not sync to pine: acc=%v bg=%v, want acc=%v bg=%v",
			f.a.fbLight.Accent, f.a.fbLight.Background, wantLight.Accent, wantLight.Bg)
	}
}
