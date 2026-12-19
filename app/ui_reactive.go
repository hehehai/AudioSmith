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

// savedTextSel records a text input's caret/selection and text length
// right before a ui.Dynamic rebuild so the newly mounted widget restores
// the exact caret position instead of resetting to the end.
type savedTextSel struct {
	start, end int
	textLen    int
}

// uiSync tracks pointer-backed signals so existing Go struct state and
// MyGo 1.0 retained-mode widgets stay in sync without losing focus.
type uiSync struct {
	uiCtx            *ui.Context
	rev              *ui.Signal[int]
	toastRev         *ui.Signal[int]
	logsRev          *ui.Signal[int]
	textInputFocused *ui.Signal[bool]
	ptrs             map[any]ptrBinding
	localPulls       map[any]func()
	textSels         map[any]savedTextSel
	caretSavers      map[any]*func() savedTextSel
	syncing          bool
	bumpQueued       bool
	lastTimerAt      time.Time
	postCtx          atomic.Pointer[ui.Context] // published to goroutines posting work
	refresh          mainRefresh
	settingsScroll   map[string]*ui.ScrollState
	scrollStates     map[string]*ui.ScrollState
	revealAnchors    map[string]ui.Element
	onPageBuild      func()
	lastTheme        string
	lastScale        float64
	lastRedMot       bool
}

type ptrBinding struct {
	sig    any
	sync   func()
	pull   func()
	refs   int
	pinned bool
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
	if a.logsRev == nil {
		a.logsRev = ui.NewSignal(0)
	}
	if a.live == nil {
		a.live = ui.NewSignal(0) // live.go
	}
	if a.textInputFocused == nil {
		a.textInputFocused = ui.NewSignal(false)
	}
	if a.ptrs == nil {
		a.ptrs = make(map[any]ptrBinding)
	}
	if a.textSels == nil {
		a.textSels = make(map[any]savedTextSel)
	}
	if a.caretSavers == nil {
		a.caretSavers = make(map[any]*func() savedTextSel)
	}
}

// saveCarets snapshots the live caret/selection of every tracked TextInput
// and TextArea before a.rev triggers a ui.Dynamic rebuild. Rebuilding the
// map each pass also drops any stale entries for unmounted fields without
// clearing carets mid-rebuild.
func (a *app) saveCarets() {
	if a == nil {
		return
	}
	if len(a.caretSavers) == 0 {
		a.textSels = nil
		return
	}
	sels := make(map[any]savedTextSel, len(a.caretSavers))
	for k, fn := range a.caretSavers {
		if fn != nil && *fn != nil {
			sels[k] = (*fn)()
		}
	}
	a.textSels = sels
}

// keepTextAreaCaret preserves ta's caret and selection across ui.Dynamic
// rebuilds (a.bump), preventing MyGo's newTextEdit from resetting the caret
// to the end of the text.
func keepTextAreaCaret(a *app, p *string, ta *ui.TextAreaElement) *ui.TextAreaElement {
	if a == nil || p == nil || ta == nil {
		return ta
	}
	if a.textSels != nil {
		if sel, ok := a.textSels[p]; ok {
			curLen := len(*p)
			if !(sel.textLen == 0 && curLen > 0) {
				ta.SetTextSelection(sel.start, sel.end)
			}
		}
	}
	if a.caretSavers == nil {
		a.caretSavers = make(map[any]*func() savedTextSel)
	}
	fn := func() savedTextSel {
		s, e := ta.TextSelection()
		return savedTextSel{start: s, end: e, textLen: len(*p)}
	}
	slot := &fn
	a.caretSavers[p] = slot
	ui.OnCleanup(func() {
		if a.caretSavers[p] == slot {
			delete(a.caretSavers, p)
		}
	})
	return ta
}

// keepTextInputCaret preserves ti's caret and selection across ui.Dynamic
// rebuilds (a.bump), preventing MyGo's newTextEdit from resetting the caret
// to the end of the text.
func keepTextInputCaret(a *app, p *string, ti *ui.TextInputElement) *ui.TextInputElement {
	if a == nil || p == nil || ti == nil {
		return ti
	}
	if a.textSels != nil {
		if sel, ok := a.textSels[p]; ok {
			curLen := len(*p)
			if !(sel.textLen == 0 && curLen > 0) {
				ti.SetTextSelection(sel.start, sel.end)
			}
		}
	}
	if a.caretSavers == nil {
		a.caretSavers = make(map[any]*func() savedTextSel)
	}
	fn := func() savedTextSel {
		s, e := ti.TextSelection()
		return savedTextSel{start: s, end: e, textLen: len(*p)}
	}
	slot := &fn
	a.caretSavers[p] = slot
	ui.OnCleanup(func() {
		if a.caretSavers[p] == slot {
			delete(a.caretSavers, p)
		}
	})
	return ti
}

func (a *app) pullPtr(p any) {
	if a == nil {
		return
	}
	if b, ok := a.ptrs[p]; ok && b.pull != nil {
		b.pull()
		return
	}
	if fn, ok := a.localPulls[p]; ok && fn != nil {
		fn()
	}
}

func (a *app) syncPtrs() {
	a.syncing = true
	defer func() { a.syncing = false }()
	for _, b := range a.ptrs {
		b.sync()
	}
}

// bump pushes any plain-field mutations into pointer-backed signals and
// notifies dynamic view regions that observe a.rev. Call from handlers,
// a.post, and state-mutating methods (never from inside a view body).
func (a *app) bump() {
	if a.rev == nil || a.holdRefresh(refreshAll) {
		return
	}
	a.saveCarets()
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

func ensurePtr[T comparable](a *app, p *T) *ui.Signal[T] {
	if a.ptrs == nil {
		a.ptrs = make(map[any]ptrBinding)
	}
	if b, ok := a.ptrs[p]; ok {
		return b.sig.(*ui.Signal[T])
	}
	last := *p
	sig := ui.NewSignal(last)
	a.ptrs[p] = ptrBinding{
		sig: sig,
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

// bindPtr returns a stable *ui.Signal[T] bound to p outside a component
// lifecycle (pinned for the app's lifetime). Views should prefer readPtr,
// usePtr, or sliderPtr so bindings are released automatically on unmount.
func bindPtr[T comparable](a *app, p *T) *ui.Signal[T] {
	if a == nil {
		return ui.NewSignal(*p)
	}
	sig := ensurePtr(a, p)
	b := a.ptrs[p]
	b.pinned = true
	a.ptrs[p] = b
	return sig
}

// readPtr returns a stable *ui.Signal[T] bound to p for the lifetime of the
// current reactive component scope. Concurrent holders share one entry via
// reference counting; when the last holder unmounts (and the entry is not
// pinned externally), the entry is removed from a.ptrs and a.textSels.
func readPtr[T comparable](a *app, p *T) *ui.Signal[T] {
	if a == nil {
		return ui.NewSignal(*p)
	}
	sig := ensurePtr(a, p)
	b := a.ptrs[p]
	b.refs++
	a.ptrs[p] = b
	ui.OnCleanup(func() {
		cur, ok := a.ptrs[p]
		if !ok || cur.sig != sig {
			return
		}
		cur.refs--
		if cur.refs <= 0 && !cur.pinned {
			delete(a.ptrs, p)
		} else {
			a.ptrs[p] = cur
		}
	})
	return sig
}

// usePtr binds p to a stable signal on a and mirrors widget writes back
// to *p while the current component is mounted. Non-string controls
// (toggles, segmented controls, sliders, numeric selects) schedule a
// view refresh when user interaction changes *p.
func usePtr[T comparable](a *app, p *T) *ui.Signal[T] {
	sig := readPtr(a, p)
	first := true
	ui.Watch(sig.Get, func(v, _ T) {
		if first {
			first = false
			return
		}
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
		if a != nil {
			if _, isStr := any(v).(string); !isStr {
				a.bumpLater()
			}
		}
	})
	return sig
}

// sliderPtr binds a persistent float64 field to a signal without
// scheduling a whole-page a.bump() on each drag step (which would
// rebuild the page and interrupt the slider drag). Pair with a reactive
// label reading sig.Get().
func sliderPtr(a *app, p *float64) *ui.Signal[float64] {
	sig := readPtr(a, p)
	first := true
	ui.Watch(sig.Get, func(v, _ float64) {
		if first {
			first = false
			return
		}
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
	})
	return sig
}

// scrollState returns a persistent *ui.ScrollState cached by key on a so
// ui.ScrollView preserves its scroll position across ui.Dynamic rebuilds.
func (a *app) scrollState(key string) *ui.ScrollState {
	if a == nil {
		return nil
	}
	if a.scrollStates == nil {
		a.scrollStates = make(map[string]*ui.ScrollState)
	}
	st, ok := a.scrollStates[key]
	if !ok {
		st = ui.NewScrollState()
		a.scrollStates[key] = st
	}
	return st
}

// scrollView returns a ui.ScrollView with Key(key) and TrackScroll bound
// to a persistent *ui.ScrollState on a, preventing jump-to-top on a.bump().
func scrollView(a *app, key string) ui.Element {
	sv := ui.ScrollView()
	if key != "" {
		sv.Key(key)
	}
	if st := a.scrollState(key); st != nil {
		sv.TrackScroll(st)
	}
	return sv
}

// localPtr creates a component-local signal initialized from *p and
// mirrors changes back to *p (for helpers that do not take *app, or
// function-local variables that must not be registered in a.ptrs).
// While mounted, a.pullPtr(p) pulls sig.Peek() into *p synchronously
// inside OnChange handlers; OnCleanup removes the entry on unmount so
// local variables never leak across rebuilds.
func localPtr[T comparable](p *T) *ui.Signal[T] {
	sig := ui.NewSignal(*p)
	ui.Effect(func() {
		*p = sig.Get()
	})
	if a := headerNav.app; a != nil {
		if a.localPulls == nil {
			a.localPulls = make(map[any]func())
		}
		a.localPulls[p] = func() { *p = sig.Peek() }
		ui.OnCleanup(func() {
			delete(a.localPulls, p)
		})
	}
	return sig
}

// watchOpen returns a bool signal initialized to init and calls set
// whenever its value changes.
func watchOpen(init bool, set func(bool)) *ui.Signal[bool] {
	sig := ui.NewSignal(init)
	ui.Watch(sig.Get, func(v, _ bool) {
		set(v)
	})
	return sig
}

// watchClose calls fn whenever sig transitions from true to false.
func watchClose(sig *ui.Signal[bool], fn func()) {
	ui.Watch(sig.Get, func(on, was bool) {
		if was && !on {
			fn()
		}
	})
}

// bindPopoverOpen wires btn's click toggle and dismiss transition to a
// bool signal initialized to init.
func bindPopoverOpen(btn ui.Element, init bool, onToggle func(next bool), onClose func()) *ui.Signal[bool] {
	sig := ui.NewSignal(init)
	btn.OnClick(func() {
		next := !sig.Peek()
		if onToggle != nil {
			onToggle(next)
		}
		sig.Set(next)
	})
	if onClose != nil {
		watchClose(sig, onClose)
	}
	return sig
}

// popoverBool binds btn's popover open state to *open while !disabled.
func popoverBool(btn ui.Element, open *bool, disabled bool) *ui.Signal[bool] {
	return bindPopoverOpen(btn, *open && !disabled, func(next bool) { *open = next }, func() { *open = false })
}

// syncOpenSignal returns a bool signal driven by want() on each a.rev
// bump. When the widget closes the signal (true -> false) while want()
// is still true, onClose runs (if non-nil) and a.bumpLater() is queued.
func (a *app) syncOpenSignal(want func() bool, onClose func()) *ui.Signal[bool] {
	sig := ui.NewSignal(want())
	ui.Watch(func() bool {
		_ = a.rev.Get()
		return want()
	}, func(w, _ bool) {
		if sig.Peek() != w {
			sig.Set(w)
		}
	})
	if onClose != nil {
		watchClose(sig, func() {
			if want() {
				onClose()
				a.bumpLater()
			}
		})
	}
	return sig
}
