package main

import (
	"context"
	"slices"

	"github.com/hehehai/AudioSmith/internal/core"
)

// waveformLimit bounds hot take waveforms kept in memory (128 × 160 × 4 B ≈
// 80 KiB) over the persistent disk PeakCache. Only one decode runs at a time
// (selected-first), with at most one newest pending replacement so rapid
// scrolling or take switching never builds up a background decode backlog.
// All fields belong to the UI thread.
const (
	waveformLimit = 128
	peaksCacheMax = waveformLimit
)

type waveformState struct {
	peaks   map[string][]float32
	order   []string // oldest first
	reading *peakRead
	next    *peakRead
}

type peakRead struct {
	id, path string
	cancel   context.CancelFunc
}

func (w *waveformState) remember(id string, p []float32) {
	if w.peaks == nil {
		w.peaks = map[string][]float32{}
	}
	if i := slices.Index(w.order, id); i >= 0 {
		w.order = slices.Delete(w.order, i, i+1)
	} else if len(w.order) >= waveformLimit {
		delete(w.peaks, w.order[0])
		w.order = slices.Delete(w.order, 0, 1)
	}
	w.order = append(w.order, id)
	w.peaks[id] = p
}

// getPeaks looks up a take's cached waveform peaks and refreshes its recency.
func (w *waveformState) getPeaks(id string) ([]float32, bool) {
	p, ok := w.peaks[id]
	if ok && (len(w.order) == 0 || w.order[len(w.order)-1] != id) {
		w.remember(id, p)
	}
	return p, ok
}

// putPeaks stores a take's waveform peaks under the bounded hot cache limit.
func (w *waveformState) putPeaks(id string, p []float32) { w.remember(id, p) }

// stopPeaks cancels any active decode and discards any queued replacement.
func (w *waveformState) stopPeaks() {
	w.next = nil
	if r := w.reading; r != nil && r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

// dropPeaks cancels any active or pending decode for id and evicts it from RAM.
func (w *waveformState) dropPeaks(id string) {
	if w.next != nil && w.next.id == id {
		w.next = nil
	}
	if r := w.reading; r != nil && r.id == id && r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	delete(w.peaks, id)
	if i := slices.Index(w.order, id); i >= 0 {
		w.order = slices.Delete(w.order, i, i+1)
	}
}

func (w *waveformState) deletePeaks(id string) { w.dropPeaks(id) }

func (a *app) requestPeaks(t *core.Take) {
	if t == nil {
		return
	}
	id := t.ID
	if r := a.reading; r != nil && r.id == id && r.cancel != nil {
		return
	}
	if a.next != nil && a.next.id == id {
		return
	}
	a.stopPeaks()
	if p, ok := a.peaks[id]; ok {
		if len(a.order) == 0 || a.order[len(a.order)-1] != id {
			a.remember(id, p)
		}
		return
	}
	if a.lib == nil || a.takeStore == nil {
		return
	}
	a.next = &peakRead{id: id, path: a.takeStore.AudioPath(*t)}
	a.readNextPeaks()
}

func (a *app) readNextPeaks() {
	if a.reading != nil || a.next == nil {
		return
	}
	r, cache := a.next, a.lib.peaks
	a.reading, a.next = r, nil
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	a.background(func() {
		defer cancel()
		p, err := cache.GetContext(ctx, r.id, r.path)
		a.post(func() {
			if a.reading != r {
				return
			}
			a.reading = nil
			if r.cancel != nil {
				if err != nil {
					p = []float32{} // unavailable audio: a flat line
				}
				a.remember(r.id, p)
			}
			a.readNextPeaks()
		})
	})
}
