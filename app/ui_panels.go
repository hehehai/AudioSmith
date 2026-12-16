package main

// The kit's side panels: floating cards over the page (#126).

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

const (
	panelInDur  = 240 * time.Millisecond
	panelOutDur = 180 * time.Millisecond
)

func easeInQuad(t float32) float32 { return t * t }

// pageWidth is the width of the page beside the sidebar (or the rail).
func (a *app) pageWidth() float32 {
	if a.sectionW > 0 {
		return a.sectionW
	}
	c := a.uiCtx
	if c == nil {
		c = ui.Current()
	}
	t := c.Theme()
	w := c.Size().Peek().Width
	side := a.sideW
	if a.railMode() {
		side = px(t, railWidth)
	}
	return w - side
}

// floatState is a floating panel's life.
type floatState struct {
	seen, mounted, closing bool
	wasLane                bool
	item                   any
	val                    float32
	slide                  *ui.Animated
}

// floatPanel describes a floating panel.
type floatPanel struct {
	key, label string
	w          float32
	left       bool
	lane       bool
	fill       bool
	x          bool
	item       any
	close      func()
}

// float returns key's floating panel's state.
func (a *app) float(key string) *floatState {
	if a.floats == nil {
		a.floats = map[string]*floatState{}
	}
	st := a.floats[key]
	if st == nil {
		st = &floatState{}
		a.floats[key] = st
	}
	return st
}

// dismissPanel returns what sends key's panel out, for its ✕.
func (a *app) dismissPanel(key string) func() {
	return func() {
		if st := a.float(key); st.mounted {
			st.closing = true
			if st.slide != nil {
				st.slide.Animate(0, ui.Animation{Duration: panelOutDur, Ease: easeInQuad})
			}
			a.bump()
		}
	}
}

// opaqueSurface marks an opaque floating container (such as a side
// drawer or overlay card) as a pointer hit-test barrier so hover,
// tooltips, and clicks over its blank areas do not pass through to
// siblings underneath.
//
// In MyGo's ui/input.go hitIn, plain containers without
// flagClickable|flagHovers|flagFocusable|flagTextInput|flagDragWindow
// return 0 and let the pointer fall through. Setting style.CursorDefault
// (non-zero in style) sets flagHovers during restyle without allocating
// a nodeExt/OnHover closure, without overriding existing OnHover
// handlers, without changing the cursor to a pointer hand, without
// marking the surface clickable for accessibility/press state, and
// without interfering with child controls or scroll containers.
func opaqueSurface(el ui.Element) ui.Element {
	return el.Style(s.Cursor(s.CursorDefault))
}

// floating builds p's panel while open, and while it slides out.
func (a *app) floating(p floatPanel, open bool, build func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	st := a.float(p.key)
	first := !st.seen
	laneChanged := st.seen && st.wasLane != p.lane
	st.seen = true
	st.wasLane = p.lane
	if open && p.item != st.item {
		st.item, st.closing = p.item, false
	}
	if !open {
		st.closing = false
		if build == nil || !st.mounted || laneChanged {
			st.mounted = false
			st.slide = nil
			st.val = 0
			return
		}
	}
	gap := px(t, sp4)
	w := max(min(p.w, a.pageWidth()-px(t, 48)-gap), px(t, 200))
	in := open && !st.closing
	noAnim := (a.win == nil && !a.testMotion) || a.prefs.Appearance.ReduceMotion
	initVal := st.val
	if noAnim {
		if in {
			initVal = 1
		} else {
			initVal = 0
		}
	} else if st.slide != nil {
		initVal = st.slide.Peek()
	} else if !st.mounted {
		if first {
			initVal = 1
		} else {
			initVal = 0
		}
	}
	slide := ui.NewAnimated(initVal, ui.Animation{Duration: panelInDur, Ease: ui.EaseOut})
	st.slide = slide
	ui.OnCleanup(func() {
		if st.slide == slide {
			st.val = slide.Peek()
			st.slide = nil
		}
	})
	st.mounted = true
	if in {
		if initVal < 1 {
			slide.Animate(1, ui.Animation{Duration: panelInDur, Ease: ui.EaseOut})
		}
	} else {
		if initVal > 0 {
			slide.Animate(0, ui.Animation{Duration: panelOutDur, Ease: easeInQuad})
		}
	}
	v := slide.Peek()
	if !in && v < 0.001 && ui.Untrack(slide.Settled) {
		st.mounted = false
		st.slide = nil
		st.val = 0
		if st.closing {
			st.closing = false
			if p.close != nil {
				p.close()
			}
		}
		return
	}
	// Watch slide settling when closing so we unmount once slid out.
	ui.Effect(func() {
		cur := slide.Get()
		settled := slide.Settled()
		if !in && cur < 0.001 && settled {
			c.Post(func() {
				if st.slide != slide {
					return
				}
				wasClosing := st.closing
				st.closing = false
				st.mounted = false
				st.slide = nil
				st.val = 0
				if wasClosing && p.close != nil {
					p.close()
				}
				a.bump()
			})
		}
	})

	if p.lane && !p.left {
		ui.Box().Style(
			s.NoShrink(true),
			s.Width(func() float32 { return slide.Get() * (w + gap) }),
		)
	}
	r := px(t, radiusCard)
	edgeAttr := s.Of(s.Right(0), s.Radius(r, 0, 0, r), s.BorderWidth(1, 0, 1, 1))
	if p.left {
		edgeAttr = s.Of(s.Left(0), s.Radius(0, r, r, 0), s.BorderWidth(1, 1, 1, 0))
	}
	card := opaqueSurface(ui.Column().Key(p.key+"-float").Style(
		s.Position(s.Absolute),
		s.Top(bodyTop(t)),
		s.Bottom(gap),
		s.Width(w),
		s.Background(k.Bg),
		s.BorderColor(k.Line),
		s.Overflow(s.Clip),
		s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 6, Spread: 0, Color: s.RGBA(0, 0, 0, 0.06)}),
		edgeAttr,
		s.X(func() float32 {
			dx := (1 - slide.Get()) * (w + gap)
			if p.left {
				return -dx
			}
			return dx
		}),
		s.Opacity(func() float32 { return slide.Get() }),
	).Label(p.label))
	if in && p.close != nil {
		ui.Shortcut(0, ui.KeyEscape, func() {
			a.dismissPanel(p.key)()
			a.bump()
		})
	}
	card.Children(func() {
		if p.x && p.close != nil {
			ui.Row().Style(s.Padding(px(t, sp2), px(t, sp2), 0), s.Justify(s.End), s.NoShrink(true)).Children(func() {
				iconButton(icons.Close, i18n.T("Close")).Key("close").OnClick(func() {
					defer a.bump()
					a.dismissPanel(p.key)()
				})
			})
		}
		if p.fill {
			ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(build)
			return
		}
		scrollView(headerNav.app, p.key).Style(s.Grow(1), s.MinHeight(0)).Children(build)
	})
}

const panelPad = sp4

func laneWidth(t *ui.Theme, w float32) float32 { return w + px(t, sp4) }

func panelHeader(title string, close func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		sectionHeading(title).Style(s.Grow(1))
		iconButton(icons.Close, i18n.T("Close")).Key("close").OnClick(close)
	})
}

type panelState struct {
	open, set bool
}

func (sp *panelState) layout(a *app, width, minMain float32) (inline, shown bool) {
	inline = a.pageWidth()-width >= minMain
	shown = inline
	if sp.set {
		shown = sp.open
	}
	return inline, shown
}

func (sp *panelState) toggle(a *app, ic icons.Icon, shown bool, showTip, hideTip string) {
	tip := showTip
	if shown {
		tip = hideTip
	}
	panelToggle(ic, shown, tip).OnClick(func() {
		sp.open, sp.set = !shown, true
		if a != nil {
			a.bump()
		}
	})
}

func (sp *panelState) view(a *app, key, label string, inline, shown bool, width float32, build func()) {
	hide := func() {
		sp.open, sp.set = false, true
		a.bump()
	}
	a.floating(floatPanel{key: key, label: label, w: width, lane: inline, x: !inline, close: hide}, shown, build)
}
