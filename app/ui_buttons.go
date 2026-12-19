package main

// The kit's buttons by rank (ui_kit.go): primary, record, secondary and
// ghost buttons, menus that drop down, icon buttons and toggles, the "⋯"
// menu, and the play buttons.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// labelIcon is the size of an icon beside a button's label: no taller than
// the label's line (13 pt is a 15.3 DIP line on the Mac), so a button with
// an icon stands as tall as one without.
func labelIcon(t *ui.Theme) float32 { return t.FontSize * 1.15 }

// primaryButton is the view's one core action (Generate, Export, Start):
// MyGo's primary button in ink, near-black (near-white in the dark).
func primaryButton(label string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	b := uiPrimaryButton(label).Style(
		s.Radius(px(t, radiusControl)),
		s.Background(k.Ink),
		s.TextColor(k.OnInk),
		s.Hover(s.Background(k.InkHover)),
		s.Pressed(s.Background(k.InkPressed)),
		s.BorderWidth(1),
		s.BorderColor(s.Transparent),
	)
	return headerFit(b)
}

// primaryIconButton is primaryButton with an icon before its label.
func primaryIconButton(ic icons.Icon, label string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	b := uiPrimaryButton("").Style(
		s.Radius(px(t, radiusControl)),
		s.Background(k.Ink),
		s.TextColor(k.OnInk),
		s.Hover(s.Background(k.InkHover)),
		s.Pressed(s.Background(k.InkPressed)),
		s.BorderWidth(1),
		s.BorderColor(s.Transparent),
	).Label(label)
	b.Children(func() {
		ui.Icon(ic.Linear).Style(s.Width(labelIcon(t)), s.Height(labelIcon(t)))
		ui.Text(label).Style(s.SingleLine(true))
	})
	return headerFit(b)
}

// recordButton is a record or destructive action (Record, Stop
// recording, Erase…): MyGo's primary button in the red-orange.
func recordButton(label string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	recHover := k.Record.Mix(s.Hex("#000000"), 0.1)
	recPressed := k.Record.Mix(s.Hex("#000000"), 0.2)
	return uiPrimaryButton(label).Style(
		s.Radius(px(t, radiusControl)),
		s.Background(k.Record),
		s.TextColor(s.Hex("#ffffff")),
		s.Hover(s.Background(recHover)),
		s.Pressed(s.Background(recPressed)),
		s.BorderWidth(1),
		s.BorderColor(s.Transparent),
	)
}

// secondaryIconButton is a secondary button (ui.Button's look) with an
// icon before its label.
func secondaryIconButton(ic icons.Icon, label string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	b := uiButton("").Style(s.Radius(px(t, radiusControl))).Label(label)
	b.Children(func() {
		ui.Icon(ic.Linear).Style(s.Width(labelIcon(t)), s.Height(labelIcon(t)))
		ui.Text(label).Style(s.SingleLine(true))
	})
	return headerFit(b)
}

// ghostButton is a quiet action: no face until the pointer is on it.
func ghostButton(label string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	b := ghostBase().Style(s.Height(controlH(t)), s.Padding(0, t.Space(2.5))).Label(label)
	b.Children(func() { ui.Text(label).Style(s.SingleLine(true)) })
	return headerFit(b)
}

// ghostIconButton is a ghost button with an icon before its label.
func ghostIconButton(ic icons.Icon, label string) ui.Element {
	c := ui.Current()
	return ghostIconButtonSized(ic, label, labelIcon(c.Theme()))
}

// ghostIconButtonSized is ghostIconButton with its icon at size: smaller
// for glyphs that fill their box (Play, Stop).
func ghostIconButtonSized(ic icons.Icon, label string, size float32) ui.Element {
	c := ui.Current()
	t := c.Theme()
	b := ghostBase().Style(s.Height(controlH(t)), s.Padding(0, t.Space(2.5)), s.Gap(t.Space(1.5))).Label(label)
	b.Children(func() {
		ui.Icon(ic.Linear).Style(s.Width(size), s.Height(size), s.TextColor(tok(t).Text2))
		ui.Text(label).Style(s.SingleLine(true))
	})
	return headerFit(b)
}

// labelOrIcon is a ghost button with an icon and its label, or only the
// icon (with the label as its tooltip) when narrow.
func labelOrIcon(ic icons.Icon, label string, narrow bool) ui.Element {
	if narrow {
		return iconButton(ic, label)
	}
	return ghostIconButton(ic, label).Label(label)
}

// dropButton is a ghost button that opens a menu or a popover: its icon,
// its label and a chevron. Its label names it.
func dropButton(ic icons.Icon, label string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	b := ghostBase().Style(s.Height(controlH(t)), s.Padding(0, t.Space(2)), s.Gap(t.Space(1.5)), s.MinWidth(0), s.Shrink(1)).Label(label)
	b.Children(func() {
		ui.Icon(ic.Linear).Style(s.Width(labelIcon(t)), s.Height(labelIcon(t)), s.TextColor(k.Text2))
		ui.Text(label).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
		ui.Icon(icons.AltArrowDown.Linear).Style(s.Width(px(t, 12)), s.Height(px(t, 12)), s.TextColor(k.Text3))
	})
	return headerFit(b)
}

// dropText is a ghost button that opens a menu: its label and a
// chevron, on the grey fill while on (a filter is set).
func dropText(label string, on bool) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := ghostBase().Style(s.Height(px(t, 25)), s.Padding(0, px(t, 6), 0, px(t, 10)), s.Gap(px(t, sp1)), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Label(label)
	if on {
		b.Style(s.Background(k.Pressed))
	}
	b.Children(func() {
		col := k.Text2
		if on {
			col = k.Text
		}
		ui.Text(label).Style(s.FontSize(px(t, fsCaption)), s.TextColor(col), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
		ui.Icon(icons.AltArrowDown.Linear).Style(s.Width(px(t, 12)), s.Height(px(t, 12)), s.TextColor(k.Text3))
	})
	return b
}

// quietButton is an action in a row of dropText filters (Reset): the
// same size, type and colour as they are, so the row keeps its height
// when it appears.
func quietButton(ic icons.Icon, label string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := ghostBase().Style(s.Height(px(t, 25)), s.Padding(0, px(t, 10), 0, px(t, 8)), s.Gap(px(t, sp1)), s.Align(s.Center), s.NoShrink(true)).Label(label)
	b.Children(func() {
		ui.Icon(ic.Linear).Style(s.Width(px(t, 12)), s.Height(px(t, 12)), s.TextColor(k.Text3))
		ui.Text(label).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.SingleLine(true))
	})
	return b
}

// ghostBase is the face of ghost and icon buttons.
func ghostBase() ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	hover, pressed := k.Hover, k.Pressed
	if inRowActs { // over a row's own tint: a face that shows on it
		hover, pressed = k.ActHover, k.ActPressed
	}
	b := ui.ButtonBase().Style(
		s.Radius(px(t, radiusControl)),
		s.TextColor(k.Text),
		s.BorderWidth(1),
		s.BorderColor(s.Transparent),
		s.Hover(s.Background(hover)),
		s.Pressed(s.Background(pressed)),
	)
	probeBox("button", b)
	return b
}

// iconButton is a square ghost button showing only an icon, 28 DIPs (in
// a page header, headerControlH); tip names it (for the tooltip,
// assistive technology and tests).
func iconButton(ic icons.Icon, tip string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	b := ghostBase().Style(
		s.Radius(px(t, radiusTag)),
		s.Width(iconSide(t)),
		s.Height(iconSide(t)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(k.Text2),
		s.Hover(s.TextColor(k.Text)),
	).Label(tip).Tooltip(tip)
	if inHeader && headerProbe != nil {
		headerProbe(b)
	}
	b.Children(func() {
		ui.Icon(ic.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)))
	})
	return b
}

// floatIconButton is an icon-only button with a face of its own (the
// surface, a hairline), to float over content such as a code box's
// corner; tip names it.
func floatIconButton(ic icons.Icon, tip string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := ui.ButtonBase().Style(
		s.Width(iconSide(t)),
		s.Height(iconSide(t)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(px(t, radiusControl)),
		s.Background(k.Bg),
		s.BorderWidth(1),
		s.BorderColor(k.Line),
		s.TextColor(k.Text2),
		s.Hover(s.Background(k.Hover), s.TextColor(k.Text)),
	).Label(tip).Tooltip(tip)
	b.Children(func() {
		ui.Icon(ic.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)))
	})
	return b
}

// iconToggle is an icon button for something on or off (Star, the
// inspector): Bold and in the pressed face while on.
func iconToggle(ic icons.Icon, on bool, tip string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	col := k.Text2
	if on {
		col = k.Text
	}
	b := ghostBase().Style(
		s.Width(iconSide(t)),
		s.Height(iconSide(t)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(col),
		s.Hover(s.TextColor(k.Text)),
	).Label(tip).Tooltip(tip).Checked(on)
	if inHeader && headerProbe != nil {
		headerProbe(b)
	}
	if on {
		b.Style(s.Background(k.Pressed))
	}
	b.Children(func() {
		ui.Icon(ic.Get(on)).Style(s.Width(px(t, 16)), s.Height(px(t, 16)))
	})
	return b
}

// panelToggle is the header button that shows or hides a side panel
// (the Studio's inspector, a page's list): its icon (panel-left or
// panel-right, the side of the panel) on the pressed face while the
// panel shows.
func panelToggle(ic icons.Icon, shown bool, tip string) ui.Element {
	c := ui.Current()
	b := iconButton(ic, tip).Checked(shown)
	if shown {
		b.Style(s.Background(tok(c.Theme()).Pressed))
	}
	return b
}

// moreMenu is the "⋯" overflow menu of a view, a card or a row: the
// secondary actions that do not need a button of their own.
func moreMenu(tip string, build func(m *ui.Menu)) ui.Element {
	if tip == "" {
		tip = i18n.T("More actions")
	}
	return iconButton(icons.MenuDots, tip).Menu(func(m *ui.Menu) {
		styleMenu(m)
		build(m)
	})
}

// playButton is the round ink play button of a take or a clip: the
// pause glyph while it plays (labelled Stop, with stop). size is in DIPs at 100 %.
func playButton(playing, stop bool, size float32) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	label, ic := i18n.T("Play"), icons.Play
	if playing {
		label, ic = i18n.T("Pause"), icons.Pause
		if stop {
			label, ic = i18n.T("Stop"), icons.Pause
		}
	}
	b := ui.ButtonBase().Style(
		s.Width(px(t, size)),
		s.Height(px(t, size)),
		s.Radius(px(t, size/2)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(k.Ink),
		s.Hover(s.Background(k.InkHover)),
		s.Pressed(s.Background(k.InkPressed)),
	).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Icon(ic.Bold).Style(s.Width(px(t, size*0.44)), s.Height(px(t, size*0.44)), s.TextColor(k.OnInk))
	})
	return b
}

// playButtonReactive is a persistent round ink play/pause button whose icon,
// label and tooltip follow playing() reactively without unmounting the button
// across playback timer ticks.
func playButtonReactive(playing func() bool, stop bool, size float32) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	memo := ui.NewMemo(playing)
	label := func() string {
		if memo.Get() {
			if stop {
				return i18n.T("Stop")
			}
			return i18n.T("Pause")
		}
		return i18n.T("Play")
	}
	b := ui.ButtonBase().Style(
		s.Width(px(t, size)),
		s.Height(px(t, size)),
		s.Radius(px(t, size/2)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Background(k.Ink),
		s.Hover(s.Background(k.InkHover)),
		s.Pressed(s.Background(k.InkPressed)),
	).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if memo.Get() {
				return icons.Pause.Bold
			}
			return icons.Play.Bold
		}).Style(s.Width(px(t, size*0.44)), s.Height(px(t, size*0.44)), s.TextColor(k.OnInk))
	})
	return b
}

// playToggle is a small play / pause icon button: playTip while
// stopped, pauseTip while playing (the label follows).
func playToggle(playing bool, playTip, pauseTip string) ui.Element {
	if playing {
		return iconButton(icons.Pause, pauseTip)
	}
	return iconButton(icons.Play, playTip)
}

// playToggleReactive is a persistent small play/pause icon button whose icon,
// label and tooltip follow playing() reactively without unmounting across ticks.
func playToggleReactive(playing func() bool, playTip, pauseTip string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	memo := ui.NewMemo(playing)
	tip := func() string {
		if memo.Get() {
			return pauseTip
		}
		return playTip
	}
	b := ghostBase().Style(
		s.Radius(px(t, radiusTag)),
		s.Width(iconSide(t)),
		s.Height(iconSide(t)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(k.Text2),
		s.Hover(s.TextColor(k.Text)),
	).Label(tip).Tooltip(tip)
	if inHeader && headerProbe != nil {
		headerProbe(b)
	}
	b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if memo.Get() {
				return icons.Pause.Linear
			}
			return icons.Play.Linear
		}).Style(s.Width(px(t, 16)), s.Height(px(t, 16)))
	})
	return b
}

// headerSelect is a filter menu in a page header (Type, Source, Status):
// it stands as tall as the header's search field and wears its look.
func headerSelect(label string, on bool) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	b := ui.ButtonBase().Style(
		s.Height(controlH(t)),
		s.Padding(0, t.Space(2), 0, t.Space(2.5)),
		s.Gap(px(t, sp1)),
		s.Align(s.Center),
		s.Radius(t.Radius),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.MinWidth(0),
		s.Shrink(1),
		s.Hover(s.Background(k.Hover)),
		s.Pressed(s.Background(k.Pressed)),
	).Label(label)
	b.Children(func() {
		col := k.Text2
		if on {
			col = k.Text
		}
		ui.Text(label).Style(s.TextColor(col), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
		ui.Icon(icons.AltArrowDown.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text3))
	})
	return headerFit(b)
}

// ifStr is a when ok, else b.
func ifStr(ok bool, a, b string) string {
	if ok {
		return a
	}
	return b
}

// ifColor is a when ok, else b.
func ifColor(ok bool, a, b s.Color) s.Color {
	if ok {
		return a
	}
	return b
}
