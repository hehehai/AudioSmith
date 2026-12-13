package main

// The pieces of a tool page (0.5 F2: Dub, Speech to text, Voice
// isolator): the page's column, the composer card on top and a file chip.

import (
	"path/filepath"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

func (a *app) toolPage(key string, body func()) {
	c := ui.Current()
	t := curTheme(c)
	scrollView(headerNav.app, key).Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.ClipX)).Children(func() {
		ui.Column().Style(style.Padding(bodyTop(t), gutterR(t), px(t, sp8), gutterL(t)), style.Gap(px(t, sp4))).Children(body)
	})
}

// toolList is a tool page whose list may be long: one ui.List whose first
// item is the header (head + lead), followed by the n rows.
type toolList struct {
	key   string
	head  func()
	lead  func() // optional
	n     int
	keyOf func(i int) any
	row   func(i int)
}

type toolListHead struct{}

// pageLists is retained for compatibility with existing fields; 1.0 lists
// no longer require a ListState struct.
type pageLists struct{}

func textHead(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func (a *app) toolListPage(p toolList) {
	c := ui.Current()
	t := c.Theme()
	items := make([]int, p.n+1)
	for i := range items {
		items[i] = i
	}
	ui.List(items, func(idx int) any {
		if idx == 0 {
			return toolListHead{}
		}
		return p.keyOf(idx - 1)
	}, func(idx int, _ ui.ListRow) {
		if idx > 0 {
			p.row(idx - 1)
			return
		}
		ui.Column().Key("head").Children(func() {
			ui.Column().Style(style.Gap(px(t, sp4))).Children(p.head)
			ui.Box().Style(style.Height(px(t, sp4)))
			if p.lead != nil {
				p.lead()
			}
		})
	}).Style(style.Grow(1), style.MinHeight(0), style.Padding(bodyTop(t), gutterR(t), px(t, sp8), gutterL(t))).Key(p.key)
}

func (a *app) toolNarrow() bool {
	c := ui.Current()
	return a.pageWidth() < px(c.Theme(), 700)
}

func toolComposer(key string, drop func([]string), zone, foot func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	over := ui.NewSignal(false)
	box := ui.Column().Key(key).Style(
		style.Gap(px(t, sp2)),
		style.Radius(px(t, radiusCard)),
		style.BorderWidth(1),
		style.BorderColor(func() style.Color {
			if over.Get() {
				return k.Accent
			}
			return k.Line
		}),
		style.Background(k.Bg),
		style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 10, Spread: 0, Color: style.RGBA(0, 0, 0, 0.05)}),
		style.NoShrink(true),
		style.Padding(px(t, sp2), px(t, sp2), px(t, sp2)),
	)
	probeBox("card", box)
	box.OnFileDragOver(func(in bool) {
		over.Set(in)
	}).OnFileDrop(func(files []string) {
		over.Set(false)
		if len(files) > 0 && drop != nil {
			drop(files)
		}
	})
	box.Children(func() {
		ui.Column().Key("zone").Style(
			style.Gap(px(t, sp2)),
			style.Padding(px(t, sp3), px(t, sp4)),
			style.Radius(px(t, radiusControl)),
			style.Background(func() style.Color {
				if over.Get() {
					return k.AccentSoft
				}
				return k.Subtle
			}),
			style.Align(style.Center),
			style.MinHeight(px(t, 88)),
			style.Justify(style.Center),
		).Children(zone)
		ui.Row().Key("foot").Style(style.Gap(px(t, sp1)), style.Align(style.Center), style.Padding(0, px(t, 2), 0, px(t, 4))).Children(foot)
	})
	return box
}

func (a *app) toolCompact() bool {
	c := ui.Current()
	h := c.Size().Peek().Height
	return a.toolNarrow() || h < px(c.Theme(), 640)
}

func composerPrompt(ic icons.Icon, title, sub string, compact bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	if compact {
		ui.Text(title).Style(style.FontWeight(600), style.TextAlign(style.Center))
		return
	}
	ui.Icon(ic.Linear).Style(style.Width(px(t, 24)), style.Height(px(t, 24)), style.TextColor(k.Text3))
	ui.Text(title).Style(style.FontWeight(600), style.TextAlign(style.Center))
	if sub != "" {
		ui.Text(sub).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.TextAlign(style.Center))
	}
}

func fileChip(key string, ic icons.Icon, path string, remove func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key(key).Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Padding(px(t, 4), px(t, 4), px(t, 4), px(t, sp2)), style.Radius(px(t, radiusControl)), style.Background(k.Bg), style.BorderWidth(1), style.BorderColor(k.Line), style.MaxWidth(px(t, 520))).Children(func() {
		ui.Icon(ic.Linear).Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.TextColor(k.Text2), style.NoShrink(true))
		ui.Text(filepath.Base(path)).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1)).Tooltip(path)
		iconButton(icons.Close, i18n.T("Remove")).Key("rm").OnClick(remove)
	})
}
