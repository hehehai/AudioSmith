package main

// The page header (0.5 H): each page's top is a row of its own, which
// drags the window.

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

type pageHead struct {
	title   string
	parent  string
	up      string
	upFn    func()
	count   string
	sub     string
	bare    bool
	inline  func()
	center  func()
	search  *headSearch
	tools   func(narrow bool)
	more    func(m *ui.Menu)
	primary func(narrow bool)
}

type headSearch struct {
	key, placeholder string
	label            string
	width            float32
	value            *string
	changed          func()
	focus            *bool
}

var headerNav struct {
	canBack, canForward bool
	back, forward       func()
	open                func(path string)
	pageW               func() float32
	app                 *app
}

// controlH is the unified height of single-line interactive controls
// (buttons, selects, toggles, inline voice pickers, segmented controls,
// icon buttons, submit buttons) across every script and locale.
func controlH(t *ui.Theme) float32 { return px(t, 31) }

func headerControlH(t *ui.Theme) float32 { return controlH(t) }

var inHeader bool

func headerFit(e ui.Element) ui.Element {
	c := ui.Current()
	if inHeader {
		e.Style(style.Height(headerControlH(c.Theme())))
		if fn := headerProbe; fn != nil {
			fn(e)
		}
	}
	return e
}

var headerProbe func(e ui.Element)

func iconSide(t *ui.Theme) float32 { return headerControlH(t) }

func bodyTop(t *ui.Theme) float32 { return px(t, sp2) }

func laneGap(t *ui.Theme) float32 { return px(t, sp4) }

func gutterRBeside(t *ui.Theme, w float32, inLane bool) float32 {
	if !inLane {
		return gutterR(t)
	}
	return max(0, laneGap(t)-(laneWidth(t, w)-w))
}

func gutterL(t *ui.Theme) float32 { return px(t, sp4) + headerInset }

func gutterR(t *ui.Theme) float32 { return px(t, sp4) }

var headerInset float32

var headSearchOpen, headSearchFocus = map[string]bool{}, map[string]bool{}

const headerNarrowW = 640

func pageNarrow() bool {
	c := ui.Current()
	t := c.Theme()
	w := c.Size().Peek().Width
	if headerNav.pageW != nil {
		w = headerNav.pageW()
	}
	return w < px(t, headerNarrowW)
}

func pageHeader(title string, trailing func()) {
	h := pageHead{title: title}
	if trailing != nil {
		h.tools = func(bool) { trailing() }
	}
	pageHeaderBar(h)
}

func pageHeaderBar(h pageHead) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	var below, inline func()
	h.title, below, inline = hostedHeader(h.title)
	hosted := inline != nil
	if !hosted {
		inline = h.inline
	}
	defer func() {
		if below != nil {
			below()
		}
	}()
	narrow := pageNarrow()
	hasCenter := h.center != nil && !narrow
	head := ui.Row().Key("page-header").Style(
		style.Height(titleBarHeight),
		style.Shrink(0),
		style.Align(style.Center),
		style.Padding(0, gutterR(t), 0, gutterL(t)),
		style.Gap(px(t, sp2)),
	).DragWindow().Role(ui.RoleGroup).Label(i18n.T("Page header"))
	head.Children(func() {
		left := ui.Row().Key("head-left").Style(style.Gap(px(t, sp2)), style.Align(style.Center))
		if hosted {
			left.Style(style.Shrink(0))
		} else {
			left.Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
		}
		left.Children(func() {
			if h.parent != "" && h.up == "" {
				ui.Text(h.parent+" /").Key("head-parent").Style(style.FontSize(px(t, fsPageTitle)), style.TextColor(k.Text3), style.SingleLine(true), style.NoShrink(true))
			} else if h.parent != "" {
				b := ghostBase().Key("head-parent").Style(
					style.Padding(px(t, 2), px(t, 4)),
					style.Margin(0, -px(t, 4)),
					style.NoShrink(true),
					style.TextColor(k.Text3),
					style.Hover(style.TextColor(k.Text2)),
				).Label(i18n.T("Back to %s", h.parent)).OnClick(func() {
					switch {
					case h.upFn != nil:
						h.upFn()
					case headerNav.open != nil:
						headerNav.open(h.up)
					}
				})
				b.Children(func() {
					ui.Text(h.parent+" /").Style(style.FontSize(px(t, fsPageTitle)), style.SingleLine(true))
				})
			}
			if !h.bare {
				tx := ui.Text(h.title).Key("head-title").Style(style.FontSize(px(t, fsPageTitle)), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…")).Role(ui.RoleHeading)
				if h.parent != "" {
					tx.Style(style.Shrink(1), style.MinWidth(px(t, 64)))
				} else {
					tx.Style(style.Shrink(0))
				}
				probeBox("head-t", tx)
			}
			if h.count != "" {
				ui.Text(h.count).Key("head-count").Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text3), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1)).Tooltip(h.count)
			}
			if h.sub != "" {
				ui.Text(h.sub).Key("head-sub").Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			}
			if inline != nil {
				probeBox("head-in", ui.Row().Key("head-inline")).Style(style.NoShrink(true), style.Margin(0, 0, 0, px(t, sp3)), style.Align(style.Center)).Children(func() {
					inHeader = true
					defer func() { inHeader = false }()
					inline()
				})
			}
		})
		if hasCenter {
			ui.Row().Key("head-center").Style(style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(h.center)
		}
		if hosted {
			ui.Box().Key("head-gap").Style(style.Grow(1), style.MinWidth(0))
		}
		tools := ui.Row().Key("head-tools").Style(style.Shrink(1), style.MinWidth(0), style.Gap(px(t, sp1)), style.Align(style.Center))
		if hasCenter {
			tools.Style(style.Grow(1), style.Justify(style.End))
		}
		tools.Children(func() {
			inHeader = true
			defer func() { inHeader = false }()
			if h.search != nil {
				headerSearch(h.search, narrow)
			}
			if h.tools != nil {
				h.tools(narrow)
			}
			if narrow && h.more != nil {
				moreMenu(i18n.T("More tools"), h.more).Key("head-more")
			}
			if h.primary != nil {
				h.primary(narrow)
			}
		})
		probeBox("head", head)
		probeBox("head-l", left)
		probeBox("head-r", tools)
	})
	if narrow && h.center != nil {
		ui.Row().Key("head-center-below").Style(
			style.Shrink(0),
			style.Align(style.Center),
			style.Padding(bodyTop(t), gutterR(t), px(t, sp1), gutterL(t)),
		).Children(h.center)
	}
}

var gutterProbe func(kind string, e ui.Element)

func probeBox(kind string, e ui.Element) ui.Element {
	if fn := gutterProbe; fn != nil {
		fn(kind, e)
	}
	return e
}

func headerSearch(s *headSearch, narrow bool) {
	c := ui.Current()
	t := curTheme(c)
	label := s.label
	if label == "" {
		label = s.placeholder
	}
	valSig := usePtr(headerNav.app, s.value)
	open := headSearchOpen[s.key]
	wantFocus := headSearchFocus[s.key]
	if s.focus != nil && *s.focus {
		*s.focus = false
		open, wantFocus = true, true
		headSearchOpen[s.key], headSearchFocus[s.key] = true, true
	}
	if narrow && valSig.Peek() == "" && !open {
		iconButton(icons.Magnifer, label).Key(s.key + "-open").OnClick(func() {
			headSearchOpen[s.key], headSearchFocus[s.key] = true, true
			if headerNav.app != nil {
				headerNav.app.bump()
			}
		})
		return
	}
	w := px(t, 240)
	if s.width > 0 {
		w = px(t, s.width)
	}
	if narrow {
		w = min(w, px(t, 170))
	}
	ui.Row().Key(s.key+"-wrap").Style(style.Width(w), style.Shrink(1), style.MinWidth(px(t, 120))).Children(func() {
		in := keepTextInputCaret(headerNav.app, s.value, searchField(s.key, valSig, s.placeholder, 0))
		el := headerFit(in.Label(label))
		if wantFocus {
			el.AutoFocus()
			delete(headSearchFocus, s.key)
		}
		el.OnShortcut(0, ui.KeyEscape, func() {
			*s.value = ""
			valSig.Set("")
			delete(headSearchOpen, s.key)
			if s.changed != nil {
				s.changed()
			}
			if headerNav.app != nil {
				headerNav.app.bump()
			}
		})
		el.OnChange(func() {
			*s.value = valSig.Peek()
			if s.changed != nil {
				s.changed()
			}
			if headerNav.app != nil {
				headerNav.app.bumpLater()
			}
		})
		el.OnFocus(func(focused bool) {
			if focused {
				headSearchOpen[s.key] = true
			} else if valSig.Peek() == "" && !headSearchFocus[s.key] {
				delete(headSearchOpen, s.key)
				if headerNav.app != nil {
					headerNav.app.bumpLater()
				}
			}
		})
	})
}

func listCount(n int, loaded bool) string {
	if !loaded {
		return ""
	}
	return i18n.N(n, "%d item", "%d items", n)
}
