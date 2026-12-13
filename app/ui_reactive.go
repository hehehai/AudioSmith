package main

import (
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
	textInputFocused *ui.Signal[bool]
	ptrs             map[any]ptrBinding
	textSels         map[any]savedTextSel
	caretSavers      map[any]*func() savedTextSel
	syncing          bool
	bumpQueued       bool
	lastTimerAt      time.Time
	activeRoute      *ui.Route
	settingsScroll   map[string]*ui.ScrollState
	revealAnchors    map[string]ui.Element
	onPageBuild      func()
	lastTheme        string
	lastScale        float64
	lastRedMot       bool
}

type ptrBinding struct {
	sig  any
	sync func()
	pull func()
}

func (a *app) initUI() {
	if a.rev == nil {
		a.rev = ui.NewSignal(0)
	}
	if a.toastRev == nil {
		a.toastRev = ui.NewSignal(0)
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
// and TextArea before a.rev triggers a ui.Dynamic rebuild.
func (a *app) saveCarets() {
	if a == nil || len(a.caretSavers) == 0 {
		return
	}
	if a.textSels == nil {
		a.textSels = make(map[any]savedTextSel)
	}
	for k, fn := range a.caretSavers {
		if fn != nil && *fn != nil {
			a.textSels[k] = (*fn)()
		}
	}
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
	if a.rev == nil {
		return
	}
	a.saveCarets()
	a.syncPtrs()
	a.rev.Set(a.rev.Peek() + 1)
}

func (a *app) bumpLater() {
	if a.bumpQueued {
		return
	}
	if a.uiCtx == nil {
		a.bump()
		return
	}
	a.bumpQueued = true
	a.uiCtx.Post(func() {
		a.bumpQueued = false
		a.bump()
	})
}

// bindPtr returns a stable *ui.Signal[T] bound to p. Widget writes to the
// signal are mirrored back to *p; callers that mutate *p directly call
// a.bump() to push the new value into the signal.
func bindPtr[T comparable](a *app, p *T) *ui.Signal[T] {
	if a == nil {
		return ui.NewSignal(*p)
	}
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

// mirrorPtr registers an effect inside the current component scope that
// keeps *p updated whenever sig changes from a widget interaction.
func mirrorPtr[T comparable](sig *ui.Signal[T], p *T) {
	ui.Effect(func() {
		*p = sig.Get()
	})
}

// usePtr binds p to a stable signal on a and mirrors widget writes back
// to *p while the current component is mounted. Non-string controls
// (toggles, segmented controls, sliders, numeric selects) schedule a
// view refresh when user interaction changes *p.
func usePtr[T comparable](a *app, p *T) *ui.Signal[T] {
	sig := bindPtr(a, p)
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

// localPtr creates a component-local signal initialized from *p and
// mirrors changes back to *p (for helpers that do not take *app).
func localPtr[T comparable](p *T) *ui.Signal[T] {
	sig := ui.NewSignal(*p)
	ui.Effect(func() {
		*p = sig.Get()
	})
	return sig
}

// uiSize returns the current window width and height without untracked
// reads when called inside a binding, or Peek when called outside.
func uiSize() (float32, float32) {
	sz := ui.Current().Size().Get()
	return sz.Width, sz.Height
}
