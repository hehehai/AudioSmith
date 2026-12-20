package main

// Design tokens (0.3 redesign, research/ui-design-spec.md): a neutral grey
// scale, near-black ink for the one primary action of a view, one accent
// for state (selection, progress, focus, links, what plays), and a
// red-orange for recording and destructive actions. applyTheme puts them
// into MyGo's Theme, so that MyGo's widgets follow them; views read the
// rest with tok(t).

import (
	"sync"
	"sync/atomic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Unified corner radius scale, DIPs at 100 % (scale them with px).
const (
	radiusTag     = 8  // small tags, badges, chips, compact icon buttons
	radiusControl = 10 // buttons, inputs, textareas, selects, segmented controls, list rows
	radiusMenu    = 12 // menus, popovers, toasts
	radiusCard    = 14 // standard and panel cards
)

// Type scale, DIPs at 100 % (px(t, fsBody)).
const (
	fsTitle   = 20 // page titles
	fsSection = 15 // section headings, dialog titles
	fsBody    = 13 // text
	fsCaption = 12 // secondary lines, captions
	fsMicro   = 11 // badges, keyboard hints
)

// Spacing steps, DIPs at 100 %: 4, 8, 12, 16, 20, 24, 32.
const (
	sp1 = 4
	sp2 = 8
	sp3 = 12
	sp4 = 16
	sp5 = 20
	sp6 = 24
	sp8 = 32
)

// greys are the neutral scale, from the background (0) to the text (9).
type greys [10]s.Color

var (
	lightGreys = greys{
		s.Hex("#ffffff"), s.Hex("#f7f7f7"), s.Hex("#f2f2f2"), s.Hex("#ebebeb"), s.Hex("#e0e0e0"),
		s.Hex("#c7c7c7"), s.Hex("#a3a3a3"), s.Hex("#6e6e6e"), s.Hex("#454545"), s.Hex("#111111"),
	}
	darkGreys = greys{
		s.Hex("#151515"), s.Hex("#1c1c1c"), s.Hex("#232323"), s.Hex("#2b2b2b"), s.Hex("#353535"),
		s.Hex("#4a4a4a"), s.Hex("#6b6b6b"), s.Hex("#a3a3a3"), s.Hex("#d0d0d0"), s.Hex("#f2f2f2"),
	}
)

// accentSet is an accent in the light and the dark theme.
type accentSet struct{ light, dark string }

// accents are the brand accent candidates; the design review (2026-10-14)
// chose teal. accentName is the one in use.
var accents = map[string]accentSet{
	"blue":   {"#2f6bf0", "#4f86f7"},
	"indigo": {"#5752e0", "#7d79f2"},
	"teal":   {"#0d9384", "#2bb3a3"},
}

// accentName is the brand accent (a key of accents); setAccent changes
// it.
var accentName = "teal"

// tokens are the colours of one appearance.
type tokens struct {
	G greys
	// Surfaces.
	Bg      s.Color // pages, dialogs
	Sidebar s.Color // the sidebar, the status bar
	Subtle  s.Color // a card's fill (cards have a fill or a hairline, not both)
	Hover   s.Color // ghost buttons and rows under the pointer
	Pressed s.Color // … pressed; the chosen row
	Line    s.Color // hairlines: dividers, card borders
	// The faces of what sits in a row or a card that has its own tint
	// (thread #129): a button's under the pointer (ActHover) and pressed
	// (ActPressed), a badge's at rest (BadgeFill). Translucent ink, so
	// that they show darker (lighter in the dark) than whatever tint is
	// under them: a row's Hover, Selected or AccentSoft.
	ActHover, ActPressed, BadgeFill s.Color
	// Selected: rows selected among many (the logs' lines), the accent's
	// tint, stronger than Hover; SelectedHover one under the pointer.
	Selected, SelectedHover s.Color
	// Text.
	Text, Text2, Text3 s.Color // primary, secondary, tertiary
	// Ink: the primary button (near-black, near-white in the dark).
	Ink, InkHover, InkPressed, OnInk s.Color
	// Accent: state only (selection, progress, focus, links, playing);
	// AccentFill is the fill for controls carrying OnAccent text when Accent
	// itself falls slightly below 4.5:1; AccentInk is the accent as text on
	// the background (markup, counts), darker in the light theme for contrast.
	Accent, AccentFill, AccentSoft, AccentInk, OnAccent s.Color
	// Record: recording and destructive actions (red-orange).
	Record, RecordSoft s.Color
	// Semantic colours, for small dots and text only.
	Success, Warning, Danger s.Color
}

func makeTokens(dark bool) *tokens {
	p := currentTokenPair()
	return makeTokensFor(p.colorTheme, p.accent, dark)
}

func makeTokensFor(colorTheme, accentChoice string, dark bool) *tokens {
	preset := colorThemeNamed(colorTheme)
	n := themeNeutrals(preset.ID, dark)
	g := n.G
	var accent s.Color
	if v, ok := preset.variant(dark); ok {
		accent = s.Hex(v.Accent)
	} else {
		ac, ok := accents[accentChoice]
		if !ok {
			ac = accents["teal"]
		}
		if dark {
			accent = s.Hex(ac.dark)
		} else {
			accent = s.Hex(ac.light)
		}
	}
	k := &tokens{
		G:          g,
		InkHover:   n.InkHover,
		InkPressed: n.InkPressed,
	}
	if dark {
		k.Record, k.Success, k.Warning = s.Hex("#ff6b47"), s.Hex("#3ccb7f"), s.Hex("#f2a53a")
	} else {
		k.Record, k.Success, k.Warning = s.Hex("#eb5230"), s.Hex("#1f9d55"), s.Hex("#c27803")
	}
	k.Bg, k.Sidebar, k.Subtle = g[0], g[1], g[1]
	k.Hover, k.Pressed, k.Line = g[2], g[3], g[3]
	ink := s.Hex("#000000")
	k.ActHover, k.ActPressed, k.BadgeFill = ink.Alpha(0.075), ink.Alpha(0.13), ink.Alpha(0.045)
	if dark {
		ink = s.Hex("#ffffff")
		k.ActHover, k.ActPressed, k.BadgeFill = ink.Alpha(0.1), ink.Alpha(0.16), ink.Alpha(0.06)
	}
	k.Text, k.Text2, k.Text3 = g[9], n.Text2, n.Text3
	k.Ink, k.OnInk = g[9], g[0]
	k.Accent = accent
	k.AccentSoft = accent.Alpha(0.12)
	k.Selected, k.SelectedHover = accent.Alpha(0.2), accent.Alpha(0.28)
	k.AccentInk = accent
	if !dark {
		k.AccentInk = accent.Mix(s.Hex("#000000"), 0.18)
	}
	if preset.ID != "" {
		k.AccentInk = ensureReadableAccentInk(k.AccentInk, k.Bg, dark)
		k.OnAccent = onAccentColor(accent)
		k.AccentFill = fillForOnAccent(accent, k.OnAccent)
	} else {
		k.AccentFill = accent
		k.OnAccent = s.Hex("#ffffff")
		if dark && accentChoice == "teal" {
			k.OnAccent = s.Hex("#06201c") // dark text on the light teal
		}
	}
	k.RecordSoft = k.Record.Alpha(0.12)
	k.Danger = k.Record
	return k
}

// tokenPair bundles the active colour theme, brand accent and computed
// light/dark tokens so tok and styleTheme read consistent state without races.
type tokenPair struct {
	colorTheme string
	accent     string
	light      *tokens
	dark       *tokens
}

var (
	themeMu   sync.Mutex
	themeLook atomic.Pointer[tokenPair]
)

// The tokens of each appearance, kept in sync for single-threaded tests
// that inspect them directly; UI code reads them via tok(t).
var lightTokens, darkTokens *tokens

func init() {
	pair := buildTokenPair("", accentName)
	themeLook.Store(pair)
	lightTokens, darkTokens = pair.light, pair.dark
}

func buildTokenPair(colorTheme, accent string) *tokenPair {
	id := colorThemeNamed(colorTheme).ID
	if _, ok := accents[accent]; !ok {
		accent = "teal"
	}
	return &tokenPair{
		colorTheme: id,
		accent:     accent,
		light:      makeTokensFor(id, accent, false),
		dark:       makeTokensFor(id, accent, true),
	}
}

func currentTokenPair() *tokenPair {
	if p := themeLook.Load(); p != nil {
		return p
	}
	return buildTokenPair("", accentName)
}

// colorThemeID returns the active colour theme id ("" for AudioSmith default).
func colorThemeID() string { return currentTokenPair().colorTheme }

// setColorTheme activates colour theme id (unknown ids fall back to "")
// and atomically swaps light/dark tokens.
func setColorTheme(id string) {
	id = colorThemeNamed(id).ID
	if p := themeLook.Load(); p != nil && p.colorTheme == id {
		return
	}
	themeMu.Lock()
	defer themeMu.Unlock()
	cur := currentTokenPair()
	if cur.colorTheme == id {
		return
	}
	pair := buildTokenPair(id, cur.accent)
	themeLook.Store(pair)
	lightTokens, darkTokens = pair.light, pair.dark
}

// setAccent makes name (a key of accents) the brand accent: the design
// review's comparison shots use it (effective when colorTheme is "").
func setAccent(name string) {
	themeMu.Lock()
	defer themeMu.Unlock()
	if _, ok := accents[name]; !ok {
		name = "teal"
	}
	accentName = name
	pair := buildTokenPair(currentTokenPair().colorTheme, name)
	themeLook.Store(pair)
	lightTokens, darkTokens = pair.light, pair.dark
}

// tok returns the tokens of t's appearance.
func tok(t *ui.Theme) *tokens {
	p := currentTokenPair()
	if t.Dark {
		return p.dark
	}
	return p.light
}

// styleTheme puts the tokens into th, MyGo's theme.
func styleTheme(th *ui.Theme) {
	p := currentTokenPair()
	k := p.light
	if th.Dark {
		k = p.dark
	}
	th.Background = k.Bg
	th.Surface = k.G[2]
	th.SurfaceHover = k.G[3]
	th.SurfacePressed = k.G[4]
	th.Border = k.G[3]
	if th.Dark {
		th.Border = k.G[4]
	}
	th.Text, th.TextMuted = k.Text, k.Text2
	th.Accent = k.Accent
	if k.AccentFill.IsSet() && k.AccentFill != k.Accent {
		th.SetAccentFill(k.AccentFill)
	}
	th.AccentHover = k.Accent.Mix(s.Hex("#000000"), 0.12)
	th.AccentPressed = k.Accent.Mix(s.Hex("#000000"), 0.24)
	if th.Dark {
		th.AccentHover = k.Accent.Mix(s.Hex("#ffffff"), 0.15)
		th.AccentPressed = k.Accent.Mix(s.Hex("#000000"), 0.15)
	}
	th.AccentText = k.OnAccent
	th.Danger, th.Warning, th.Success = k.Danger, k.Warning, k.Success
	th.Selection = k.Accent.Alpha(0.22)
	th.Focus = k.Accent.Alpha(0.5)
	th.Inverse, th.InverseText = k.G[9], k.G[0]
	if th.Dark {
		th.Inverse, th.InverseText = k.G[4], k.G[9]
	}
	th.Scrollbar = k.Text.Alpha(0.22)
	th.Radius = radiusControl
	th.DialogRadius = radiusDialog
	th.PopupRadius = radiusMenu
	th.ToastRadius = radiusMenu
	th.TooltipRadius = radiusTag
	th.TooltipDelay = tooltipDelay
	th.TooltipRest = true
	th.TooltipFadeIn = tooltipFadeIn
	th.TooltipFadeOut = tooltipFadeOut
}

// tooltipBorder is a subtle luminous hairline rim on dark tooltips so they
// stand apart cleanly from dark sidebars, hovered cards and selected rows,
// staying unobtrusive on light themes' dark-ink tooltips.
var tooltipBorder = s.LightDark(s.RGBA(0, 0, 0, 0.08), s.RGBA(255, 255, 255, 0.16))

// tooltipShadow is the drop shadow shared by tooltips across light and dark.
var tooltipShadow = s.BoxShadow{Y: 3, Blur: 10, Color: s.RGBA(0, 0, 0, 0.26)}

// tooltipStyle returns the window-level style override for MyGo's
// Element.Tooltip (Context.SetTooltipStyle): crisp hairline border and shadow
// so tooltips stay high-contrast across all 8 light and dark themes.
func tooltipStyle() s.Attr {
	return s.Of(
		s.BorderWidth(1),
		s.BorderColor(tooltipBorder),
		s.Shadow(tooltipShadow),
	)
}
