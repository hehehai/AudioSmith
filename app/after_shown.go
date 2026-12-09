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
