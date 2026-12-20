package main

// Design tokens (0.3 redesign, research/ui-design-spec.md): a neutral grey
// scale, near-black ink for the one primary action of a view, one accent
// for state (selection, progress, focus, links, what plays), and a
// red-orange for recording and destructive actions. styleTheme puts them
// into MyGo's Theme, so that MyGo's widgets follow them; views read the
// rest with tok(t).

import (
	"sync"
	"sync/atomic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/actnowkit/theme"
)

// Unified corner radius scale, DIPs at 100 % (scale them with px).
const (
	radiusTag     = theme.RadiusTag     // small tags, badges, chips, compact icon buttons
	radiusControl = theme.RadiusControl // buttons, inputs, textareas, selects, segmented controls, list rows
	radiusMenu    = theme.RadiusMenu    // menus, popovers, toasts
	radiusCard    = theme.RadiusCard    // standard and panel cards
)

// Type scale, DIPs at 100 % (px(t, fsBody)).
const (
	fsTitle   = theme.FsTitle   // page titles
	fsSection = theme.FsSection // section headings, dialog titles
	fsBody    = theme.FsBody    // text
	fsCaption = theme.FsCaption // secondary lines, captions
	fsMicro   = theme.FsMicro   // badges, keyboard hints
)

// Spacing steps, DIPs at 100 %: 4, 8, 12, 16, 20, 24, 32.
const (
	sp1 = theme.Sp1
	sp2 = theme.Sp2
	sp3 = theme.Sp3
	sp4 = theme.Sp4
	sp5 = theme.Sp5
	sp6 = theme.Sp6
	sp8 = theme.Sp8
)

// greys are the neutral scale, from the background (0) to the text (9).
type greys [10]s.Color

func styleColor(c theme.Color) s.Color { return s.RGBA(c.R, c.G, c.B, float32(c.A)/255) }

func styleGreys(colors theme.Greys) (g greys) {
	for i, c := range colors {
		g[i] = styleColor(c)
	}
	return g
}

var (
	lightGreys = styleGreys(theme.LightGreys)
	darkGreys  = styleGreys(theme.DarkGreys)
)

// normalizeBrandAccent keeps the three exact IDs used in AudioSmith's
// design-review snapshots. Accent names never override a tinted theme.
func normalizeBrandAccent(name string) string {
	switch name {
	case "blue", "indigo":
		return name
	default:
		return theme.DefaultAccentID
	}
}

// tokens are the colours of one appearance.
type tokens struct {
	shared theme.Tokens
	G      greys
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
	k := makeThemeTokens(colorTheme, accentChoice, dark)
	return &tokens{
		shared: k,
		G:      styleGreys(k.G),
		Bg:     styleColor(k.Bg), Sidebar: styleColor(k.Sidebar), Subtle: styleColor(k.Subtle),
		Hover: styleColor(k.Hover), Pressed: styleColor(k.Pressed), Line: styleColor(k.Line),
		ActHover: styleColor(k.ActHover), ActPressed: styleColor(k.ActPressed), BadgeFill: styleColor(k.BadgeFill),
		Selected: styleColor(k.Selected), SelectedHover: styleColor(k.SelectedHover),
		Text: styleColor(k.Text), Text2: styleColor(k.Text2), Text3: styleColor(k.Text3),
		Ink: styleColor(k.Ink), InkHover: styleColor(k.InkHover), InkPressed: styleColor(k.InkPressed), OnInk: styleColor(k.OnInk),
		Accent: styleColor(k.Accent), AccentFill: styleColor(k.AccentFill), AccentSoft: styleColor(k.AccentSoft),
		AccentInk: styleColor(k.AccentInk), OnAccent: styleColor(k.OnAccent),
		Record: styleColor(k.Record), RecordSoft: styleColor(k.RecordSoft),
		Success: styleColor(k.Success), Warning: styleColor(k.Warning), Danger: styleColor(k.Danger),
	}
}

// makeThemeTokens preserves AudioSmith's existing roles at the shared-token
// boundary. In particular, the untinted palette predates the family's
// contrast adjustments for light secondary text and accent fills.
func makeThemeTokens(colorTheme, accentChoice string, dark bool) theme.Tokens {
	id := colorThemeNamed(colorTheme).ID
	if id == theme.IDDefault {
		k := theme.TokensForWithOptions(id, normalizeBrandAccent(accentChoice), dark, theme.Options{
			LightText2: theme.LightGreys[7], LightText3: theme.LightGreys[6],
		})
		if accentChoice == "indigo" {
			// The shared indigo preset has different hex values.
			k.Accent = theme.MustHex("#5752e0")
			if dark {
				k.Accent = theme.MustHex("#7d79f2")
			}
			k.AccentSoft = k.Accent.Alpha(0.12)
			k.Selected, k.SelectedHover = k.Accent.Alpha(0.20), k.Accent.Alpha(0.28)
		}
		k.AccentFill, k.AccentInk, k.OnAccent = k.Accent, k.Accent, theme.White
		if !dark {
			k.AccentInk = k.Accent.Mix(theme.Black, 0.18)
		} else if accentChoice == theme.DefaultAccentID {
			k.OnAccent = theme.MustHex("#06201c")
		}
		return k
	}

	k := theme.TokensFor(id, "", dark)
	// AudioSmith chooses the lettering on the unadjusted accent and only
	// then adjusts the fill. The family instead tries a darker fill with
	// white text first, which changes e.g. Snow Blue in dark appearance.
	k.OnAccent = theme.White
	cw := theme.Contrast(theme.White, k.Accent)
	if cw < wcagAA && cw < theme.Contrast(theme.OnAccentDark, k.Accent) {
		k.OnAccent = theme.OnAccentDark
	}
	toward := theme.Black
	if k.OnAccent == theme.OnAccentDark {
		toward = theme.White
	}
	k.AccentFill = theme.ReadableMix(k.Accent, toward, wcagAA, k.OnAccent)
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
	pair := buildTokenPair("", theme.DefaultAccentID)
	themeLook.Store(pair)
	lightTokens, darkTokens = pair.light, pair.dark
}

func buildTokenPair(colorTheme, accent string) *tokenPair {
	id := colorThemeNamed(colorTheme).ID
	accent = normalizeBrandAccent(accent)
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
	return buildTokenPair("", theme.DefaultAccentID)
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

// setAccent makes name the brand accent: the design
// review's comparison shots use it (effective when colorTheme is "").
func setAccent(name string) {
	themeMu.Lock()
	defer themeMu.Unlock()
	name = normalizeBrandAccent(name)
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
