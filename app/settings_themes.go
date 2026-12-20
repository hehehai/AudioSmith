package main

// Settings → General → Appearance → Theme: 8 colour themes laid out in a
// 4×2 visual preview card grid. Each card sketches a miniature AudioSmith
// window (sidebar with active accent nav row, header bar, waveform card
// and two compact cards) in that theme's colours. Choosing a non-default
// theme applies its palette immediately; when Appearance.Theme does not
// follow the system, it also switches light/dark to the theme's native
// polarity while keeping the segmented control below free to override.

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
// follows the current window polarity for the default theme or when
// Appearance.Theme is "system", otherwise shows p's native polarity.
func (a *app) themeCardDark(c *ui.Context, p colorThemePreset) bool {
	_ = a.rev.Get()
	if p.ID == "" || a.prefs.Appearance.Theme == "system" {
		return c.Theme().Dark
	}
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
	sw := func() themeSwatch { return p.Swatch(a.themeCardDark(c, p)) }

	hoverBorder := tok(t).Text3
	if a.prefs.Appearance.ColorTheme == id {
		hoverBorder = tok(t).Accent
	}

	card := ui.ButtonBase().Key(key).Label(name).Tooltip(name).Checked(chosen).Style(
		style.Width(style.Fill),
		style.MinWidth(0),
		style.Padding(px(t, 6)),
		style.Gap(px(t, 6)),
		style.Radius(px(t, radiusCard)),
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
			return k.Line
		}),
		style.Background(func() style.Color {
			if chosen() {
				return tok(c.Theme()).AccentSoft
			}
			return style.Transparent
		}),
		style.Hover(style.BorderColor(hoverBorder)),
		style.Direction(style.Vertical),
		style.Align(style.Stretch),
	)
	card.Children(func() {
		themeSkeleton(t, sw)
		ui.Text(name).Style(
			style.FontSize(px(t, fsCaption)),
			style.SingleLine(true),
			style.Ellipsis("…"),
			style.MinWidth(0),
			style.TextAlign(style.Center),
		).PassThrough(true)
	})
	card.OnClick(func() {
		a.chooseColorTheme(p)
	})
	if themeCardLaid != nil {
		themeCardLaid(id, card)
	}
}

// chooseColorTheme selects p as the active colour theme. When the window
// does not follow the system, choosing a non-default theme also aligns
// Appearance.Theme (and the segmented control below) with p's native
// polarity.
func (a *app) chooseColorTheme(p colorThemePreset) {
	mode := ""
	if a.prefs.Appearance.Theme != "system" && p.ID != "" {
		mode = "light"
		if p.Dark {
			mode = "dark"
		}
	}
	if mode != "" {
		a.theme = max(0, slices.Index(settings.Themes, mode))
	}
	a.updateSettings(func(s *settings.Settings) {
		s.Appearance.ColorTheme = p.ID
		if mode != "" {
			s.Appearance.Theme = mode
		}
	})
}

// themeSkeleton draws a miniature AudioSmith window preview in sw's colours:
// left sidebar with an accent-highlighted active nav pill, right header bar,
// waveform progress card, and two compact cards beneath it.
func themeSkeleton(t *ui.Theme, sw func() themeSwatch) {
	p := func(n float32) float32 { return px(t, n) }
	bar := func(w style.Length, h float32, col func(themeSwatch) style.Color) {
		ui.Box().Style(
			style.Width(w),
			style.Height(p(h)),
			style.Radius(p(1.5)),
			style.NoShrink(true),
			style.Background(func() style.Color { return col(sw()) }),
		).PassThrough(true)
	}
	muted := func(k themeSwatch) style.Color { return k.Muted }

	ui.Row().Key("skeleton").Style(
		style.Width(style.Fill),
		style.Height(p(76)),
		style.Overflow(style.Clip),
		style.Align(style.Stretch),
		style.Radius(p(innerRadius(radiusCard, 6))),
		style.BorderWidth(1),
		style.BorderColor(func() style.Color { return sw().Line }),
		style.Background(func() style.Color { return sw().Bg }),
	).PassThrough(true).Children(func() {
		// Left sidebar.
		ui.Column().Style(
			style.Width(style.Percent(31)),
			style.NoShrink(true),
			style.Padding(p(5), p(4)),
			style.Gap(p(4)),
			style.Background(func() style.Color { return sw().Sidebar }),
		).PassThrough(true).Children(func() {
			bar(style.Percent(58), 3, muted)
			// Active nav row highlighted in the theme accent.
			ui.Row().Style(
				style.Height(p(8)),
				style.Radius(p(2.5)),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Padding(0, p(3)),
				style.Gap(p(2.5)),
				style.Background(func() style.Color { return sw().Accent.Alpha(0.22) }),
			).PassThrough(true).Children(func() {
				ui.Box().Style(
					style.Width(p(3)),
					style.Height(p(3)),
					style.Radius(p(1.5)),
					style.NoShrink(true),
					style.Background(func() style.Color { return sw().Accent }),
				).PassThrough(true)
				ui.Box().Style(
					style.Grow(1),
					style.Height(p(2.5)),
					style.Radius(p(1.25)),
					style.Background(func() style.Color { return sw().Accent }),
				).PassThrough(true)
			})
			bar(style.Percent(78), 3, muted)
			bar(style.Percent(52), 3, muted)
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
				bar(style.Percent(42), 3, func(k themeSwatch) style.Color { return k.Text.Alpha(0.55) })
				ui.Box().Style(style.Grow(1)).PassThrough(true)
				bar(style.Px(p(6)), 3, muted)
				bar(style.Px(p(6)), 3, muted)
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
				style.Background(func() style.Color { return sw().Card }),
			).PassThrough(true).Children(func() {
				for i, h := range waveHeights {
					played := i < 5
					ui.Box().Style(
						style.Width(p(2)),
						style.Height(p(h)),
						style.Radius(p(1)),
						style.Background(func() style.Color {
							if played {
								return sw().Accent
							}
							return sw().Muted
						}),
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
						style.Background(func() style.Color { return sw().Thumb }),
					).PassThrough(true)
				}
			})
		})
	})
}
