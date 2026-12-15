package main

// The kit's layout (ui_kit.go): a hosted page's header (the header itself
// is ui_page_header.go), cards, collapsible sections, form rows, search
// and filter bars, empty states.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// headerHost lets a page that shows another page's view inside it name the
// header that view builds and add a row under it or inline in the header.
var headerHost struct {
	title  string
	below  func()
	inline func()
}

// hostedHeader is the header's title, and what goes under it, taken from
// headerHost once.
func hostedHeader(title string) (string, func(), func()) {
	h := headerHost
	headerHost.title, headerHost.below, headerHost.inline = "", nil, nil
	if h.title != "" {
		title = h.title
	}
	return title, h.below, h.inline
}

// card is a flat card: the page's background inside a hairline border,
// radius 12. Give it children.
func card() ui.Element {
	c := ui.Current()
	t := c.Theme()
	return probeBox("card", ui.Column().Style(s.Padding(px(t, sp4)), s.Gap(px(t, sp3)), s.Radius(px(t, radiusCard)), s.BorderWidth(1), s.BorderColor(tok(t).Line)))
}

// fillCard is a flat card on the subtle grey fill, without a border.
func fillCard() ui.Element {
	c := ui.Current()
	t := c.Theme()
	return probeBox("card", ui.Column().Style(s.Padding(px(t, sp4)), s.Gap(px(t, sp3)), s.Radius(px(t, radiusCard)), s.Background(tok(t).Subtle)))
}

// collapsible is a section that folds: a header row (chevron, title, and
// what trailing adds on the right, as a summary) that opens and closes
// it, and fn below it while open.
func collapsible(title string, open *ui.Signal[bool], trailing, fn func()) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	root := ui.Column().Style(s.NoShrink(true))
	root.Children(func() {
		initCollapseState(open)
		parts := ui.CollapsibleBase(open)
		tr := parts.Trigger.Style(
			s.Gap(px(t, sp2)),
			s.Align(s.Center),
			s.Padding(px(t, 6), px(t, 4)),
			s.Radius(px(t, radiusControl)),
			s.Hover(s.Background(k.Hover)),
		).Label(title)
		tr.Children(func() {
			ui.Icon(icons.AltArrowRight.Linear).Style(
				s.Width(px(t, 14)),
				s.Height(px(t, 14)),
				s.TextColor(k.Text2),
				s.Rotate(func() float32 {
					if open.Get() {
						return 90
					}
					return 0
				}),
				chevronMotion(),
			)
			ui.Text(title).Style(s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Grow(1))
			if trailing != nil {
				trailing()
			}
		})
		parts.Panel(func(p ui.Element) {
			p.Style(s.Gap(px(t, sp3)), s.Padding(px(t, sp2), px(t, 4), px(t, 4)), collapseMotion(nil, open))
			fn()
		})
	})
	return root
}

// formRow is a setting: its name, a ⓘ with what it does (info, "" for
// none), and its control on the right.
func formRow(key, title, info string, control func()) {
	c := ui.Current()
	t := c.Theme()
	ui.Row().Key(key).Style(s.Wrap(true), s.GapX(px(t, sp4)), s.GapY(px(t, 6)), s.Align(s.Center), s.MinHeight(px(t, 32))).Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(px(t, 160)), s.MinWidth(px(t, 120)), s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(s.MinWidth(0))
			if info != "" {
				infoTip(info)
			}
		})
		ui.Row().Style(s.Wrap(true), s.Gap(px(t, sp2)), s.Align(s.Center), s.Shrink(1), s.MinWidth(0)).Children(control)
	})
}

// fieldInfo is a labelled control with a ⓘ beside its label.
func fieldInfo(label, info string, control func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.Column().Style(s.Gap(px(t, 6))).Children(func() {
		ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.MinWidth(0))
			if info != "" {
				infoTip(info)
			}
		})
		control()
	})
}

// searchInputRadius returns the unified corner radius for search inputs,
// aligned with radiusControl across light and dark themes.
func searchInputRadius(t *ui.Theme) s.Attr { return s.Radius(px(t, radiusControl)) }

// searchField is a text input with a magnifier before its text. It is
// as wide as its row allows, up to maxW (0: no limit).
func searchField(key string, value *ui.Signal[string], placeholder string, maxW float32) *ui.TextInputElement {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	var in *ui.TextInputElement
	box := ui.Row().Key(key+"-box").Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(px(t, 120)), s.Align(s.Stretch))
	if maxW > 0 {
		box.Style(s.MaxWidth(maxW))
	}
	box.Children(func() {
		in = ui.TextInput(value).Placeholder(placeholder)
		in.Key(key).Label(placeholder).Style(s.Grow(1), s.MinWidth(0), searchInputRadius(t), s.Padding(t.Space(1.5), t.Space(2.5), t.Space(1.5), px(t, 30)))
		ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(px(t, 30)), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true).Children(func() {
			ui.Icon(icons.Magnifer.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text3))
		})
	})
	return in
}

// emptyState is a page's or a list's empty state: a large icon, a title,
// a line of text and actions (one primary at most).
func emptyState(ic icons.Icon, title, body string, actions func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	return ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(px(t, sp2)), s.Padding(px(t, sp6))).Children(func() {
		ui.Icon(ic.Linear).Style(s.Width(px(t, 36)), s.Height(px(t, 36)), s.TextColor(k.Text3))
		ui.Text(title).Style(s.FontSize(px(t, fsSection)), s.FontWeight(600), s.TextAlign(s.Center))
		if body != "" {
			ui.Text(body).Style(s.TextColor(k.Text2), s.TextAlign(s.Center), s.MaxWidth(px(t, 420)))
		}
		if actions != nil {
			ui.Row().Style(s.Gap(px(t, sp2)), s.Wrap(true), s.Justify(s.Center), s.Margin(px(t, sp2), 0, 0)).Children(actions)
		}
	})
}
