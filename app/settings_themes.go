package main

// Settings → General → Appearance → Theme: 8 colour themes laid out in a
// 4×2 visual preview card grid (row 1: 4 light themes; row 2: 4 dark
// themes). Each card sketches a miniature AudioSmith window fixed to its
// own light or dark preview (sidebar with active accent nav row, header
// bar, waveform card and two compact cards). Choosing a theme applies its
// palette immediately; when Appearance.Theme does not follow the system,
// it also switches light/dark to the theme's own polarity while keeping
// the segmented control and Follow the system's appearance switch below
// in sync.

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// themeCardCols is the fixed column count per row (8 presets → 4×2 grid).
const themeCardCols = 4

// themeCardLaid, when set in tests, observes each rendered theme card
// element so layout tests can verify exact card geometry.
var themeCardLaid func(id string, card ui.Element)

// themeNodeLaid, when set in tests, observes inner card nodes (card,
// frame, skeleton, title) for zero-shift geometry regression tests.
var themeNodeLaid func(key string, el ui.Element)

// innerRadius returns the concentric radius of an inset box padded by pad
// inside an outer radius, clamped to at least 4 DIPs.
func innerRadius(outer, pad float32) float32 { return max(outer-pad, 4) }

// colorThemeRow renders the Theme heading, description and 4×2 card grid
// inside Settings → General → Appearance.
func (a *app) colorThemeRow() {
	c := ui.Current()
	t := curTheme(c)
	gap := px(t, sp2)
	settingBlock("color-theme", func() {
		ui.Column().Style(style.Gap(px(t, 2))).Children(func() {
			ui.Text(i18n.T("Theme")).Style(style.SingleLine(true))
			caption(i18n.T("The colours of the window: its surfaces, sidebar, lines and accent."))
		})
		ui.Column().Key("theme-cards").Role(ui.RoleGroup).Label(i18n.T("Theme")).Style(
			style.Width(style.Fill),
			style.Gap(gap),
			style.Align(style.Stretch),
		).Children(func() {
			for rowIdx, start := 0, 0; start < len(colorThemePresets); rowIdx, start = rowIdx+1, start+themeCardCols {
				end := min(start+themeCardCols, len(colorThemePresets))
				ui.Row().Key(fmt.Sprintf("theme-cards-row-%d", rowIdx)).Style(
					style.Width(style.Fill),
					style.Gap(gap),
					style.Align(style.Stretch),
				).Children(func() {
					for _, p := range colorThemePresets[start:end] {
						// Zero-padding equal-basis slot so chosen (1.5 px border) vs
						// unchosen (1 px border) cards keep identical column widths.
						ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Stretch)).Children(func() {
							a.colorThemeCard(p)
						})
					}
					for pad := end - start; pad < themeCardCols; pad++ {
						ui.Box().Key(fmt.Sprintf("theme-pad-%d-%d", rowIdx, pad)).
							Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).PassThrough(true)
					}
				})
			}
		})
	})
}

// themeCardDark reports whether p's preview card shows its dark variant:
// always p's own (row 1 light, row 2 dark), independent of the window's
// current light/dark/system mode so the preview wall never flips.
func (a *app) themeCardDark(_ *ui.Context, p colorThemePreset) bool {
	return p.Dark
}

// colorThemeCard builds one selectable colour-theme card.
func (a *app) colorThemeCard(p colorThemePreset) {
	c := ui.Current()
	t := curTheme(c)
	id := p.ID
	key := "theme-" + id
	if id == "" {
		key = "theme-audiosmith"
	}
	name := p.Name()
	chosen := func() bool {
		_ = a.rev.Get()
		return a.prefs.Appearance.ColorTheme == id
	}
	hovered := ui.NewSignal(false)
	sw := p.Swatch(a.themeCardDark(c, p))
	radius := px(t, radiusCard)

	// Keep the button borderless with constant padding (6 + 1) and paint
	// the card background and 1 / 1.5 px border on a full-bleed absolute
	// child so switching or hovering never shifts card height, inner
	// skeleton, or rows below.
	card := ui.ButtonBase().Key(key).Label(name).Tooltip(name).Checked(chosen).Style(
		style.Width(style.Fill),
		style.MinWidth(0),
		style.Padding(px(t, 6)+1),
		style.Gap(px(t, 6)),
		style.Radius(radius),
		style.Direction(style.Vertical),
		style.Align(style.Stretch),
	).OnHover(func(in bool) {
		if hovered.Peek() != in {
			hovered.Set(in)
		}
	})
	if themeCardLaid != nil {
		themeCardLaid(id, card)
	}
	if themeNodeLaid != nil {
		themeNodeLaid(key, card)
	}
	card.Children(func() {
		frame := ui.Box().Key("frame").PassThrough(true).Style(
			style.Position(style.Absolute),
			style.Insets(0),
			style.Radius(radius),
			style.BorderWidth(func() float32 {
				if chosen() {
					return 1.5
				}
				return 1
			}),
			style.BorderColor(func() style.Color {
				k := tok(c.Theme())
				if chosen() {
					return k.Accent
				}
				if hovered.Get() {
					return k.Text3
				}
				return k.Line
			}),
			style.Background(func() style.Color {
				if chosen() {
					return tok(c.Theme()).AccentSoft
				}
				return style.Transparent
			}),
		)
		if themeNodeLaid != nil {
			themeNodeLaid(key+"-frame", frame)
		}
		sk := themeSkeleton(t, sw)
		if themeNodeLaid != nil {
			themeNodeLaid(key+"-skeleton", sk)
		}
		title := ui.Text(name).Style(
			style.FontSize(px(t, fsCaption)),
			style.SingleLine(true),
			style.Ellipsis("…"),
			style.MinWidth(0),
			style.TextAlign(style.Center),
		).PassThrough(true)
		if themeNodeLaid != nil {
			themeNodeLaid(key+"-title", title)
		}
	})
	card.OnClick(func() {
		a.chooseColorTheme(p)
	})
}

// chooseColorTheme selects p as the active colour theme. When the window
// does not follow the system, choosing any card (including the default
// AudioSmith light theme) uniformly aligns Appearance.Theme with p's own
// polarity (row 1 light, row 2 dark).
func (a *app) chooseColorTheme(p colorThemePreset) {
	mode := ""
	if a.prefs.Appearance.Theme != "system" {
		mode = "light"
		if p.Dark {
			mode = "dark"
		}
	}
	if mode != "" {
		a.theme = max(0, slices.Index(settings.Themes, mode))
		a.followSystem = false
	}
	a.updateSettings(func(s *settings.Settings) {
		s.Appearance.ColorTheme = p.ID
		if mode != "" {
			s.Appearance.Theme = mode
		}
	})
}

// followSystemRow renders "Follow the system's appearance" right below
// "Light or dark": turning it on sets Theme = "system"; turning it off
// locks Theme to the window's current light/dark polarity so the screen
// does not jump.
func (a *app) followSystemRow() {
	c := ui.Current()
	settingRow("follow-system", i18n.T("Follow the system's appearance"), i18n.T("Light or dark as the system is, in the theme's colours."), func() {
		ui.Switch(usePtr(a, &a.followSystem), "").Key("follow-system-switch").Label(i18n.T("Follow the system's appearance")).OnChange(func() {
			a.pullPtr(&a.followSystem)
			defer a.bump()
			mode := "system"
			if !a.followSystem {
				mode = "light"
				if ui.Untrack(c.Theme).Dark {
					mode = "dark"
				}
			}
			a.theme = max(0, slices.Index(settings.Themes, mode))
			a.updateSettings(func(s *settings.Settings) { s.Appearance.Theme = mode })
		})
	})
}

// themeSkeleton draws a miniature AudioSmith window preview in sw's static
// colours: left 32% sidebar with an accent-highlighted active nav pill,
// right header bar, waveform progress card, and two compact cards beneath it.
func themeSkeleton(t *ui.Theme, sw themeSwatch) ui.Element {
	p := func(n float32) float32 { return px(t, n) }
	bar := func(w style.Length, h float32, col style.Color) {
		ui.Box().Style(
			style.Width(w),
			style.Height(p(h)),
			style.Radius(p(1.5)),
			style.NoShrink(true),
			style.Background(col),
		).PassThrough(true)
	}

	return ui.Row().Key("skeleton").Style(
		style.Width(style.Fill),
		style.Height(p(76)),
		style.Overflow(style.Clip),
		style.Align(style.Stretch),
		style.Radius(p(innerRadius(radiusCard, 6))),
		style.BorderWidth(1),
		style.BorderColor(sw.Line),
		style.Background(sw.Bg),
	).PassThrough(true).Children(func() {
		// Left sidebar (32%).
		ui.Column().Style(
			style.Width(style.Percent(32)),
			style.NoShrink(true),
			style.Padding(p(5), p(4)),
			style.Gap(p(4)),
			style.Background(sw.Sidebar),
		).PassThrough(true).Children(func() {
			bar(style.Percent(58), 3, sw.Muted)
			// Active nav row highlighted in the theme accent.
			ui.Row().Style(
				style.Height(p(8)),
				style.Radius(p(2.5)),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Padding(0, p(3)),
				style.Gap(p(2.5)),
				style.Background(sw.Accent.Alpha(0.22)),
			).PassThrough(true).Children(func() {
				ui.Box().Style(
					style.Width(p(3)),
					style.Height(p(3)),
					style.Radius(p(1.5)),
					style.NoShrink(true),
					style.Background(sw.Accent),
				).PassThrough(true)
				ui.Box().Style(
					style.Grow(1),
					style.Height(p(2.5)),
					style.Radius(p(1.25)),
					style.Background(sw.Accent),
				).PassThrough(true)
			})
			bar(style.Percent(78), 3, sw.Muted)
			bar(style.Percent(52), 3, sw.Muted)
		})

		// Right content area: top bar, audio waveform card, two compact cards.
		ui.Column().Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Padding(p(5)),
			style.Gap(p(4)),
		).PassThrough(true).Children(func() {
			// Header strip.
			ui.Row().Style(style.Gap(p(3)), style.Align(style.Center), style.NoShrink(true)).PassThrough(true).Children(func() {
				bar(style.Percent(42), 3, sw.Text.Alpha(0.55))
				ui.Box().Style(style.Grow(1)).PassThrough(true)
				bar(style.Px(p(6)), 3, sw.Muted)
				bar(style.Px(p(6)), 3, sw.Muted)
			})
			// Audio waveform card.
			waveHeights := [...]float32{6, 11, 15, 9, 14, 10, 16, 8, 5}
			ui.Row().Style(
				style.Grow(1),
				style.Basis(0),
				style.Radius(p(2.5)),
				style.Padding(p(3), p(5)),
				style.Gap(p(2)),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Background(sw.Card),
			).PassThrough(true).Children(func() {
				for i, h := range waveHeights {
					col := sw.Muted
					if i < 5 {
						col = sw.Accent
					}
					ui.Box().Style(
						style.Width(p(2)),
						style.Height(p(h)),
						style.Radius(p(1)),
						style.Background(col),
					).PassThrough(true)
				}
			})
			// Two compact voice/project cards below.
			ui.Row().Style(
				style.Height(p(18)),
				style.NoShrink(true),
				style.Gap(p(3)),
				style.Align(style.Stretch),
			).PassThrough(true).Children(func() {
				for range 2 {
					ui.Box().Style(
						style.Grow(1),
						style.Basis(0),
						style.Radius(p(2.5)),
						style.Background(sw.Thumb),
					).PassThrough(true)
				}
			})
		})
	})
}
