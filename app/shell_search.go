package main

// The sidebar's search (0.5 H): a field over Home, 「搜索 ⌘F」 with a ⌘K
// key in it. It searches everything through the command palette
// (shell_commands.go: pages, actions, voices, projects): a click on it or
// on its ⌘K opens the palette, and what is typed in it goes on in the
// palette's field. ⌘F puts the keyboard in it; with the icon rail, a
// magnifier opens the palette, as ⌘F does then.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// sideSearchState is the sidebar search's view state.
type sideSearchState struct {
	sideQuery string // what is typed before the palette takes it
	sideFocus bool   // ⌘F: the field takes the keyboard
	sideKeyed bool   // the field has the keyboard from ⌘F (a click opens the palette)
}

// focusSearch is ⌘F: the keyboard goes to the sidebar's search (with the
// icon rail, which has no field, the palette opens).
func (a *app) focusSearch() {
	a.settingsOpen = false
	if a.railMode() {
		a.openPalette()
		return
	}
	a.sideFocus = true
	a.bump()
}

// openPaletteWith opens the palette with q in its field.
func (a *app) openPaletteWith(q string) {
	a.openPalette()
	a.paletteQuery, a.paletteSel = q, 0
	a.bump()
}

// sideSearch is the field at the top of the full sidebar.
func (a *app) sideSearch() {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	label := i18n.T("Search everything")
	ui.Row().Key("side-search").Style(s.Padding(0, px(t, 10), px(t, sp2)), s.NoShrink(true)).Children(func() {
		box := ui.Row().Key("side-search-box").Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch))
		box.Children(func() {
			qSig := usePtr(a, &a.sideQuery)
			in := keepTextInputCaret(a, &a.sideQuery, uiTextInput(qSig).Placeholder(i18n.T("Search")+"  ⌘F"))
			el := in.Key("side-search-in").Label(label).Style(s.Grow(1), s.MinWidth(0), searchInputRadius(t), s.Padding(t.Space(1.5), px(t, 34), t.Space(1.5), px(t, 28)))
			ui.Effect(func() {
				_ = a.rev.Get()
				if a.sideFocus {
					el.Focus()
					a.sideFocus, a.sideKeyed = false, true
				}
			})
			el.OnFocus(func(focused bool) {
				if !focused && !a.sideFocus {
					a.sideKeyed = false
					a.bumpLater()
				}
			}).OnChange(func() {
				if q := qSig.Peek(); q != "" {
					a.sideQuery, a.sideKeyed = "", false
					qSig.Set("")
					a.openPaletteWith(q)
				}
			}).OnShortcut(0, ui.KeyEscape, func() {
				a.sideQuery, a.sideKeyed = "", false
				qSig.Set("")
				a.bump()
			})
			ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(px(t, 28)), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true).Children(func() {
				ui.Icon(searchIcon.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text3))
			})
			ui.Show(func() bool {
				_ = a.rev.Get()
				return !a.sideKeyed && !a.sideFocus
			}, func() {
				over := ui.ButtonBase().Key("side-search-open").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Right(px(t, 34)), searchInputRadius(t)).Label(label).Tooltip(tip(label, "⌘K"))
				over.OnClick(func() {
					defer a.bump()
					a.openPalette()
				})
			})
			kb := ui.ButtonBase().Key("side-search-k").Style(s.Position(s.Absolute), s.Right(px(t, 4)), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Padding(0, px(t, 2))).
				Label(i18n.T("Command palette")).Tooltip(tip(i18n.T("Command palette"), "⌘K"))
			kb.Children(func() { kbd("⌘K") })
			kb.OnClick(func() {
				defer a.bump()
				a.openPalette()
			})
		})
	})
}

// railSearch is the rail's magnifier: it opens the palette.
func (a *app) railSearch() {
	label := i18n.T("Search everything")
	a.railButtonDyn("rail/search", icons.Magnifer, label, tip(label, "⌘K"),
		func() bool { _ = a.rev.Get(); return a.paletteOpen },
		nil,
		func() {
			a.openPalette()
			a.bump()
		})
}
