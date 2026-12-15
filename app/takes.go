package main

// The take library as the UI sees it: a snapshot of the library's takes,
// kept current by the services' bus events (never re-read on the main
// thread), their waveforms (peaks computed in the background and cached
// on disk) and the streaming player.

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hehehai/AudioSmith/internal/audio"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store"
)

// peakCount is how many peaks a waveform draws.
const peakCount = 160

// takesState is the take library's view state.
type takesState struct {
	lib *library
	// takeStore is the store's take repository, for its pure AudioDir and
	// AudioPath (the Engine page shows the directory).
	takeStore    store.Takes
	takePages    takePages
	takes        []core.Take          // newest page
	peaks        map[string][]float32 // waveform by take id; empty when there is none
	peaksPending map[string]bool      // waveforms being computed
	pl           audio.Player
	lastClipID   string          // the Studio's "Latest take"
	awaitTake    string          // id of the take the Studio's job makes; "" when none
	checkOpen    map[string]bool // takes whose Check audio findings show
	checking     map[string]bool // takes being checked
	history      historyView
	scripts      scriptSearch
}

// openTakes connects the take pages to the library: it subscribes to take
// events (once, here) and loads the first snapshot and the Studio's draft.
func (a *app) openTakes(lib *library) {
	a.lib = lib
	// Renders run each chunk through the engine's tts.synthesize, on the
	// supervisor connectEngine makes (asked as each render starts).
	host := a.eng
	executor := func(method string) jobs.Executor {
		if host == nil || host.sup == nil {
			return nil
		}
		return engine.Executor(host.sup, proto.RoleGPU, method, engine.ExecutorOptions{AuxPaths: lib.auxSnapshots})
	}
	lib.useEngineFor(executor)
	lib.useEngine(func() jobs.Executor { return executor(proto.MethodTTSSynthesize) })
	a.takeStore = lib.store.Takes()
	a.peaks = map[string][]float32{}
	a.peaksPending = map[string]bool{}
	a.checkOpen, a.checking = map[string]bool{}, map[string]bool{}
	lib.bus.Subscribe(func(ev core.Event) {
		// On the publisher's goroutine: hand the event to the main thread.
		switch ev := ev.(type) {
		case core.TakeCreated:
			a.post(func() { a.takeCreated(ev.Take) })
		case core.TakeUpdated:
			a.post(func() { a.applyTake(ev.Take, false) })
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
	if c := cmp.Compare(y.CreatedAt.UnixMilli(), x.CreatedAt.UnixMilli()); c != 0 {
		return c
	}
	return cmp.Compare(y.ID, x.ID)
}

func sortTakes(takes []core.Take) { slices.SortStableFunc(takes, compareTakes) }

func insertTake(takes []core.Take, t core.Take) []core.Take {
	i, _ := slices.BinarySearchFunc(takes, t, compareTakes)
	return slices.Insert(takes, i, t)
}

// putTake merges a created take into the newest page.
func (a *app) putTake(t core.Take) { a.applyTake(t, true) }

func (a *app) applyTake(t core.Take, created bool) {
	defer a.bump()
	a.invalidateTakes()
	p := &a.takePages
	if t.ID == a.history.selected {
		p.detail = t
	}
	if t.ID == a.lastClipID {
		p.latest = t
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
	if a.lastClipID == "" && created {
		a.lastClipID, p.latest = t.ID, t
	}
	// An older update is not a new row. Only touch this page if it
	// actually falls into its date range.
	if a.paged() && len(a.takes) >= takePageSize && compareTakes(t, a.takes[takePageSize-1]) > 0 {
		return
	}
	if a.lib != nil && len(a.takes) >= takePageSize {
		last := a.takes[len(a.takes)-1]
		if last.ID == a.lastClipID {
			p.latest = last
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
	for i := range a.takes {
		if a.takes[i].ID == id {
			a.scripts.forget(a.takes[i].Text)
			a.takes = slices.Delete(slices.Clone(a.takes), i, i+1)
			if len(a.takes) < a.takePages.total {
				a.loadTakes()
			}
			break
		}
	}
	if a.pl.Current() == id {
		a.pl.Stop()
	}
	delete(a.peaks, id)
	if a.lastClipID == id {
		a.lastClipID = ""
	}
	peaks := a.lib.peaks
	a.background(func() { peaks.Remove(id) })
}

func (a *app) findTake(id string) *core.Take {
	if id == "" {
		return nil
	}
	for _, rows := range [][]core.Take{a.takes, a.takePages.assets.rows, a.takePages.studio.rows, a.takePages.palette.rows} {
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
	a.putTake(t)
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
}

func (a *app) play(t *core.Take) {
	if err := a.pl.Toggle(t.ID, a.takeStore.AudioPath(*t)); err != nil {
		a.toastWarn(i18n.T("Could not play: %v", err))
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

// requestPeaks computes a take's waveform in the background, once at a
// time per take; the view draws a placeholder until it arrives.
func (a *app) requestPeaks(t *core.Take) {
	id := t.ID
	if a.peaksPending[id] {
		return
	}
	a.peaksPending[id] = true
	lib, path := a.lib, a.takeStore.AudioPath(*t)
	a.background(func() {
		lib.peakSlots <- struct{}{}
		p, err := lib.peaks.Get(id, path)
		<-lib.peakSlots
		if err != nil {
			p = []float32{} // drawn as a flat line
		}
		a.post(func() {
			delete(a.peaksPending, id)
			if a.findTake(id) != nil {
				a.peaks[id] = p
			}
		})
	})
}

// Assets and ⌘K share lower-case scripts on demand. The raw text is the
// key, so replacing a script under the same ID never reuses the old text.
type scriptSearch struct {
	words map[string]string
	bytes int
}

func (s *scriptSearch) forget(text string) {
	s.bytes -= len(s.words[text])
	delete(s.words, text)
}

// Search short ASCII queries by locating a letter in either case, then
// checking only those windows. Bound the window to keep the scan linear
// even for repetitive text. Other queries share the bounded cache below.
func (s *scriptSearch) matcher(q string) func(string) bool {
	q = strings.ToLower(q)
	upper := strings.ToUpper(q)
	// Uncased queries (e.g. Chinese) can search the original bytes, except
	// that ToLower also maps ẞ to ß and malformed UTF-8 to the replacement rune.
	if upper == q && !strings.ContainsAny(q, "ß\uFFFD") {
		return func(text string) bool { return strings.Contains(text, q) }
	}
	if len(q) <= 64 && len(q) == utf8.RuneCountInString(q) {
		// Prefer a less frequent English letter as the anchor.
		at := strings.IndexAny(q, "bcdfgjklmpquvwxyz")
		if at < 0 {
			at = 0
		}
		lo, hi := q[at], upper[at]
		hasI, hasK := strings.Contains(q, "i"), strings.Contains(q, "k")
		return func(text string) bool {
			if scriptContains(text, q, at, lo) || hi != lo && scriptContains(text, q, at, hi) {
				return true
			}
			// These are the only non-ASCII runes that lower into ASCII.
			if hasI && strings.Contains(text, "İ") || hasK && strings.Contains(text, "K") {
				return s.containsLower(text, q)
			}
			return false
		}
	}
	return func(text string) bool { return s.containsLower(text, q) }
}

func scriptContains(text, q string, at int, anchor byte) bool {
	for len(text) >= len(q) {
		windows := len(text) - len(q) + 1
		i := strings.IndexByte(text[at:at+windows], anchor)
		if i < 0 {
			return false
		}
		// At equal byte lengths, only ASCII can fold to an ASCII query.
		if strings.EqualFold(text[i:i+len(q)], q) {
			return true
		}
		text = text[i+1:]
	}
	return false
}

func (s *scriptSearch) containsLower(text, q string) bool {
	v, ok := s.words[text]
	if !ok {
		v = strings.ToLower(text)
		if s.bytes+len(v) <= 16<<20 && len(s.words) < 65536 {
			if s.words == nil {
				s.words = make(map[string]string)
			}
			s.words[text] = v
			s.bytes += len(v)
		}
	}
	return strings.Contains(v, q)
}

// sentenceEnd is the byte index of the mark that ends s's first sentence
// ("." "!" "?" before a space or the end; "。" "！" "？" "；" anywhere), or
// -1.
func sentenceEnd(s string) int {
	for i, r := range s {
		switch r {
		case '。', '！', '？', '；':
			return i
		case '.', '!', '?', ';':
			if rest := s[i+1:]; rest == "" || rest[0] == ' ' {
				return i
			}
		}
	}
	return -1
}

// exportName is the name a take's file is exported under: its script's
// first words (without markup) up to its first sentence's end, at most 40
// characters; "AudioSmith.wav" for an empty one.
func exportName(t *core.Take) string {
	words := strings.Fields(markupRE.ReplaceAllString(t.Text, " "))
	if len(words) > 6 {
		words = words[:6]
	}
	base := strings.Join(words, " ")
	if i := sentenceEnd(base); i > 0 {
		base = base[:i] // a script without spaces (Chinese) is one "word"
	}
	base = strings.TrimSpace(strings.TrimRight(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, base), ",，、:：-– "))
	if len([]rune(base)) > 40 {
		base = strings.TrimSpace(string([]rune(base)[:40]))
	}
	if base == "" {
		base = "AudioSmith"
	}
	return base + ".wav"
}
