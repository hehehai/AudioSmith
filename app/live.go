package main

// Live parts (thread #205, round 2). MyGo 1.0 builds a Dynamic's elements
// anew each time what it read changes, and the pages, the sidebar and the
// dialogs are Dynamics reading a.rev: a bump makes them anew, which closes
// an open menu or popover, breaks a word being composed in a field, and
// loses the pointer's press. What changes many times a second or every
// second while work runs (a job's progress, the clocks of a running job,
// the activity cards' times) bumps a.live instead, and only the small
// parts that show it (liveRegion, or a binding reading a.live) are made
// again. What changes the structure (a job starts, ends or changes stage,
// a card comes or goes) still bumps a.rev.

import (
	"reflect"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
)

// liveState is the live parts' state.
type liveState struct {
	live *ui.Signal[int]
	// liveOnly says the function post runs now changed only live parts:
	// post then bumps a.live, not a.rev (set through markLive).
	liveOnly bool
	// noRefresh says the function post runs now needs neither a.rev nor
	// a.live (for example, background log lines while the logs view is
	// closed, or Home staleness marks while on another page).
	noRefresh bool
	// jobLast is each job's last update seen, to tell progress from a
	// change of state.
	jobLast map[string]jobs.Job
	// actShape is the activity cards' keys and states when the views were
	// last built: a live bump that changes it bumps a.rev.
	actShape string
}

// bumpLive makes the live parts again; the activity cards are worked out
// again first, and if one came, went or changed state, everything is
// (a.bump).
func (a *app) bumpLive() {
	if a.holdRefresh(refreshLive) {
		return
	}
	if a.live == nil {
		a.bump()
		return
	}
	a.buildActivity()
	if a.activityShape() != a.actShape {
		a.bump()
		return
	}
	a.syncPtrs()
	a.live.Set(a.live.Peek() + 1)
}

// liveRegion makes fn's elements again as the live parts change (and as
// the view around it is made again). fn reads the app's state as it is
// now, not values captured when the view around it was made.
func (a *app) liveRegion(fn func()) {
	ui.Dynamic(func() {
		a.liveTick()
		fn()
	})
}

// liveTick registers a dependency on the live parts (in a binding).
func (a *app) liveTick() {
	if a.live != nil {
		a.live.Get()
	}
}

// markLive tells post that the function it runs changed only live parts.
func (a *app) markLive() { a.liveOnly = true }

// markNoRefresh tells post that the function it runs needs no main view
// rebuild or live tick.
func (a *app) markNoRefresh() { a.noRefresh = true }

// jobLive records j and says whether it changed no more than its progress
// since the last update seen of it: the fraction, the audio made, the
// bytes and the time left, while it runs. Several observers may see the
// same update: the second sees no change, which is live too.
func (a *app) jobLive(j jobs.Job) bool {
	if a.jobLast == nil {
		a.jobLast = map[string]jobs.Job{}
	}
	prev, seen := a.jobLast[j.ID]
	if j.State.Terminal() || j.State == jobs.StateInterrupted {
		delete(a.jobLast, j.ID)
	} else {
		a.jobLast[j.ID] = j
	}
	return seen && progressOnly(prev, j)
}

// progressOnly says whether now differs from was by no more than how far
// it went (see jobLive).
func progressOnly(was, now jobs.Job) bool {
	if was.State != jobs.StateRunning || now.State != jobs.StateRunning {
		return reflect.DeepEqual(was, now)
	}
	if was.Progress.Stage != now.Progress.Stage {
		return false
	}
	// Longform chapter jobs emit a new "chunk i/n" message for every chunk;
	// nothing outside live regions displays it, so chunk progression stays
	// live instead of rebuilding the whole window.
	if !strings.HasPrefix(now.Owner, services.OwnerLongform) && was.Progress.Message != now.Progress.Message {
		return false
	}
	was.Progress, now.Progress = jobs.Progress{}, jobs.Progress{}
	return reflect.DeepEqual(was, now)
}

// postJob is post for an observer of a job's updates: a progress-only
// update makes only the live parts again.
func (a *app) postJob(j jobs.Job, fn func()) {
	a.post(func() {
		fn()
		if a.jobLive(j) {
			a.markLive()
		}
	})
}

// activityShape is the activity cards' keys and states, without their
// details and bars (which are live).
func (a *app) activityShape() string {
	var b strings.Builder
	for _, c := range a.actCards {
		b.WriteString(c.key)
		switch {
		case c.danger:
			b.WriteString("!")
		case c.done:
			b.WriteString("✓")
		}
		if c.action != nil {
			b.WriteString("+")
		}
		b.WriteByte('|')
	}
	return b.String()
}

// actCardOf is the activity card of key as it is now (the zero card,
// ok false, when it went).
func (a *app) actCardOf(key string) (actCard, bool) {
	for _, c := range a.actCards {
		if c.key == key {
			return c, true
		}
	}
	return actCard{}, false
}
