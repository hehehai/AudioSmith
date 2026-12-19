package main

import "github.com/egoist/mygo/ui"

// The main window alone. WindowHidden sees occlusion (including desktop
// changes); explicit Hide and minimize also have native events, even when
// the surface was already out of sight. Clear each reason independently.
type mainRefresh struct {
	native      *ui.Signal[mainAway]
	hidden      ui.Reader[bool]
	paused      bool
	pending     refreshKind
	logsPending bool
	frame       *ui.FrameLoop
	posting     bool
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
	// Commit before rev's view subscribers run, in the same reactive
	// batch. A newly mounted page reads the new revision on its first
	// build; the old page sees that it's no longer the destination.
	ui.Watch(a.rev.Get, func(_, _ int) {
		if a.uiCtx == c && !r.paused {
			a.router.commit()
			a.setRouter.commit()
		}
	})
	// A burst can also arrive before the host reports that a window is
	// hidden. Only apply posted redraws on the next actual frame. Unlike
	// an always-running animation this loop sleeps until requested.
	r.frame = ui.OnFrame(func(ui.Frame) bool {
		if a.uiCtx == c && !r.paused {
			a.flushMainRefresh()
		}
		return false
	})
	r.frame.Stop()
	surface := c.WindowHidden()
	r.hidden = ui.NewMemo(func() bool { return r.native.Get() != 0 || surface.Get() })
	ui.Watch(r.hidden.Get, func(hidden, _ bool) {
		if a.uiCtx != c {
			return
		}
		r.paused = hidden
		if hidden {
			r.frame.Stop()
			if a.bumpQueued {
				a.bumpQueued = false
				r.pending = refreshAll
			}
			return
		}
		a.flushMainRefresh()
		a.flushToasts()
		if a.integStatusDirty && a.onDevelopersPage() {
			a.refreshIntegStatus(false)
		}
	})
}

func (a *app) flushMainRefresh() {
	pending := a.refresh.pending
	logsPending := a.refresh.logsPending
	a.refresh.pending = 0
	a.refresh.logsPending = false
	switch pending {
	case refreshAll:
		a.bump()
	case refreshLive:
		a.bumpLive()
	}
	if logsPending && a.logsRev != nil && a.logsVisible() {
		a.logsRev.Set(a.logsRev.Peek() + 1)
	}
}

// queueLogsRefresh schedules a single batched logsRev update on the next
// frame without triggering a.rev or tearing down the sidebar/popovers.
func (a *app) queueLogsRefresh() {
	r := &a.refresh
	r.logsPending = true
	if r.frame == nil || r.paused || r.frame.Running() {
		return
	}
	r.frame.Start()
	a.uiCtx.Post(func() {
		if !r.paused && r.frame.Running() {
			a.flushMainRefresh()
		}
	})
}

// The data mutations (including tray/recording actions) are never delayed.
// Only rebuilding the main view waits for paint. A full refresh wins over
// a later live-only update, and a nested post cannot clear its parent's mark.
func (a *app) posted(fn func()) {
	r := &a.refresh
	wasPosting, wasLive, wasNoRefresh := r.posting, a.liveOnly, a.noRefresh
	r.posting, a.liveOnly, a.noRefresh = true, false, false
	defer func() { r.posting, a.liveOnly, a.noRefresh = wasPosting, wasLive, wasNoRefresh }()
	fn()
	if a.noRefresh {
		return
	}
	kind := refreshAll
	if a.liveOnly {
		kind = refreshLive
	}
	a.queueRefresh(kind)
}

func (a *app) queueRefresh(kind refreshKind) {
	r := &a.refresh
	r.pending = max(r.pending, kind)
	if r.frame == nil || r.paused || r.frame.Running() {
		return
	}
	// Flush the first batch before layout timers (e.g. Settings reveal).
	// If more events arrive while the host withholds the frame, leave
	// them for the frame callback instead of queueing another flush.
	r.frame.Start()
	a.uiCtx.Post(func() {
		if !r.paused && r.frame.Running() {
			a.flushMainRefresh()
		}
	})
}

// holdRefresh records only what needs updating. A full rebuild also
// makes its live regions, and both paths sync the latest pointer values.
func (a *app) holdRefresh(kind refreshKind) bool {
	if !a.refresh.paused && !a.refresh.posting {
		return false
	}
	a.refresh.pending = max(a.refresh.pending, kind)
	return true
}
