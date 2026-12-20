package main

// The kit's parts of the ActNow family's window layout: tooltips with
// their keys and under the title bar, and Settings' groups of rows with
// a line under each name. The pages' headers are ui_page_header.go.

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/actnowkit/uikit/form"
	"github.com/hehehai/actnowkit/uikit/widgets"
)

// Sizes of the window layout, DIPs at 100 %.
const (
	fsPageTitle  = 16
	radiusDialog = 18
)

// settingW is the standard form control width at the theme's scale.
func settingW(t *ui.Theme) float32 { return px(t, form.SettingControlW) }

// tip is a tooltip with the keys that do the same after it: "Search
// (⌘F)"; keys "" leaves text as it is. Every icon-only button has one.
func tip(text, keys string) string {
	if text == "" && keys != "" {
		return " (" + keys + ")"
	}
	return widgets.Tip(text, keys)
}

// tooltipBelow is Element.Tooltip shown under e: for the controls in the
// title bar, whose tip above would go under the traffic lights.
func tooltipBelow(e ui.Element, tipText string) ui.Element {
	if tipText == "" {
		return e
	}
	c := ui.Current()
	e.Description(tipText)
	t := c.Theme()
	ui.TooltipBase(e, tipText, func(box ui.Element) {
		box.Style(
			style.MaxWidth(t.Space(80)),
			style.Padding(t.Space(1.25), t.Space(2)),
			style.Radius(px(t, radiusTag)),
			style.Background(style.Palette.Inverse),
			style.TextColor(style.Palette.InverseText),
			style.BorderWidth(1),
			style.BorderColor(tooltipBorder),
			style.FontSize(t.FontSize-1),
			style.Shadow(tooltipShadow),
		)
		box.Children(func() { ui.Text(tipText) })
	})
	return e
}

// iconButtonBelow is iconButton with its tip under it.
func iconButtonBelow(ic icons.Icon, label string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := ghostBase().Style(
		style.Width(px(t, 28)),
		style.Height(px(t, 28)),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.TextColor(k.Text2),
		style.Hover(style.TextColor(k.Text)),
	).Label(label)
	tooltipBelow(b, label)
	b.Children(func() {
		ui.Icon(ic.Linear).Style(style.Width(px(t, 16)), style.Height(px(t, 16)))
	})
	return b
}

// Settings' groups rhythm (DIPs at 100 %, thread #96).
const (
	groupPadX     = sp4
	groupPadY     = sp1
	groupRowPadY  = sp3
	groupTitleGap = sp2
	groupCtrlGap  = sp4
	groupWrapGap  = sp3
)

// subHeading heads a part of a Settings section that was a section of its
// own (Pronunciation in Studio, Permissions in Dictation): over its groups.
func subHeading(title string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	return ui.Text(title).Style(style.FontSize(px(t, fsSection)), style.FontWeight(600), style.Margin(px(t, sp3), 0, 0, 0))
}

// settingDepth is how deep the group being built is, and settingCount how
// many rows it has so far (the second on draws a hairline above itself).
// Built on the UI thread only.
var settingDepth, settingCount int

// settingGroup is a group of settings: title ("" none) over a box
// holding fn's rows.
func settingGroup(title string, fn func()) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	if settingDepth > 0 {
		if title != "" {
			settingLine()
			sectionTitleText(title).Style(style.Margin(px(t, sp4), 0, -px(t, sp1), 0))
			settingCount = 0
		}
		fn()
		return
	}
	ui.Column().Style(style.Gap(px(t, groupTitleGap)), style.NoShrink(true)).Children(func() {
		if title != "" {
			sectionTitleText(title)
		}
		ui.Column().Style(style.Padding(px(t, groupPadY), px(t, groupPadX)), style.Radius(px(t, radiusCard)), style.Background(k.Sidebar)).Children(func() {
			outer := settingCount
			settingDepth++
			settingCount = 0
			defer func() { settingDepth--; settingCount = outer }()
			fn()
		})
	})
}

// settingLine draws the hairline above a group's second row on.
func settingLine() {
	c := ui.Current()
	if settingDepth == 0 {
		return
	}
	settingCount++
	if settingCount > 1 {
		ui.Box().Style(style.Height(1), style.Background(tok(c.Theme()).Line.Alpha(0.6)), style.NoShrink(true))
	}
}

// groupRow is a row of a group: name and its line (note, its colour
// col: the zero colour for the secondary grey), the controls at the right
// edge, or under the name when both do not fit; selectable notes are
// states to copy (a path, a version).
func groupRow(key, title, note string, col style.Color, selectable bool, control func()) {
	c := ui.Current()
	t := c.Theme()
	settingLine()
	var text, ctrl ui.Element
	var texts [2]ui.Element
	ui.Row().Key(key).Style(style.Wrap(true), style.GapX(px(t, groupCtrlGap)), style.GapY(px(t, groupWrapGap)), style.Align(style.Center), style.MinHeight(px(t, 44)), style.Padding(px(t, groupRowPadY), 0)).Children(func() {
		text = ui.Column().Style(style.Grow(1), style.Basis(px(t, 160)), style.MinWidth(px(t, 140)), style.Gap(px(t, 2))).Children(func() {
			texts[0] = ui.Text(title).Style(style.MinWidth(0))
			if note != "" {
				n := caption(note).Style(style.MinWidth(0))
				texts[1] = n
				if selectable {
					n.Selectable()
				}
				if col.IsSet() {
					n.Style(style.TextColor(col))
				}
			}
		})
		ctrl = ui.Row().Style(style.Wrap(true), style.Gap(px(t, sp2)), style.Align(style.Center), style.Justify(style.End), style.Shrink(1), style.MinWidth(0)).Children(control)
	})
	if groupRowLaid != nil {
		groupRowLaid(key, text, ctrl, texts)
	}
}

// groupRowLaid, when set (tests), sees each group row's text column, row
// of controls and texts (title, note: the zero Element for none) as they
// are built: their Bounds are the last frame's.
var groupRowLaid func(key string, text, ctrl ui.Element, texts [2]ui.Element)

// settingBlock is a part of a group that is no row (a list, a note, a
// table): fn under a hairline like a row, as far from it as a row's text.
func settingBlock(key string, fn func()) {
	c := ui.Current()
	t := c.Theme()
	settingLine()
	pad := px(t, sp2)
	if settingDepth > 0 {
		pad = px(t, groupRowPadY)
	}
	ui.Column().Key(key).Style(style.Gap(px(t, sp2)), style.Padding(pad, 0)).Children(fn)
}

// settingGroupBlock is a group holding one block: a list, a table or a
// form that is no row.
func settingGroupBlock(title, key string, fn func()) {
	settingGroup(title, func() { settingBlock(key, fn) })
}

// settingNote is a line of explanation or state in a group (an intro, "No
// … yet", an error) as a block of its own; outside a group, the caption
// alone. It returns the caption (TextColor for an error).
func settingNote(key, text string) ui.Element {
	if settingDepth == 0 {
		return caption(text).Key(key)
	}
	var n ui.Element
	settingBlock(key, func() { n = caption(text) })
	return n
}

// settingFoot is a line that belongs to the row above it, without a
// hairline of its own (a field that goes with a setting, a note on it):
// nearer that row's text than the next row's.
func settingFoot(key string, fn func()) {
	c := ui.Current()
	t := c.Theme()
	ui.Column().Key(key).Style(style.Gap(px(t, sp1)), style.Margin(-px(t, sp1), 0, 0, 0), style.Padding(0, 0, px(t, groupRowPadY), 0)).Children(fn)
}

// linkButton is a small action in the accent colour in a line under a
// setting ("Use a different setting for this app").
func linkButton(label string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	b := ghostBase().Style(style.Padding(px(t, 2), px(t, 6)), style.Margin(0, -px(t, 6)), style.NoShrink(true)).Label(label)
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Accent), style.SingleLine(true))
	})
	return b
}
