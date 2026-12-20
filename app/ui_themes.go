package main

// Colour themes (Settings → General → Appearance → Theme): AudioSmith's
// own neutral look (""), plus seven tinted themes in light and dark
// variants. A tinted variant preserves the OKLab lightness of the
// neutral grey scale while adding subtle theme hue chroma, then uses
// WCAG relative-luminance contrast to keep secondary text, tertiary
// text, accent ink and accent text readable across all 16 variants.

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

// themeVariant defines the OKLCH tint parameters and accent hex for one
// appearance (light or dark) of a colour theme.
type themeVariant struct {
	Hue, Surface, Text float64
	Accent             string
}

// colorThemePreset describes one selectable colour theme. ID matches
// settings.ColorThemes ("" is AudioSmith's default neutral theme).
// Dark marks the theme's native polarity used when Appearance.Theme
// does not follow the system.
type colorThemePreset struct {
	ID          string
	enName      string
	Dark        bool
	light, dark themeVariant
}

// colorThemePresets lists the 8 colour themes in Settings → Appearance's
// 4×2 grid order: row 1 is the four light themes (AudioSmith, Snow Blue,
// Sakura Pink, Soft Ivory) and row 2 is the four dark themes (Midnight
// Purple, Graphite Gold, Pine Green, Sunset Orange).
var colorThemePresets = []colorThemePreset{
	// Row 1: 4 light themes (Dark: false).
	{ID: "", enName: "AudioSmith"},
	{"snow", "Snow Blue", false, themeVariant{262, 0.020, 0.022, "#2563eb"}, themeVariant{262, 0.024, 0.016, "#5b8cff"}},
	{"sakura", "Sakura Pink", false, themeVariant{358, 0.022, 0.020, "#b03a6a"}, themeVariant{352, 0.022, 0.014, "#f2709f"}},
	{"paper", "Soft Ivory", false, themeVariant{75, 0.007, 0.010, "#b85d3b"}, themeVariant{60, 0.012, 0.010, "#e58c6a"}},
	// Row 2: 4 dark themes (Dark: true).
	{"midnight", "Midnight Purple", true, themeVariant{292, 0.022, 0.020, "#5b45e0"}, themeVariant{292, 0.010, 0.012, "#7c6cff"}},
	{"graphite", "Graphite Gold", true, themeVariant{275, 0.008, 0.008, "#9a6400"}, themeVariant{275, 0.009, 0.008, "#f0b849"}},
	{"pine", "Pine Green", true, themeVariant{168, 0.024, 0.022, "#0f7a55"}, themeVariant{175, 0.026, 0.016, "#46d79e"}},
	{"sunset", "Sunset Orange", true, themeVariant{50, 0.022, 0.020, "#c2510f"}, themeVariant{28, 0.024, 0.016, "#ff8a4c"}},
}

// Name returns the theme's localized display name.
func (p colorThemePreset) Name() string {
	switch p.ID {
	case "snow":
		return i18n.T("Snow Blue")
	case "sakura":
		return i18n.T("Sakura Pink")
	case "paper":
		return i18n.T("Soft Ivory")
	case "midnight":
		return i18n.T("Midnight Purple")
	case "graphite":
		return i18n.T("Graphite Gold")
	case "pine":
		return i18n.T("Pine Green")
	case "sunset":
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

// variant returns p's tint parameters for dark/light, or ok=false for
// AudioSmith's untinted default theme.
func (p colorThemePreset) variant(dark bool) (v themeVariant, ok bool) {
	if p.ID == "" {
		return themeVariant{}, false
	}
	if dark {
		return p.dark, true
	}
	return p.light, true
}

// tintedNeutrals holds the 10-step neutral scale plus secondary/tertiary
// texts and ink interaction shades for one appearance.
type tintedNeutrals struct {
	G                    greys
	Text2, Text3         s.Color
	InkHover, InkPressed s.Color
}

// surfaceChroma scales a variant's surface chroma per neutral stop 0–6:
// light page (0) takes a gentler tint near white.
var surfaceChroma = [2][7]float64{
	{0.6, 1, 1, 1, 1, 0.8, 0.6}, // light
	{1, 1, 1, 1, 1, 0.8, 0.6},   // dark
}

// lightPage is the OKLab lightness of a tinted light theme's page:
// a hair below pure white so cool/warm light themes read distinctly.
const lightPage = 0.988

// themeNeutrals returns the neutral colours of theme id in light or dark
// appearance. For id == "" it returns AudioSmith's exact default neutrals.
func themeNeutrals(id string, dark bool) tintedNeutrals {
	var n tintedNeutrals
	if dark {
		n = tintedNeutrals{
			G:          darkGreys,
			Text2:      darkGreys[7],
			Text3:      darkGreys[6],
			InkHover:   s.Hex("#dcdcdc"),
			InkPressed: s.Hex("#c4c4c4"),
		}
	} else {
		n = tintedNeutrals{
			G:          lightGreys,
			Text2:      lightGreys[7],
			Text3:      lightGreys[6],
			InkHover:   s.Hex("#2e2e2e"),
			InkPressed: s.Hex("#454545"),
		}
	}
	v, ok := colorThemeNamed(id).variant(dark)
	if !ok {
		return n
	}
	// Tinted light themes start Text2/Text3 from #686868 / #8c8c8c so
	// muted labels stay comfortably legible over tinted surfaces.
	if !dark {
		n.Text2 = s.Hex("#686868")
		n.Text3 = s.Hex("#8c8c8c")
	}
	side := 0
	if dark {
		side = 1
	}
	for i := range n.G {
		switch {
		case i == 0 && !dark:
			n.G[0] = tintedAt(lightPage, v.Hue, v.Surface*surfaceChroma[0][0], n.G[0])
		case i < 7:
			n.G[i] = tinted(n.G[i], v.Hue, v.Surface*surfaceChroma[side][i])
		case i < 9:
			n.G[i] = tinted(n.G[i], v.Hue, v.Text)
		default:
			n.G[i] = tinted(n.G[i], v.Hue, v.Text*0.6)
		}
	}
	n.Text2 = tinted(n.Text2, v.Hue, v.Text)
	n.Text3 = tinted(n.Text3, v.Hue, v.Text*0.9)
	n.InkHover = tinted(n.InkHover, v.Hue, v.Text)
	n.InkPressed = tinted(n.InkPressed, v.Hue, v.Text)

	// Self-correct Text3 and Text2 toward primary text until WCAG targets hold.
	to := n.G[9]
	for i := 1; i <= 25 && (wcagContrast(n.Text3, n.G[0]) < 3.3 || wcagContrast(n.Text3, n.G[1]) < 3.1); i++ {
		n.Text3 = n.Text3.Mix(to, 0.02)
	}
	for i := 1; i <= 25 && (wcagContrast(n.Text2, n.G[3]) < 4.6 || wcagContrast(n.Text2, n.G[0]) < 4.6); i++ {
		n.Text2 = n.Text2.Mix(to, 0.02)
	}
	return n
}

// themeSwatch holds the preview colours rendered inside a Settings theme card.
type themeSwatch struct {
	Bg, Sidebar, Card, Thumb, Line, Muted, Text, Accent s.Color
}

// Swatch returns p's preview colours for dark or light appearance.
func (p colorThemePreset) Swatch(dark bool) themeSwatch {
	n := themeNeutrals(p.ID, dark)
	var acc s.Color
	if v, ok := p.variant(dark); ok {
		acc = s.Hex(v.Accent)
	} else {
		ac := accents["teal"]
		if dark {
			acc = s.Hex(ac.dark)
		} else {
			acc = s.Hex(ac.light)
		}
	}
	return themeSwatch{
		Bg:      n.G[0],
		Sidebar: n.G[1],
		Card:    n.G[2],
		Thumb:   n.G[3],
		Line:    n.G[3],
		Muted:   n.G[4],
		Text:    n.G[9],
		Accent:  acc,
	}
}

// --- OKLab / OKLCH colour conversion ---

// toLinear converts an 8-bit sRGB channel (0..255) into linear light (0..1).
func toLinear(v uint8) float64 {
	x := float64(v) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

// fromLinear converts linear light (0..1) into an 8-bit sRGB channel (0..255).
func fromLinear(x float64) uint8 {
	x = max(0, min(x, 1))
	if x <= 0.0031308 {
		x *= 12.92
	} else {
		x = 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	return uint8(math.Round(max(0, min(x, 1)) * 255))
}

// oklabL computes c's OKLab perceptual lightness in [0, 1].
func oklabL(c s.Color) float64 {
	r, g, b := toLinear(c.R), toLinear(c.G), toLinear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	sh := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*sh
}

// oklchLinear converts OKLCH (l, c, h degrees) to linear sRGB (which may fall
// outside [0, 1] when out of sRGB gamut).
func oklchLinear(l, c, h float64) (r, g, b float64) {
	a, bb := c*math.Cos(h*math.Pi/180), c*math.Sin(h*math.Pi/180)
	l1 := l + 0.3963377774*a + 0.2158037573*bb
	m1 := l - 0.1055613458*a - 0.0638541728*bb
	s1 := l - 0.0894841775*a - 1.2914855480*bb
	l3, m3, s3 := l1*l1*l1, m1*m1*m1, s1*s1*s1
	return 4.0767416621*l3 - 3.3077115913*m3 + 0.2309699292*s3,
		-1.2684380046*l3 + 2.6097574011*m3 - 0.3413193965*s3,
		-0.0041960863*l3 - 0.7034186147*m3 + 1.7076147010*s3
}

// tinted preserves c's OKLab lightness while applying chroma ch at hue degrees.
func tinted(c s.Color, hue, ch float64) s.Color { return tintedAt(oklabL(c), hue, ch, c) }

// tintedAt converts OKLCH (l, ch, hue) to sRGB, backing off chroma until it
// fits inside the sRGB gamut.
func tintedAt(l, hue, ch float64, orElse s.Color) s.Color {
	const eps = 1e-4
	for k := 0; k <= 100; k++ {
		r, g, b := oklchLinear(l, ch*float64(100-k)/100, hue)
		if r >= -eps && r <= 1+eps && g >= -eps && g <= 1+eps && b >= -eps && b <= 1+eps {
			return s.RGB(fromLinear(r), fromLinear(g), fromLinear(b))
		}
	}
	return orElse
}

// --- WCAG 2.1 relative-luminance contrast helpers ---

// wcagAA is the minimum WCAG 2.1 AA contrast ratio for normal text.
const wcagAA = 4.5

var onAccentDark = s.Hex("#101010")

// relLuminance returns the WCAG 2.1 relative luminance of an opaque sRGB colour.
func relLuminance(c s.Color) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

// wcagContrast returns the WCAG contrast ratio of fg over bg (compositing
// fg's alpha over bg first).
func wcagContrast(fg, bg s.Color) float64 {
	if fg.A < 255 {
		fg = bg.Mix(s.Color{R: fg.R, G: fg.G, B: fg.B, A: 255}, float32(fg.A)/255)
	}
	a, b := relLuminance(fg), relLuminance(bg)
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

// onAccentColor returns crisp white or near-black text for bg, choosing white
// whenever it reaches WCAG AA (4.5:1) or beats near-black.
func onAccentColor(bg s.Color) s.Color {
	white := s.Hex("#ffffff")
	cw := wcagContrast(white, bg)
	cd := wcagContrast(onAccentDark, bg)
	if cw >= wcagAA || cw >= cd {
		return white
	}
	return onAccentDark
}

// fillForOnAccent returns bg when fg already reaches WCAG AA (4.5:1) over it,
// or nudges bg as little darker/lighter as needed for filled controls carrying
// fg (matching Act's AccentFill, e.g. Soft Ivory light #b85d3b at 4.4997:1).
func fillForOnAccent(bg, fg s.Color) s.Color {
	if wcagContrast(fg, bg) >= wcagAA {
		return bg
	}
	target := s.Hex("#000000")
	if relLuminance(fg) < 0.5 {
		target = s.Hex("#ffffff")
	}
	for i := 1; i <= 100; i++ {
		cand := bg.Mix(target, float32(i)/100)
		if wcagContrast(fg, cand) >= wcagAA {
			return cand
		}
	}
	return target
}

// ensureReadableAccentInk nudges fg darker (light mode) or lighter (dark mode)
// as little as needed until its contrast over bg reaches WCAG AA (4.5:1).
func ensureReadableAccentInk(fg, bg s.Color, dark bool) s.Color {
	if wcagContrast(fg, bg) >= wcagAA {
		return fg
	}
	target := s.Hex("#000000")
	if dark {
		target = s.Hex("#ffffff")
	}
	for i := 1; i <= 100; i++ {
		cand := fg.Mix(target, float32(i)/100)
		if wcagContrast(cand, bg) >= wcagAA {
			return cand
		}
	}
	return target
}
