package analysis

import (
	"context"
	"errors"
	"math"
	"testing"
)

func musicSignal(t *testing.T, src []float32, rate, ch int, tone Tone) ([]float32, MusicScan) {
	t.Helper()
	out := make([]float32, 0, len(src))
	report, err := Music(t.Context(), rate, ch, len(src)/ch, tone, func(x []float32) error { copy(x, src); src = src[len(x):]; return nil }, func(x []float32) error { out = append(out, x...); return nil })
	if err != nil || len(src) != 0 || len(out) != cap(out) {
		t.Fatalf("%v: %d left / %d of %d", err, len(src), len(out), cap(out))
	}
	return out, report
}

func TestMusicOverlap(t *testing.T) {
	for _, rate := range []int{16000, 44100, 48000, 96000} {
		for _, ch := range []int{1, 2} {
			for _, frames := range []int{1, 4111} {
				x := make([]float32, frames*ch)
				for i := range x {
					x[i] = float32(math.Cos(.18 * float64(i)))
				}
				y, _ := musicSignal(t, x, rate, ch, Tone{})
				for i, v := range y {
					if math.Abs(float64(v-x[i])) > 1e-6 {
						t.Fatalf("at %d: %f want %f", i, v, x[i])
					}
				}
			}
		}
	}
}

func TestMusicLinkedTone(t *testing.T) {
	for _, tc := range []struct {
		hz, amp float64
		tone    Tone
		lo, hi  float64
	}{
		{2800, .3, Tone{Resonance: 1}, -4.6, -3.8},
		{2800, .0002, Tone{Resonance: 1}, -.05, .05},
		{500, .3, Tone{Resonance: 1}, -.05, .05},
		{8300, .3, Tone{DeEss: 1}, -4.6, -4.3},
		{13000, .3, Tone{Soften: 1}, -1.85, -1.75},
		{1400, .3, Tone{Presence: 1}, 1.55, 1.65},
	} {
		x := make([]float32, 24000)
		for i := range len(x) / 2 {
			x[i*2] = float32(tc.amp * math.Sin(2*math.Pi*tc.hz*float64(i)/48000))
			x[2*i+1] = -x[2*i] / 2
		}
		y, r := musicSignal(t, x, 48000, 2, tc.tone)
		if tc.hz == 2800 && tc.amp > .1 && (math.Abs(r.NarrowHz-2800) > 15 || r.ContrastDB < 15) {
			t.Fatalf("narrow peak %+v", r)
		}
		var a, b float64
		for i := 12000; i < 20000; i += 2 {
			a += float64(x[i] * x[i])
			b += float64(y[i] * y[i])
			if math.Abs(float64(y[i]/2+y[i+1])) > 1e-6 {
				t.Fatal("image shifted")
			}
		}
		db := 10 * math.Log10(b/a)
		if !(db >= tc.lo && db <= tc.hi) {
			t.Errorf("%+v: got %.3f dB", tc, db)
		}
	}
}

func TestMusicScanAndCancel(t *testing.T) {
	x := make([]float32, 16000)
	x[0] = 1
	x[8001] = -1
	_, r := musicSignal(t, x, 16000, 1, Tone{})
	if r.FullScale != 2 || r.QuietSeconds != .5 || r.Seconds != 1 || r.TailSeconds != 7998./16000 {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := Music(ctx, 48000, 2, 48000, Tone{}, func(x []float32) error { cancel(); return nil }, func([]float32) error { t.Fatal("write"); return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
