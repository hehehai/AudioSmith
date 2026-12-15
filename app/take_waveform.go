package main

import (
	"context"
	"slices"

	"github.com/hehehai/AudioSmith/internal/core"
)

// The Studio and Assets each show one selected take. Keep a small hot set
// (80 KiB of samples) over the persistent disk cache, with no goroutine or
// unbounded work queue per selection. All state belongs to the UI thread.
const waveformLimit = 128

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
	if i := slices.Index(w.order, id); i >= 0 {
		w.order = slices.Delete(w.order, i, i+1)
	} else if len(w.order) == waveformLimit {
		delete(w.peaks, w.order[0])
		w.order = slices.Delete(w.order, 0, 1)
	}
	w.order = append(w.order, id)
	w.peaks[id] = p
}

func (w *waveformState) stopPeaks() {
	w.next = nil
	if r := w.reading; r != nil && r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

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

func (a *app) requestPeaks(t *core.Take) {
	id := t.ID
	if r := a.reading; r != nil && r.id == id && r.cancel != nil {
		return
	}
	if a.next != nil && a.next.id == id {
		return
	}
	a.stopPeaks()
	if p, ok := a.peaks[id]; ok {
		if a.order[len(a.order)-1] != id {
			a.remember(id, p)
		}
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
					p = []float32{}
				} // unavailable audio: a flat line
				a.remember(r.id, p)
			}
			a.readNextPeaks()
		})
	})
}
