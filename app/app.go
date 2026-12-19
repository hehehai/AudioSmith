package main

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/oplog"
)

// app is AudioSmith's UI state: the view state of every page, and handles
// to the domain (store, engine). Every field is read and written on the
// main thread: work on other goroutines reaches it through post.
//
// Each area keeps its fields in a struct of its own, embedded here, in the
// file of its area (docs/architecture.md §1):
//
//	shellState   shell.go      window chrome, navigation, settings, models, jobs
//	studioState  studio.go     the TTS form
//	takesState   takes.go      the library (domain), take snapshot, player, peaks
//	engineLink   enginelink.go engines and the Studio's current job
//	voicesState  voices.go     voice library, clone flow, design, gallery
//
// Add fields to your area's struct, not here.
type app struct {
	uiSync
	liveState                 // live.go: what changes while work runs
	lists        pageLists    // the tool pages' lists (ui_kit_tool.go)
	palMemo      paletteMemo  // ⌘K's projects and takes found (palette.go)
	modelsKind   int          // the Models page's tab (modelKinds)
	win          *mygo.Window // nil in tests
	toasts       []string     // shown by the next build of the view
	actionToasts []ui.Toast   // toasts with an action (Undo), shown by the next build
	// postQueue replaces the window's queue in tests that run real
	// goroutines (scheduler, supervisor): they pump it on the test's
	// goroutine. nil: post runs fn at once (other tests).
	postQueue func(func())
	// clock is the time the running jobs' clocks count from; nil:
	// time.Now. Tests set the Tester's (virtual) clock so a clock's
	// builds follow Advance alone.
	clock func() time.Time

	shellState
	studioState
	takesState
	engineLink
	voicesState // voices.go (thread V): voice library, design, gallery
	// M2 (thread #17): transcribe*.go, dictation*.go, permissions.go.
	transcribeState
	dictationState
	llmState
	longformState // M3 (thread #18): longform.go — Stories, Audiobook, Projects
	dubState      // M4 (thread #19): dub*.go, batch*.go, timeline.go
	// M5 (thread #20): api*.go (Local API, MCP), integrations*.go, tools*.go.
	apiState
	toolsState
	wfState     // M6 (thread #21): workflow*.go — WorkflowStudio
	watermarkUI // watermark_app.go (thread #14): Settings → Privacy, Tools → Watermark
	// M6b (thread #23): calls*.go, twilio*.go — AI phone calls.
	callsState
	exportState                       // export_dialog.go (thread #31): the Export audio dialog
	modelPickerState                  // model_picker.go (thread #42): the creation pages' model picker
	removedState                      // models_removed.go (thread #43): removed models, their clean-up
	voicePickers     voicePickerState // voice_picker.go (thread #60): the voice pickers' previews
	familyState                       // family_app.go (thread #72): the ActNow family directory
	familyCoord                       // family_coord.go (thread #73): shortcuts and memory with the family
	familyKeys                        // family_keys.go (thread #74): API keys shared with the family
	familyReuse                       // family_reuse.go (thread #75): reusing other apps' models, licences
	familyShared                      // family_shared.go (thread #76): the shared settings, moving the models
	homeState                         // home_view.go (0.5 F1): the Home page
	toolPagesState                    // tool_pages.go (0.5 F1): Dictation, Developers
	isolateState                      // isolate.go (0.5 F2): the Voice isolator
	samplesState                      // samples_copy.go (0.5 F6): opening the samples
	introState                        // intro.go (0.5 F6): the features' 「介绍」 dialogs
	charactersState                   // voicevox_app.go (thread #171): VOICEVOX / AivisSpeech
	musicState                        // music.go: Music generation (/music)
	alignState                        // align.go: Forced alignment workbench (/align)
}

func newApp(eng *engineHost, lib *library) *app {
	a := &app{
		shellState:  newShellState(),
		studioState: newStudioState(lib.settings.Get()),
	}
	a.initUI()
	a.engineLink.eng = eng
	a.openShell(lib)
	a.openTakes(lib)
	a.openVoices(lib) // voices.go (thread V)
	// M2 (thread #17).
	a.openTranscripts(lib) // transcribe.go
	a.openLLM()            // transcribe_llm.go
	a.openDictation()      // dictation.go
	a.openLongform(lib)    // M3: longform.go (thread #18)
	a.openDubs(lib)        // M4: dub.go (thread #19)
	a.openIsolations(lib)  // 0.5 F2: isolate.go
	a.openCharacters(lib)  // voicevox_app.go (thread #171)
	a.openMusic(lib)       // music.go: /music
	a.openAlign(lib)       // align.go: /align
	a.openTools(lib)       // M5: tools.go (thread #20)
	a.openWorkflows(lib)   // M6: workflow.go (thread #21)
	a.openWatermark(lib)   // watermark_app.go (thread #14)
	a.openCalls(lib)       // M6b: calls.go (thread #23)
	return a
}

// requestRedraw is for notifications with no UI state mutation. Concurrent
// probes must enqueue the redraw itself, not reset post's main-thread-only
// live flags on their caller (notably in a windowless Tester).
func (a *app) requestRedraw() {
	if c := a.postCtx.Load(); c != nil {
		c.Post(func() { a.queueRefresh(refreshAll) })
	}
}

// postBackground runs fn on the main UI thread when called from an
// asynchronous background goroutine (such as the HTTP/MCP server). Unlike
// post, in a windowless ui.Tester with no custom postQueue it enqueues onto
// the Tester's thread-safe Context.Post queue rather than running inline on
// the background goroutine.
func (a *app) postBackground(fn func()) {
	run := func() { a.posted(fn) }
	if a.win == nil {
		if a.postQueue != nil {
			a.postQueue(run)
		} else if c := a.postCtx.Load(); c != nil {
			c.Post(run)
		} else {
			run()
		}
	} else if c := a.postCtx.Load(); c != nil {
		c.Post(run)
	} else {
		a.win.Update(run)
	}
}

// post runs fn on the main thread; a windowless tester runs it inline.
// Context.Post batches mutations without Window.Update's unconditional
// frame request. Until the first view, only the window can reach the UI.
func (a *app) post(fn func()) {
	run := func() { a.posted(fn) }
	if a.win == nil {
		if a.postQueue != nil {
			a.postQueue(run)
		} else {
			run()
		}
	} else if c := a.postCtx.Load(); c != nil {
		c.Post(run)
	} else {
		a.win.Update(run)
	}
}

// async runs fn on a goroutine; in tests (no window) at once, so that
// views see its results without waiting.
func (a *app) async(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	go func() {
		defer recoverLog("background work") // quit.go: a panic is logged, not a crash
		fn()
	}()
}

// background runs fn on a goroutine; in tests (no window) it runs fn at
// once, so views see its results without waiting.
func (a *app) background(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	go func() {
		defer recoverLog("background work") // quit.go: a panic is logged, not a crash
		fn()
	}()
}

func (a *app) bumpToast() {
	if a.toastRev == nil || a.refresh.paused {
		return
	}
	if a.uiCtx != nil {
		a.uiCtx.Post(a.flushToasts)
		return
	}
	a.flushToasts()
}

func (a *app) flushToasts() {
	if !a.refresh.paused && (len(a.toasts) != 0 || len(a.actionToasts) != 0) {
		a.toastRev.Set(a.toastRev.Peek() + 1)
	}
}

// MyGo shows just the last toast. Don't queue an unbounded backlog of
// messages or closures while hidden. As in AddToast, replacing a toast
// of a different ID closes it (e.g. finalizes a deletion after Undo).
func (a *app) replaceHiddenToast(id string) {
	if !a.refresh.paused {
		return
	}
	previous := a.actionToasts
	a.toasts, a.actionToasts = nil, nil
	for _, t := range previous {
		if t.OnClose != nil && (id == "" || t.ID != id) {
			t.OnClose()
		}
	}
}

// toast shows msg (already translated) as a toast, and logs it.
func (a *app) toast(msg string) {
	oplog.Info("toast", "text", oplog.Msg(msg))
	a.replaceHiddenToast(msg)
	a.toasts = append(a.toasts, msg)
	a.bumpToast()
}

// toastAction shows a toast with an action, as Undo after a delete, and
// logs it.
func (a *app) toastAction(t ui.Toast) {
	oplog.Info("toast", "text", oplog.Msg(t.Title), "action", t.Action)
	a.replaceHiddenToast(t.ID)
	a.actionToasts = append(a.actionToasts, t)
	a.bumpToast()
}

// toastWarn shows msg as a toast and logs it as a warning: an error the
// user sees (#108).
func (a *app) toastWarn(msg string) {
	oplog.Warn("toast", "text", oplog.Msg(msg))
	a.replaceHiddenToast(msg)
	a.toasts = append(a.toasts, msg)
	a.bumpToast()
}

// quit releases what the app holds; it runs in App.OnQuit.
// The main thread's own parts go first; quitSteps (quit.go) then closes
// the Local API, calls, the family, the engines (unless OnWillQuit did),
// the notifications and the logs, bounded, off the main thread.
func (a *app) quit() {
	a.flushLongform() // longform_compile.go: a large document's pending draft
	a.pl.Stop()
	a.closeDictation() // M2: dictation.go
	a.closeDubs()      // M4: dub.go
	a.closeUpdates()   // updates.go
	a.closeFeedback()  // feedback.go: the outbox stays
	// family_coord.go: OnWillQuit did it already; for quits without it.
	a.quitFamilyRuntime()
	a.quitSteps()
}
