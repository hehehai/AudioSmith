package main

import (
	"strconv"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
)

func TestWaveformBounded(t *testing.T) {
	a := &app{}
	a.peaks = make(map[string][]float32)
	for i := range waveformLimit {
		a.remember(strconv.Itoa(i), []float32{1})
	}
	a.requestPeaks(&core.Take{ID: "0"})
	a.remember("next", []float32{1})
	if len(a.peaks) != waveformLimit || a.peaks["0"] == nil || a.peaks["1"] != nil {
		t.Fatal("hot entry evicted or too many waveforms")
	}
	for i := range 10000 {
		a.remember(strconv.Itoa(i), []float32{1})
	}
	if len(a.peaks) != waveformLimit || len(a.order) != waveformLimit {
		t.Fatal("unbounded peaks")
	}
}

func TestWaveformLatestRequest(t *testing.T) {
	a, _, _ := newTestApp(t)
	var posts []func()
	a.postQueue = func(fn func()) { posts = append(posts, fn) }
	defer func() { a.postQueue = nil }()
	// Hold completions while the user changes selection many times.
	for i := range 1000 {
		a.requestPeaks(&core.Take{ID: strconv.Itoa(i), File: "missing.wav"})
	}
	if len(posts) != 1 || a.next == nil || a.next.id != "999" {
		t.Fatal("pending work should collapse to the last request")
	}
	posts[0]()
	if len(posts) != 2 || len(a.peaks) != 0 {
		t.Fatal("old result published")
	}
	posts[1]()
	if len(a.peaks) != 1 || a.peaks["999"] == nil {
		t.Fatal("wanted only newest waveform")
	}
	a.requestPeaks(&core.Take{ID: "gone", File: "gone.wav"})
	a.dropPeaks("gone")
	posts[2]()
	if _, ok := a.peaks["gone"]; ok {
		t.Fatal("completion resurrected deleted waveform")
	}
}
