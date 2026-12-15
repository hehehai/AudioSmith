package main

import (
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

// curTheme reads the current theme without registering a reactive
// dependency inside a view body (top-level Dynamic scopes already track
// c.Theme()).
func curTheme(c *ui.Context) *ui.Theme { return ui.Untrack(c.Theme) }

// uiSync tracks pointer-backed signals so existing Go struct state and
// MyGo 1.0 retained-mode widgets stay in sync without losing focus.
type uiSync struct {
	uiCtx          *ui.Context
	postCtx        atomic.Pointer[ui.Context] // published to goroutines posting work
	refresh        mainRefresh
	rev            *ui.Signal[int]
	toastRev       *ui.Signal[int]
	ptrs           map[any]ptrBinding
	syncing        bool
	bumpQueued     bool
	lastTimerAt    time.Time
	activeRoute    *ui.Route
	settingsScroll map[string]*ui.ScrollState
	revealAnchors  map[string]ui.Element
	onPageBuild    func()
	lastTheme      string
	lastScale      float64
	lastRedMot     bool
}

type ptrBinding struct {
	users int
	sig   any
	sync  func()
	pull  func()
}

func (a *app) initUI() {
	if a.rev == nil {
		a.rev = ui.NewSignal(0)
	}
	if a.refresh.native == nil {
		a.refresh.native = ui.NewSignal(mainAway(0))
	}
	if a.toastRev == nil {
		a.toastRev = ui.NewSignal(0)
	}
	if a.live == nil {
		a.live = ui.NewSignal(0) // live.go
	}
	if a.ptrs == nil {
		a.ptrs = make(map[any]ptrBinding)
	}
}

func (a *app) pullPtr(p any) {
	if a == nil {
		return
	}
	if b, ok := a.ptrs[p]; ok && b.pull != nil {
		b.pull()
	}
}

func (a *app) syncPtrs() {
	a.syncing = true
	defer func() { a.syncing = false }()
	for _, b := range a.ptrs {
		b.sync()
	}
}

// uiAction runs an app command on click, then publishes its field edits.
// A method expression keeps just one closure per control, not a second
// one capturing the same receiver as a bound method value.
func (a *app) uiAction(run func(*app)) func() {
	return func() {
		defer a.bump()
		run(a)
	}
}

// navAction opens a fixed destination on click, not when the view is built.
func (a *app) navAction(path string) func() {
	return func() {
		defer a.bump()
		a.navigate(path)
	}
}

// bump pushes any plain-field mutations into pointer-backed signals and
// notifies dynamic view regions that observe a.rev. Call from handlers,
// a.post, and state-mutating methods (never from inside a view body).
func (a *app) bump() {
	if a.rev == nil || a.holdRefresh(refreshAll) {
		return
	}
	// A synchronous user action has already included all posted changes.
	// Do not rebuild the page again on the next frame (e.g. after reveal).
	a.refresh.pending = 0
	if loop := a.refresh.frame; loop != nil {
		loop.Stop()
	}
	a.syncPtrs()
	a.rev.Set(a.rev.Peek() + 1)
}

func (a *app) bumpLater() {
	if a.holdRefresh(refreshAll) || a.bumpQueued {
		return
	}
	if a.uiCtx == nil {
		a.bump()
		return
	}
	a.bumpQueued = true
	a.uiCtx.Post(func() {
		if !a.bumpQueued {
			return
		}
		a.bumpQueued = false
		a.bump()
	})
}

// bindPtr shares a signal across all mounted controls for p. The final
// unmount releases p: it can be a local (new on every rebuild) or part
// of a document that is no longer open. Never scan those on later bumps.
func bindPtr[T comparable](a *app, p *T) *ui.Signal[T] {
	if a == nil {
		return ui.NewSignal(*p)
	}
	if a.ptrs == nil {
		a.ptrs = make(map[any]ptrBinding)
	}
	ui.OnCleanup(func() {
		b := a.ptrs[p]
		b.users--
		if b.users == 0 {
			delete(a.ptrs, p)
		} else {
			a.ptrs[p] = b
		}
	})
	if b, ok := a.ptrs[p]; ok {
		b.users++
		a.ptrs[p] = b
		return b.sig.(*ui.Signal[T])
	}
	last := *p
	sig := ui.NewSignal(last)
	a.ptrs[p] = ptrBinding{
		users: 1,
		sig:   sig,
		sync: func() {
			curP := *p
			curS := sig.Peek()
			if curP != last {
				last = curP
				if curS != curP {
					sig.Set(curP)
				}
			} else if curS != last {
				*p = curS
				last = curS
			}
		},
		pull: func() {
			curS := sig.Peek()
			*p = curS
			last = curS
		},
	}
	return sig
}

// watchChange skips Watch's initial notification: mounting a widget is
// not a user edit, even if its value differs from the type's zero value.
func watchChange[T comparable](read func() T, changed func(T)) {
	first := true
	ui.Watch(read, func(v, _ T) {
		if first {
			first = false
			return
		}
		changed(v)
	})
}

// usePtr binds p to a stable signal on a and mirrors widget writes back
// to *p while the current component is mounted. Non-string controls
// (toggles, segmented controls, sliders, numeric selects) schedule a
// view refresh when user interaction changes *p.
func usePtr[T comparable](a *app, p *T) *ui.Signal[T] {
	sig := bindPtr(a, p)
	watchChange(sig.Get, func(v T) {
		if a != nil && a.syncing {
			return
		}
		if *p == v {
			return
		}
		if a != nil {
			a.pullPtr(p)
		} else {
			*p = v
		}
		if a != nil && a.uiCtx != nil {
			if _, isStr := any(v).(string); !isStr {
				a.bumpLater()
			}
		}
	})
	return sig
}

// localPtr creates a component-local signal initialized from *p and
// mirrors changes back to *p (for helpers that do not take *app).
func localPtr[T comparable](p *T) *ui.Signal[T] {
	sig := ui.NewSignal(*p)
	ui.Effect(func() {
		*p = sig.Get()
	})
	return sig
}
