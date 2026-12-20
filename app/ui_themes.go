package main

// The Settings theme grid uses the ActNow family's eight shared presets.
// AudioSmith keeps its own localized names and strict persisted-ID policy.

import (
	s "github.com/egoist/mygo/style"
	"github.com/hehehai/actnowkit/theme"

	"github.com/hehehai/AudioSmith/internal/i18n"
)

// colorThemePreset adds AudioSmith's display/search names to a shared preset.
type colorThemePreset struct {
	theme.Preset
	enName string
}

var colorThemePresets = func() []colorThemePreset {
	presets := make([]colorThemePreset, 0, len(theme.Presets))
	for _, p := range theme.Presets {
		name := p.EnName
		if p.ID == theme.IDDefault {
			name = "AudioSmith"
		}
		presets = append(presets, colorThemePreset{Preset: p, enName: name})
	}
	return presets
}()

// Name returns the theme's localized display name.
func (p colorThemePreset) Name() string {
	switch p.ID {
	case theme.IDSnow:
		return i18n.T("Snow Blue")
	case theme.IDSakura:
		return i18n.T("Sakura Pink")
	case theme.IDPaper:
		return i18n.T("Soft Ivory")
	case theme.IDMidnight:
		return i18n.T("Midnight Purple")
	case theme.IDGraphite:
		return i18n.T("Graphite Gold")
	case theme.IDPine:
		return i18n.T("Pine Green")
	case theme.IDSunset:
		return i18n.T("Sunset Orange")
	}
	return i18n.X("theme", "AudioSmith")
}

// colorThemeNamed returns the preset matching id, falling back to
// AudioSmith's default neutral preset.
func colorThemeNamed(id string) colorThemePreset {
	for _, p := range colorThemePresets {
		if p.ID == id {
			return p
		}
	}
	return colorThemePresets[0]
}

// themeSwatch holds the MyGo preview colours of a Settings theme card.
type themeSwatch struct {
	Bg, Sidebar, Card, Thumb, Line, Muted, Text, Accent s.Color
}

func (p colorThemePreset) Swatch(dark bool) themeSwatch {
	sw := p.Preset.Swatch(dark)
	return themeSwatch{
		Bg: styleColor(sw.Bg), Sidebar: styleColor(sw.Sidebar), Card: styleColor(sw.Card),
		Thumb: styleColor(sw.Thumb), Line: styleColor(sw.Line), Muted: styleColor(sw.Muted),
		Text: styleColor(sw.Text), Accent: styleColor(sw.Accent),
	}
}

const wcagAA = theme.MinContrast

func wcagContrast(fg, bg s.Color) float64 {
	color := func(c s.Color) theme.Color { return theme.Color{R: c.R, G: c.G, B: c.B, A: c.A} }
	return theme.Contrast(color(fg), color(bg))
}
