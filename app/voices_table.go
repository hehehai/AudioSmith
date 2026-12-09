package main

// The voice tables of 0.5 F4 (Discover's 全部, Mine; after ElevenLabs'
// voice library), on the row kit (ui_list.go): rows whose body opens the
// voice's detail and whose end holds ▶, 「使用」 and ⋯ (each with a face
// under the pointer, thread #129). A row playing
// its preview is tinted and its ▶ is a pause; the row whose detail is
// open is selected.

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// voiceTableTrail is the room the rows' actions take (▶, 「使用」, ⋯),
// DIPs at 100 %.
const voiceTableTrail = 148

// voiceRow is a row of a voice table (the row kit's, ui_list.go):
// cells (avatar, name, meta values) in a button that opens the voice's
// detail, then actions. It reports a click on the row's body.
func voiceRow(key, label string, st rowState, cells, actions func()) ui.Element {
	return voiceListRow(listRowSpec{key: key, label: label, state: st}, cells, actions)
}

// voiceListRow is voiceRow from a row spec (key, label, state, del,
// menu: the ⋯ that ends the actions and the row's context menu); it
// sets the tooltip and the actions' width.
func voiceListRow(s listRowSpec, cells, actions func()) ui.Element {
	s.tip, s.trail = i18n.T("Open the voice's details"), voiceTableTrail
	return listRow(s, cells, actions)
}

// voiceNameCell is a row's avatar (portrait or initial) and its name
// over a grey line; the name in the accent while it plays.
func voiceNameCell(name, sub string, bmp *ui.Bitmap, playing bool, marks func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.Avatar(name, bmp).Style(style.Width(px(t, listThumbD)), style.Height(px(t, listThumbD)), style.NoShrink(true))
	listTitleMarks(name, sub, playing, marks)
}

// previewToggle is a row's ▶ (the pause glyph, labelled Stop, while it
// plays).
func previewToggle(key string, playing bool) ui.Element {
	return previewToggleIf(key, playing, true)
}

// previewToggleIf is previewToggle, disabled and saying so when the
// voice has nothing to play (ok false): every voice row has its ▶.
func previewToggleIf(key string, playing, ok bool) ui.Element {
	switch {
	case !ok:
		return iconButton(icons.Play, i18n.T("No preview for this voice")).Disabled(true)
	case playing:
		return iconButton(icons.Pause, i18n.T("Stop"))
	}
	return iconButton(icons.Play, i18n.T("Preview"))
}

// useButton is a row's 「使用」: a small text button on a hairline, as
// tall as the row's icon buttons, with their face under the pointer.
func useButton(key, tip string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	label := i18n.X("voice row", "Use")
	b := ghostBase().Style(style.Height(iconSide(t)), style.Padding(0, px(t, 10)), style.BorderWidth(1), style.BorderColor(tok(t).Line), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Label(label).Tooltip(tip)
	b.Children(func() { ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.SingleLine(true)) })
	return b
}

// sectionRow is a section's title in a voice page (「推荐」, 「全部」),
// with an optional count after it.
func sectionRow(key, title, count string) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key(key).Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.NoShrink(true), style.Padding(px(t, sp2), 0, 0)).Children(func() {
		ui.Text(title).Style(style.FontSize(px(t, fsSection)), style.FontWeight(600)).Role(ui.RoleHeading)
		if count != "" {
			ui.Text(count).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text3))
		}
	})
}
