package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// afterShown schedules fn after d, unless the window is hidden
// (closed to the menu bar, minimized, covered: Context.WindowHidden).
// Calling from a binding or effect that reads WindowHidden automatically
// resumes when the window becomes visible again.
func afterShown(d time.Duration, fn func()) func() {
	c := ui.Current()
	if c == nil || fn == nil {
		return func() {}
	}
	if c.WindowHidden().Get() {
		return func() {}
	}
	cancel := c.After(d, fn)
	ui.OnCleanup(cancel)
	return cancel
}

// afterShownEffect schedules fn after d whenever active() is true and
// the window is visible, cancelling any pending timer on hide or cleanup.
func afterShownEffect(d time.Duration, active func() bool, fn func()) {
	c := ui.Current()
	hidden := c.WindowHidden()
	ui.Effect(func() {
		isHidden := hidden.Get()
		isActive := active()
		if isHidden || !isActive {
			return
		}
		cancel := c.After(d, fn)
		ui.OnCleanup(cancel)
	})
}

// pauseTimer follows main-window visibility in the timer's own effect,
// not the Dynamic building the page: hiding must not remake the page.
// On return the clock or playhead jumps straight to its current value.
func (a *app) pauseTimer(c *ui.Context, kind refreshKind) bool {
	if c != a.uiCtx || a.refresh.hidden == nil {
		return c.WindowHidden().Get()
	}
	if !a.refresh.hidden.Get() {
		return false
	}
	a.refresh.pending = max(a.refresh.pending, kind)
	return true
}

// refreshAfter arms a one-shot page refresh for as long as this view
// shows. The new build arms it again if still needed.
func (a *app) refreshAfter(d time.Duration) {
	c := ui.Current()
	ui.Effect(func() {
		if !a.pauseTimer(c, refreshAll) {
			ui.OnCleanup(c.After(d, a.bump))
		}
	})
}
