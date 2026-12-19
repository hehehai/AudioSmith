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

// popoverFit binds the panel to its anchor after layout. PopoverBase
// flips it at layout time; cap long lists to keep them below when
// there is room, even if more space is available above.
func popoverFit(anchor ui.Element, want float32) s.Attr {
	c := ui.Current()
	winSize, size := c.Size(), anchor.Size()
	return s.Dynamic(func() s.Attr {
		sz, box := winSize.Get(), size.Get()
		if box.Height == 0 {
			return s.MaxHeight(sz.Height)
		}
		rm, _ := popoverRoom(c.Theme(), anchor.Bounds(), sz.Height, want)
		return s.Of(s.MinWidth(box.Width), s.MaxHeight(rm))
	})
}

// fitPopover is ui.Popover (the theme's look, at least as wide as
// anchor) whose panel never leaves the window: below anchor, or above it
// when below is cramped, at most as tall as the room there.
func fitPopover(anchor ui.Element, open *ui.Signal[bool], want float32, fn func()) {
	t := curTheme(ui.Current())
	if want <= 0 {
		want = px(t, 300)
	}
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		opaqueSurface(panel).Style(
			popoverFit(anchor, want),
			s.Padding(t.Space(1)),
			s.Radius(px(t, radiusMenu)),
			s.Background(s.Palette.Background),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			s.Overflow(s.Clip),
			s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: s.RGBA(0, 0, 0, 0.18)}),
			popoverMotion(),
		)
		fn()
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: t.Space(1)})
}

// sidePopover is a popover in the kit's look beside anchor, after it (on
// its right), its top at the anchor's top: menus of the sidebar and the
// rail ("··· More").
func sidePopover(anchor ui.Element, open *ui.Signal[bool], fn func()) {
	c := ui.Current()
	t := curTheme(c)
	winSize := c.Size()
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		popoverShell(t, panel).Style(
			s.Padding(px(t, 4)),
			s.MaxHeight(func() float32 { return max(winSize.Get().Height-px(t, sp3)*2, px(t, 120)) }),
		)
		fn()
	}, ui.Placement{Side: ui.SideRight, Align: s.Start, Offset: px(t, 6), EdgeMargin: px(t, sp3)})
}

// popoverShell gives a floating panel the kit's look: an opaque elevated
// surface (blocking pointer pass-through) with the menu radius, a crisp
// hairline, clip, a soft shadow, and pop-in motion.
func popoverShell(t *ui.Theme, panel ui.Element) ui.Element {
	k := tok(t)
	bg := k.Bg
	border := k.Line
	shadow := s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: s.RGBA(0, 0, 0, 0.18)}
	if t.Dark {
		bg = k.G[2]
		border = k.G[4]
		shadow = s.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: s.RGBA(0, 0, 0, 0.48)}
	}
	return opaqueSurface(panel).Style(
		s.Radius(px(t, radiusMenu)),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Overflow(s.Clip),
		s.Shadow(shadow),
		popoverMotion(),
	)
}
