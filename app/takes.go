package main

// The take library as the UI sees it: a bounded hot snapshot of the newest
// takes, kept current by bus events, with independent cancelable paging
// (take_pages.go), bounded cancelable waveforms (take_waveform.go), and the
// streaming player.

import (
	"cmp"
	"context"
	"slices"

	"github.com/hehehai/AudioSmith/internal/audio"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store"
)

// takesState is the take library's view state.
type takesState struct {
	lib *library
	// takeStore is the store's take repository, for its pure AudioDir and
	// AudioPath (the Engine page shows the directory).
	takeStore store.Takes
	takePages takePages
	takes     []core.Take // newest page (bounded to takePageSize when paged)
	waveformState
	pl         audio.Player
	lastClipID string          // the Studio's "Latest take"
	awaitTake  string          // id of the take the Studio's job makes; "" when none
	checkOpen  map[string]bool // takes whose Check audio findings show
	checking   map[string]bool // takes being checked
	history    historyView
	scripts    scriptSearch
}

// openTakes connects the take pages to the library: it subscribes to take
// events (once, here) and loads the first snapshot and the Studio's draft.
func (a *app) openTakes(lib *library) {
	a.lib = lib
	// Renders run each chunk through the engine's tts.synthesize, on the
	// supervisor connectEngine makes (asked as each render starts).
	host := a.eng
	lib.useEngine(func() jobs.Executor {
		if host == nil || host.sup == nil {
			return nil
		}
		return engine.Executor(host.sup, proto.RoleGPU, proto.MethodTTSSynthesize, engine.ExecutorOptions{AuxPaths: lib.auxSnapshots})
	})
	lib.useEngineFor(func(method string) jobs.Executor {
		if host == nil || host.sup == nil {
			return nil
		}
		return engine.Executor(host.sup, proto.RoleGPU, method, engine.ExecutorOptions{AuxPaths: lib.auxSnapshots})
	})
	lib.useMusicUnloadGPU(host)
	a.takeStore = lib.store.Takes()
	a.pl.SetOnEnd(func() { a.postFromAudio(a.onPlaybackEnd) })
	a.peaks = map[string][]float32{}
	a.checkOpen, a.checking = map[string]bool{}, map[string]bool{}
	lib.bus.Subscribe(func(ev core.Event) {
		// On the publisher's goroutine: hand the event to the main thread.
		switch ev := ev.(type) {
		case core.TakeCreated:
			a.post(func() { a.takeCreated(ev.Take) })
		case core.TakeUpdated:
			a.post(func() { a.putTakeEvent(ev.Take, false) })
		case core.TakeDeleted:
			a.post(func() { a.takeDeleted(ev.ID) })
		}
	}, "take.")
	a.homeFollow(lib.bus) // home_recent.go
	a.followRenders()
	a.loadTakes()
	a.restoreStudioDraft()
}

func compareTakes(x, y core.Take) int {
	if c := y.CreatedAt.Compare(x.CreatedAt); c != 0 {
		return c
	}
	return cmp.Compare(y.ID, x.ID)
}

func sortTakes(takes []core.Take) {
	slices.SortStableFunc(takes, compareTakes)
}

func insertTake(takes []core.Take, t core.Take) []core.Take {
	i, _ := slices.BinarySearchFunc(takes, t, compareTakes)
	return slices.Insert(takes, i, t)
}

// putTake adds or replaces a take in the snapshot.
func (a *app) putTake(t core.Take) { a.putTakeEvent(t, true) }

func (a *app) putTakeEvent(t core.Take, created bool) {
	defer a.bump()
	a.invalidateTakes()
	p := &a.takePages
	if t.ID == a.history.selected {
		p.detail = t
	}
	if t.ID == a.lastClipID {
		p.latest = t
	}
	if t.ID == a.musicLastID {
		p.musicLatest = t
	}
	if t.ID == a.alTakeID {
		p.align = t
	}
	for i := range a.takes {
		old := &a.takes[i]
		if old.ID != t.ID {
			continue
		}
		a.scripts.forget(old.Text)
		moved := !t.CreatedAt.Equal(old.CreatedAt)
		*old = t
		if moved {
			sortTakes(a.takes)
			if a.paged() {
				a.loadTakes()
			}
		}
		return
	}
	if created {
		p.total++
	}
	if a.lastClipID == "" && created && t.Origin != core.TakeMusic && t.Music == nil {
		a.lastClipID, p.latest = t.ID, t
	}
	// An older update is not a new row. Only touch the hot page if it falls
	// into its time range.
	if a.paged() && len(a.takes) >= takePageSize && compareTakes(t, a.takes[takePageSize-1]) > 0 {
		return
	}
	if a.paged() && len(a.takes) >= takePageSize {
		last := a.takes[len(a.takes)-1]
		if last.ID == a.lastClipID {
			p.latest = last
		}
		if last.ID == a.musicLastID {
			p.musicLatest = last
		}
		if last.ID == a.history.selected {
			p.detail = last
		}
		if last.ID == a.alTakeID {
			p.align = last
		}
		a.scripts.forget(last.Text)
		a.takes = a.takes[:takePageSize-1]
	}
	a.takes = insertTake(slices.Clip(a.takes), t)
}

// takeDeleted drops a take from the snapshot and its cached waveform.
func (a *app) takeDeleted(id string) {
	a.invalidateTakes()
	a.takePages.total = max(0, a.takePages.total-1)
	if id == a.history.selected {
		a.history.selected = ""
		a.takePages.detail = core.Take{}
	}
	if id == a.takePages.latest.ID {
		a.takePages.latest = core.Take{}
	}
	if id == a.takePages.musicLatest.ID {
		a.takePages.musicLatest = core.Take{}
	}
	if id == a.takePages.align.ID {
		a.takePages.align = core.Take{}
	}
	for i := range a.takes {
		if a.takes[i].ID == id {
			a.scripts.forget(a.takes[i].Text)
			a.takes = slices.Delete(slices.Clone(a.takes), i, i+1)
			if len(a.takes) < a.takePages.total && len(a.takes) < takePageSize {
				a.loadTakes()
			}
			break
		}
	}
	if a.pl.Current() == id {
		a.pl.Stop()
	}
	a.releasePreview()
	a.dropPeaks(id)
	delete(a.checkOpen, id)
	delete(a.checking, id)
	if a.lastClipID == id {
		a.lastClipID = ""
	}
	if a.musicLastID == id {
		a.musicLastID = ""
	}
	if a.lib != nil {
		peaks := a.lib.peaks
		a.background(func() { peaks.Remove(id) })
	}
}

func (a *app) findTake(id string) *core.Take {
	if id == "" {
		return nil
	}
	for _, rows := range [][]core.Take{
		a.takes,
		a.takePages.assets.rows,
		a.takePages.studio.rows,
		a.takePages.palette.rows,
		a.takePages.music.rows,
	} {
		for i := range rows {
			if rows[i].ID == id {
				return &rows[i]
			}
		}
	}
	if id == a.history.selected && id == a.takePages.detail.ID {
		return &a.takePages.detail
	}
	if id == a.lastClipID && id == a.takePages.latest.ID {
		return &a.takePages.latest
	}
	if id == a.musicLastID && id == a.takePages.musicLatest.ID {
		return &a.takePages.musicLatest
	}
	if id == a.alTakeID && id == a.takePages.align.ID {
		return &a.takePages.align
	}
	return nil
}

func (a *app) lastClip() *core.Take {
	if a.lastClipID == "" {
		return nil
	}
	return a.findTake(a.lastClipID)
}

// takeCreated adds a saved take to the snapshot. The take the Studio
// waits for (its last Generate) also becomes the latest take, and plays
// when autoplay is on.
func (a *app) takeCreated(t core.Take) {
	a.putTakeEvent(t, true)
	if t.ID != a.awaitTake {
		return
	}
	a.awaitTake = ""
	a.lastClipID, a.takePages.latest = t.ID, t
	a.renderTake, a.renderChunk, a.renderChunks = "", 0, 0
	if a.preview != nil && a.previewID == t.ID {
		a.preview.Finish()
	}
	// A preview already playing goes on; the file plays next time.
	if a.autoplay && !a.previewStarted() {
		if err := a.pl.Toggle(t.ID, a.takeStore.AudioPath(t)); err != nil {
			a.toastWarn(i18n.T("Could not play: %v", err))
		}
	}
	a.releasePreview()
}

func (a *app) play(t *core.Take) {
	if err := a.pl.Toggle(t.ID, a.takeStore.AudioPath(*t)); err != nil {
		a.toastWarn(i18n.T("Could not play: %v", err))
	}
	a.releasePreview()
}

// postFromAudio dispatches fn from an audio OnEnd goroutine onto the UI
// thread. In windowless tests it uses the Tester context or postQueue
// instead of running inline on the audio goroutine.
func (a *app) postFromAudio(fn func()) {
	if a.win == nil && a.postQueue == nil {
		if c := a.postCtx.Load(); c != nil {
			c.Post(func() { a.posted(fn) })
		}
		return
	}
	a.post(fn)
}

// onPlaybackEnd resets natural-EOF player state on the UI thread; a.post
// queues a view refresh (deferred while hidden, so hidden windows do 0 rebuilds).
func (a *app) onPlaybackEnd() {
	a.pl.FinishEnded()
	a.releasePreview()
	if a.voicePickers.previewID != "" && !a.pl.Playing(a.voicePickers.previewID) {
		a.voicePickers.previewKey, a.voicePickers.previewID = "", ""
	}
}

// deleteClip deletes a take in the background; TakeDeleted updates the views.
func (a *app) deleteClip(t *core.Take) {
	id := t.ID
	if a.pl.Current() == id {
		a.pl.Stop()
	}
	svc := a.lib.svc.Takes
	a.background(func() {
		if err := svc.Delete(context.Background(), id); err != nil {
			a.post(func() { a.toastWarn(i18n.T("Could not delete: %v", err)) })
		}
	})
}
