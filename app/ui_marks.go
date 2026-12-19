package main

// The kit's text, marks and chips (ui_kit.go), and notes on the page
// (banner, notice).

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// infoTip is a ⓘ that tells text as a tooltip, in place of a line of
// help under a control. It takes the keyboard focus, so the tip shows
// from the keyboard too.
func infoTip(text string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	b := ui.ButtonBase().Style(
		style.Width(px(t, 18)),
		style.Height(px(t, 18)),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(px(t, 9)),
		style.TextColor(k.Text3),
		style.Hover(style.TextColor(k.Text2)),
	).Label(text).Tooltip(text)
	b.Children(func() {
		ui.Icon(icons.InfoCircle.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)))
	})
	return b
}

// truncText is a line of text that ends in "…" when it does not fit, and
// shows all of itself as a tooltip.
func truncText[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0)).Tooltip(s)
}

// caption is a secondary line (12, the secondary grey).
func caption(s string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	return ui.Text(s).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2))
}

// sectionHeading is a heading inside a page or a dialog (15, semibold).
func sectionHeading(title string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	return ui.Text(title).Style(style.FontSize(px(t, fsSection)), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
}

// tagChip is a small grey label: a kind, a size, a tag.
func tagChip(text string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	return ui.Text(text).Style(
		style.FontSize(px(t, fsMicro)),
		style.TextColor(k.Text2),
		style.SingleLine(true),
		style.Padding(px(t, 1), px(t, 6)),
		style.Radius(px(t, radiusTag)),
		style.Background(k.Hover),
		style.NoShrink(true),
	)
}

// chip is a filter chip: plain text, on the grey fill while on; count
// ("" for none) follows its label in the tertiary grey.
func chip(label, count string, on bool) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	name := label
	if count != "" {
		name += " " + count
	}
	b := ui.ButtonBase().Style(
		style.Height(px(t, 25)),
		style.Padding(0, px(t, 10)),
		style.Radius(px(t, radiusControl)),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Gap(px(t, 6)),
		style.Align(style.Center),
		style.NoShrink(true),
		style.Hover(style.Background(k.Hover)),
		style.Pressed(style.Background(k.Pressed)),
	).Label(name).Checked(on)
	if on {
		b.Style(style.Background(k.Pressed), style.Hover(style.Background(k.Pressed)))
	}
	b.Children(func() {
		col := k.Text2
		fw := style.Weight(400)
		if on {
			col = k.Text
			fw = 600
		}
		ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.FontWeight(fw), style.SingleLine(true))
		if count != "" {
			ui.Text(count).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.SingleLine(true))
		}
	})
	return b
}

// statusDot is a 6 px dot of a state's colour.
func statusDot(col style.Color) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	return ui.Box().Style(style.Width(px(t, 6)), style.Height(px(t, 6)), style.Radius(px(t, 3)), style.Background(col), style.NoShrink(true))
}

// statusMark is a status icon (14) in col, then a short text (12) in col:
// "✓ Verified", "⚠ Not downloaded".
func statusMark(ic icons.Icon, col style.Color, text string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	return ui.Row().Style(style.Gap(px(t, 4)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		ui.Icon(ic.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(col), style.NoShrink(true))
		ui.Text(text).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
	})
}

// iconMark is an icon (14) that says something as its tooltip and label:
// a voice's Locked, a take's cached chunk.
func iconMark(ic icons.Icon, col style.Color, tip string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	b := ui.Box().Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Label(tip).Tooltip(tip)
	b.Children(func() {
		ui.Icon(ic.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(col))
	})
	return b
}

// ---- Notes on the page ----

// banner is a line of state the user should read now (a warning, a
// locked voice, a licence) on the subtle fill: an icon in col, the text,
// and trailing actions.
func banner(ic icons.Icon, col style.Color, text string, trailing func()) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	return probeBox("card", ui.Row()).Style(
		style.Gap(px(t, sp2)),
		style.Align(style.Center),
		style.Padding(px(t, sp2), px(t, sp3)),
		style.Radius(px(t, radiusControl)),
		style.Background(k.Subtle),
		style.Wrap(true),
	).Children(func() {
		ui.Icon(ic.Linear).Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.TextColor(col), style.NoShrink(true))
		ui.Text(text).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.Basis(px(t, 160)), style.MinWidth(0))
		if trailing != nil {
			trailing()
		}
	})
}

// noticeKind is what a notice is about: it picks the icon and its colour.
type noticeKind int

const (
	noticeInfo noticeKind = iota
	noticeOK
	noticeWarn
	noticeError
)

// notice is a note on the page (a step's result, a warning): a
// banner with an ⓘ telling more ("" for none), the actions (buttons),
// and × when onClose is set.
func notice(key string, kind noticeKind, text, more string, actions, onClose func()) {
	c := ui.Current()
	k := tok(c.Theme())
	ic, col := icons.InfoCircle, k.Text2
	switch kind {
	case noticeOK:
		ic, col = icons.CheckCircle, k.Success
	case noticeWarn:
		ic, col = icons.DangerTriangle, k.Warning
	case noticeError:
		ic, col = icons.DangerCircle, k.Danger
	}
	banner(ic, col, text, func() {
		if more != "" {
			infoTip(more)
		}
		if actions != nil {
			actions()
		}
		if onClose != nil {
			iconButton(icons.Close, i18n.T("Dismiss")).Key("dismiss").OnClick(onClose)
		}
	}).Key(key)
}
