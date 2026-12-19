package main

import (
	"fmt"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
)

func TestTakeWaveformBoundedLimit(t *testing.T) {
	var w waveformState
	for i := range waveformLimit + 50 {
		w.putPeaks(fmt.Sprintf("T%03d", i), []float32{float32(i)})
	}
	if len(w.peaks) != waveformLimit || len(w.order) != waveformLimit {
		t.Fatalf("peaks=%d order=%d, want %d", len(w.peaks), len(w.order), waveformLimit)
	}
	if _, ok := w.peaks["T000"]; ok {
		t.Fatal("oldest entry T000 was not evicted")
	}
	// Touch T050 (currently oldest), then add one more -> T050 survives, T051 evicted.
	if _, ok := w.getPeaks("T050"); !ok {
		t.Fatal("T050 should be present before touch")
	}
	w.putPeaks("TNEW", []float32{1})
	if _, ok := w.peaks["T050"]; !ok {
		t.Fatal("touched T050 was evicted")
	}
	if _, ok := w.peaks["T051"]; ok {
		t.Fatal("stale T051 was not evicted")
	}
}

func TestTakeWaveformSelectedFirstCancelsObsolete(t *testing.T) {
	a, _, _ := newTestApp(t)
	var takes []core.Take
	for _, id := range []string{"A", "B", "C"} {
		tk := core.Take{ID: id, File: id + ".wav", Model: kokoro, Text: id}
		writeTestWAV(t, a.takeStore.AudioPath(tk), 24000, 0.1)
		takes = append(takes, tk)
	}

	var queued []func()
	a.postQueue = func(fn func()) { queued = append(queued, fn) }
	defer func() { a.postQueue = nil }()

	// Request A: starts reading immediately, completion queued.
	a.requestPeaks(&takes[0])
	if a.reading == nil || a.reading.id != "A" || a.reading.cancel == nil || len(queued) != 1 {
		t.Fatalf("after A: reading=%+v queued=%d", a.reading, len(queued))
	}

	// Switch rapidly to B then C while A's completion hasn't posted yet:
	// A is cancelled, B is replaced by C without ever starting!
	a.requestPeaks(&takes[1])
	if a.reading.cancel != nil || a.next == nil || a.next.id != "B" || len(queued) != 1 {
		t.Fatalf("after B: reading=%+v next=%+v queued=%d", a.reading, a.next, len(queued))
	}
	a.requestPeaks(&takes[2])
	if a.next == nil || a.next.id != "C" || len(queued) != 1 {
		t.Fatalf("after C: next=%+v queued=%d", a.next, len(queued))
	}

	// Drain A's cancelled completion -> A is NOT cached; C starts automatically!
	first := queued[0]
	queued = nil
	first()
	if _, ok := a.peaks["A"]; ok {
		t.Fatal("cancelled decode A must not be cached")
	}
	if _, ok := a.peaks["B"]; ok {
		t.Fatal("dropped decode B must not be cached")
	}
	if a.reading == nil || a.reading.id != "C" || len(queued) != 1 {
		t.Fatalf("expected C to start after A unwound: reading=%+v queued=%d", a.reading, len(queued))
	}

	// Drain C's completion -> C IS cached!
	second := queued[0]
	queued = nil
	second()
	if p, ok := a.peaks["C"]; !ok || len(p) != peakCount {
		t.Fatalf("expected C cached with %d peaks, got ok=%v len=%d", peakCount, ok, len(p))
	}
}

func TestTakeWaveformLeavePageAndDeleteCancel(t *testing.T) {
	a, _, _ := newTestApp(t)
	tkA := core.Take{ID: "A", File: "A.wav", Model: kokoro, Text: "A"}
	tkB := core.Take{ID: "B", File: "B.wav", Model: kokoro, Text: "B"}
	writeTestWAV(t, a.takeStore.AudioPath(tkA), 24000, 0.1)
	writeTestWAV(t, a.takeStore.AudioPath(tkB), 24000, 0.1)

	var queued []func()
	a.postQueue = func(fn func()) { queued = append(queued, fn) }
	defer func() { a.postQueue = nil }()

	a.requestPeaks(&tkA)
	a.requestPeaks(&tkB)
	a.leavePage()
	if a.next != nil || (a.reading != nil && a.reading.cancel != nil) {
		t.Fatalf("leavePage did not cancel active/pending decodes: reading=%+v next=%+v", a.reading, a.next)
	}
	for _, fn := range queued {
		fn()
	}
	if len(a.peaks) != 0 {
		t.Fatalf("cancelled decodes populated cache: %v", a.peaks)
	}

	// Deleting a take cancels its in-flight decode and removes cached peaks.
	queued = nil
	a.putPeaks("B", []float32{0.5})
	a.requestPeaks(&tkA)
	a.takeDeleted("A")
	a.takeDeleted("B")
	for _, fn := range queued {
		fn()
	}
	if _, ok := a.peaks["A"]; ok {
		t.Fatal("deleted take A cached after cancellation")
	}
	if _, ok := a.peaks["B"]; ok {
		t.Fatal("deleted take B remained in cache")
	}
}
