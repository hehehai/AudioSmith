package loudness

import (
	"math"
	"runtime"
	"slices"
	"testing"

	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
)

// TestMeasureChunked: Measure feeds the meter in chunks (code review
// 11-02) and gets what one whole write gets, allocating a small part of
// the buffer instead of several times it.
func TestMeasureChunked(t *testing.T) {
	b := dsp.Buffer{Rate: 48000, Channels: 2, Samples: make([]float32, 2*48000*60)}
	for i := range b.Samples {
		b.Samples[i] = float32(0.3 * math.Sin(float64(i/2)*0.07) * (1 + 0.5*math.Sin(float64(i)*1e-5)))
	}
	whole := NewMeter(b.Rate, b.Channels, Options{})
	whole.Write(b.Samples)
	want := whole.Stats()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	got := Measure(b)
	runtime.ReadMemStats(&after)
	if got != want {
		t.Errorf("chunked %+v, whole %+v", got, want)
	}
	if alloc, size := after.TotalAlloc-before.TotalAlloc, uint64(len(b.Samples)*4); alloc > size/2 {
		t.Errorf("allocated %d MB for %d MB of samples", alloc>>20, size>>20)
	}
}

// Compare every sample across block boundaries, including the lookahead
// tail and spikes on either side of the boundary. The input must stay intact.
func TestNormalizeChunked(t *testing.T) {
	for _, ch := range []int{1, 2} {
		b := dsptest.Noise(48000, ch, -36, 1.13, 42)
		for _, frame := range []int{16383, 16384, 32769, b.Frames() - 1} {
			b.Samples[frame*ch] = 1
		}
		original := slices.Clone(b.Samples)
		for _, noLimit := range []bool{false, true} {
			got, report := Normalize(b, Podcast, NormalizeOptions{NoLimiter: noLimit})
			_, limit := Plan(report.Before, Podcast)
			if !limit {
				t.Fatal("fixture should exceed ceiling")
			}
			s := NewStream(b.Rate, ch, report.GainDB, Podcast.TruePeak, !noLimit)
			want := s.Flush(s.Process(nil, original))
			if !slices.Equal(b.Samples, original) || !slices.Equal(got.Samples, want) {
				t.Fatalf("channel count %d, no limiter %v: chunking changed samples", ch, noLimit)
			}
		}
	}
}

func TestNoiseFloorOverlappingWindows(t *testing.T) {
	b := dsptest.Noise(24000, 2, -25, 0.31, 14)
	prefix := make([]float64, b.Frames()+1)
	for i := range b.Frames() {
		l, r := float64(b.Samples[i*2]), float64(b.Samples[i*2+1])
		prefix[i+1] = prefix[i] + (l*l + r*r)
	}
	for _, w := range []int{1, 9, 10, 19, 20, 29, 101, 480, 1021, 7043} {
		low := math.Inf(1)
		for i := 0; i+w <= b.Frames(); i += max(w/10, 1) {
			low = min(low, prefix[i+w]-prefix[i])
		}
		want := dsp.PowerDB(low / float64(2*w))
		if got := NoiseFloor(b, float64(w)/float64(b.Rate)); got != want {
			t.Errorf("window %d: %v, want %v", w, got, want)
		}
	}
}

func TestCorrectGain(t *testing.T) {
	target := Target{Integrated: 0}
	for _, tc := range []struct {
		pass  int
		got   float64
		retry bool
	}{
		{1, -0.1, false}, {1, 0.1, false}, {1, math.Nextafter(0.1, 1), true},
		{2, -1, true}, {3, -1, false},
	} {
		gain, retry := target.CorrectGain(tc.pass, 2, tc.got)
		if retry != tc.retry || (retry && gain != 2-tc.got) || (!retry && gain != 2) {
			t.Fatalf("%+v: gain %v retry %v", tc, gain, retry)
		}
	}
}
