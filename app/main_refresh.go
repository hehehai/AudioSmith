package main

import "github.com/egoist/mygo/ui"

// The main window alone. WindowHidden sees occlusion (including desktop
// changes); explicit Hide and minimize also have native events, even when
// the surface was already out of sight. Clear each reason independently.
type mainRefresh struct {
	native  *ui.Signal[mainAway]
	hidden  ui.Reader[bool]
	paused  bool
	pending refreshKind
}

type mainAway uint8

const (
	inTray mainAway = 1 << iota
	minimized
)

type refreshKind uint8

const (
	refreshLive refreshKind = iota + 1
	refreshAll
)

func (a *app) connectMainRefresh() {
	w := a.win
	w.OnHide(func() { a.setMainAway(inTray, true) })
	w.OnShow(func() { a.setMainAway(inTray, false) })
	w.OnMinimize(func() { a.setMainAway(minimized, true) })
	w.OnRestore(func() { a.setMainAway(minimized, false) })
	// A window created Hidden (or hidden before the deferred first
	// Show) need not get OnHide or SurfaceHidden. WindowHidden starts
	// false before the first frame. Sample once when that frame is
	// ready: IsVisible immediately after NewWindow would force Show.
	w.OnReadyToShow(func() {
		a.setMainAway(inTray, !w.IsVisible())
		a.setMainAway(minimized, w.IsMinimized())
	})
}

func (a *app) setMainAway(reason mainAway, away bool) {
	s := a.refresh.native
	v := s.Peek() &^ reason
	if away {
		v |= reason
	}
	s.Set(v)
}

// Watch applies in the main window's context, even when Show was called
// from a tray or another window. Its writes settle together before paint.
func (a *app) watchMainRefresh(c *ui.Context) {
	r := &a.refresh
	surface := c.WindowHidden()
	r.hidden = ui.NewMemo(func() bool { return r.native.Get() != 0 || surface.Get() })
	ui.Watch(r.hidden.Get, func(hidden, _ bool) {
		if a.uiCtx != c {
			return
		}
		r.paused = hidden
		if hidden {
			if a.bumpQueued {
				a.bumpQueued = false
				r.pending = refreshAll
			}
			return
		}
		pending := r.pending
		r.pending = 0
		switch pending {
		case refreshAll:
			a.bump()
		case refreshLive:
			a.bumpLive()
		}
		a.flushToasts()
	})
}

// holdRefresh records only what needs updating. A full rebuild also
// makes its live regions, and both paths sync the latest pointer values.
func (a *app) holdRefresh(kind refreshKind) bool {
	if !a.refresh.paused {
		return false
	}
	a.refresh.pending = max(a.refresh.pending, kind)
	return true
}
