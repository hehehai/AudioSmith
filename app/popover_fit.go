package main

// Popovers that fit the window (thread #84). fitPopover measures the room
// beside the anchor as the window is now (so a resize is followed), picks
// the side, and caps the panel to that room: its content then scrolls
// inside it.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// popoverRoom is where a popover goes beside anchor box r in a window h
// tall: below unless the room there is cramped (under want) and there is
// more above; and the height its panel may take there (its margin from
// the anchor and from the window's edge left out).
func popoverRoom(t *ui.Theme, r ui.Rect, h, want float32) (room float32, above bool) {
	gap := t.Space(1)      // the panel's margin from the anchor
	edge := px(t, sp2) + 4 // air at the window's edge (MyGo keeps 4)
	below := h - (r.Y + r.H) - gap - edge
	over := r.Y - gap - edge
	if below < want && over > below {
		return max(over, 0), true
	}
	return max(below, 0), false
}

// fitPopover is ui.Popover (the theme's look, at least as wide as
// anchor) whose panel never leaves the window: below anchor, or above it
// when below is cramped, at most as tall as the room there.
func fitPopover(anchor ui.Element, open *ui.Signal[bool], want float32, fn func()) {
	c := ui.Current()
	winSize := c.Size()
	t := curTheme(c)
	w := want
	if w <= 0 {
		w = px(t, 300)
	}
	_, above := popoverRoom(t, anchor.Bounds(), winSize.Peek().Height, w)
	side := ui.SideBottom
	if above {
		side = ui.SideTop
	}
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		r := anchor.Bounds()
		panel.Style(
			s.MinWidth(r.W),
			s.Padding(t.Space(1)),
			s.Radius(px(t, radiusMenu)),
			s.Background(s.Palette.Background),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			s.Overflow(s.Clip),
			s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: s.RGBA(0, 0, 0, 0.18)}),
			popoverMotion(),
			s.MaxHeight(func() float32 {
				sz := winSize.Get()
				rm, _ := popoverRoom(c.Theme(), anchor.Bounds(), sz.Height, w)
				return rm
			}),
		)
		fn()
	}, ui.Placement{Side: side, Align: s.Start, Offset: t.Space(1)})
}

// sidePopover is a popover in the kit's look beside anchor, after it (on
// its right), its top at the anchor's top: menus of the sidebar and the
// rail ("··· More").
func sidePopover(anchor ui.Element, open *ui.Signal[bool], fn func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		popoverShell(t, panel).Style(s.Padding(px(t, 4)))
		fn()
	}, ui.Placement{Side: ui.SideRight, Align: s.Start, Offset: px(t, 6)})
}

// popoverShell gives a floating panel the kit's look: the menu radius on
// the background, a hairline, a soft shadow, and pop-in motion.
func popoverShell(t *ui.Theme, panel ui.Element) ui.Element {
	k := tok(t)
	return panel.Style(
		s.Radius(px(t, radiusMenu)),
		s.Background(k.Bg),
		s.BorderWidth(1),
		s.BorderColor(k.Line),
		s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: s.RGBA(0, 0, 0, 0.18)}),
		popoverMotion(),
	)
}
