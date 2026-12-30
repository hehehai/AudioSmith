package master

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
	"github.com/hehehai/AudioSmith/internal/dsp/loudness"
)

func speech(rate, ch int, dBFS float64) dsp.Buffer {
	s := dsptest.Syllables(rate, 40, 160, 0.18, 0.25, 0.3, dBFS)
	dsptest.Add(s, dsptest.Noise(rate, 1, -90, s.Seconds(), 3), 0)
	return dsp.Remix(s, ch)
}

func applyBuf(b dsp.Buffer, p Preset, target *loudness.Target) (dsp.Buffer, *loudness.Report, error) {
	if err := b.Check(); err != nil {
		return b, nil, err
	}
	var pre float64
	if p.Compressor != nil {
		if in := loudness.Integrated(b); !math.IsInf(in, -1) {
			pre = Reference - in
		}
	}
	pr, err := NewProcessor(p, b.Rate, b.Channels, pre)
	if err != nil {
		return b, nil, err
	}
	out := b.Clone()
	pr.Process(out.Samples)
	t := target
	if t == nil && p.Loudness != 0 {
		t = &loudness.Target{ID: p.ID, Integrated: p.Loudness, MinIntegrated: p.Loudness - 1, MaxIntegrated: p.Loudness + 1, TruePeak: p.TruePeak}
	}
	if t != nil {
		var lr loudness.Report
		out, lr = loudness.Normalize(out, *t, loudness.NormalizeOptions{})
		return out, &lr, nil
	}
	return out, nil, nil
}

func TestRawIsIdentity(t *testing.T) {
	in := speech(24000, 1, -12)
	out, lr, err := applyBuf(in, Raw, nil)
	if err != nil || lr != nil {
		t.Fatal(err, lr)
	}
	for i := range in.Samples {
		if in.Samples[i] != out.Samples[i] {
			t.Fatal("raw changed audio")
		}
	}
}

func TestPresetsHitTargets(t *testing.T) {
	for _, p := range Presets[1:] {
		t.Run(p.ID, func(t *testing.T) {
			t.Parallel()
			for _, c := range []struct{ rate, ch int }{{24000, 1}, {48000, 2}, {16000, 1}} {
				in := speech(c.rate, c.ch, -25)
				ref := in.Clone()
				out, lr, err := applyBuf(in, p, nil)
				if err != nil {
					t.Fatal(err)
				}
				if in.Samples[100] != ref.Samples[100] {
					t.Fatal("input modified")
				}
				st := lr.After
				if math.Abs(st.Integrated-p.Loudness) > 0.2 || st.TruePeak > p.TruePeak+0.05 || out.Frames() != in.Frames() {
					t.Errorf("%d/%d: I %.2f (want %v), TP %.2f (≤ %v)", c.rate, c.ch, st.Integrated, p.Loudness, st.TruePeak, p.TruePeak)
				}
			}
		})
	}
	// An explicit target replaces the preset's own.
	_, lr, _ := applyBuf(speech(24000, 1, -10), Podcast, &loudness.ACX)
	if lr.Target != "acx" || math.Abs(lr.After.Integrated+19) > 0.2 {
		t.Errorf("override: %+v", lr)
	}
}

// response measures the steady-state gain (dB) of p's filters at f Hz.
func response(t *testing.T, p Preset, rate int, f float64) float64 {
	p.Compressor, p.Loudness = nil, 0
	pr, err := NewProcessor(p, rate, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	x := dsptest.Sine(rate, 1, f, -20, 2, 0)
	pr.Process(x.Samples)
	tail := x.Slice(rate, 2*rate)
	return dsp.DB(dsp.RMS(tail.Samples)*math.Sqrt2) + 20
}

func TestTone(t *testing.T) {
	const r = 48000
	for _, p := range Presets[1:] {
		if !p.HasTone() {
			continue
		}
		if g := response(t, p, r, 25); g > -5 {
			t.Errorf("%s: 25 Hz rumble only %.1f dB down", p.ID, g)
		}
		if g := response(t, p, r, 1000); math.Abs(g) > 1.5 {
			t.Errorf("%s: 1 kHz moved %.1f dB", p.ID, g)
		}
	}
	for _, hz := range []float64{25, 180, 1000, 3000, 10000} {
		if g := response(t, Level, r, hz); math.Abs(g) > 0.05 {
			t.Errorf("level: %.0f Hz response = %.3f dB, want flat 0 dB", hz, g)
		}
	}
	tilt := func(p Preset) float64 { return response(t, p, r, 10000) - response(t, p, r, 180) }
	if w, b := tilt(Warm), tilt(Bright); w > -2.5 || b < 2.5 {
		t.Errorf("tilt (10 kHz − 180 Hz): warm %.1f dB, bright %.1f dB", w, b)
	}
	if c := response(t, Cinematic, r, 100) - response(t, Cinematic, r, 1000); c < 1.5 {
		t.Errorf("cinematic low end +%.1f dB", c)
	}
}

func TestLevelPreservesDynamics(t *testing.T) {
	var parts []dsp.Buffer
	for i := range 6 {
		lvl := -26.0
		if i%2 == 1 {
			lvl = -14
		}
		parts = append(parts, dsptest.Syllables(24000, 20, 150, 0.18, 0.25, 0, lvl))
	}
	in := dsptest.Concat(parts...)
	mBefore := loudness.NewMeter(24000, 1, loudness.Options{SkipTruePeak: true})
	mBefore.Write(in.Samples)
	before, _, _ := mBefore.Range()

	out, lr, err := applyBuf(in, Level, nil)
	if err != nil {
		t.Fatal(err)
	}
	mAfter := loudness.NewMeter(24000, 1, loudness.Options{})
	mAfter.Write(out.Samples)
	after, _, _ := mAfter.Range()
	st := mAfter.Stats()
	if math.Abs(st.Integrated-Level.Loudness) > 0.2 || st.TruePeak > Level.TruePeak+0.05 {
		t.Fatalf("level loudness: I=%.2f TP=%.2f report=%+v", st.Integrated, st.TruePeak, lr)
	}
	if math.Abs(after-before) > 0.5 {
		t.Errorf("level altered dynamics: LRA %.2f -> %.2f LU", before, after)
	}
}

func TestCompressionNarrowsRange(t *testing.T) {
	var parts []dsp.Buffer
	for i := range 6 {
		lvl := -26.0
		if i%2 == 1 {
			lvl = -14
		}
		parts = append(parts, dsptest.Syllables(24000, 20, 150, 0.18, 0.25, 0, lvl))
	}
	in := dsptest.Concat(parts...)
	m := loudness.NewMeter(24000, 1, loudness.Options{SkipTruePeak: true})
	m.Write(in.Samples)
	before, _, _ := m.Range()
	for _, p := range []Preset{Broadcast, Podcast} {
		out, _, _ := applyBuf(in, p, nil)
		m := loudness.NewMeter(24000, 1, loudness.Options{SkipTruePeak: true})
		m.Write(out.Samples)
		after, _, _ := m.Range()
		t.Logf("%s: LRA %.1f → %.1f LU", p.ID, before, after)
		if after > before-2.5 {
			t.Errorf("%s: LRA %.1f → %.1f", p.ID, before, after)
		}
	}
}

func TestLookupAndErrors(t *testing.T) {
	if p, err := Lookup("warm"); err != nil || p.ID != "warm" {
		t.Error(err)
	}
	if _, err := Lookup("loud"); err == nil {
		t.Error("unknown preset")
	}
	bad := Preset{ID: "x", EQ: []Band{{"notch", 1000, 1, 3}}}
	if _, _, err := applyBuf(speech(24000, 1, -20), bad, nil); err == nil {
		t.Error("bad band type")
	}
	if _, _, err := applyBuf(dsp.Buffer{}, Broadcast, nil); err == nil {
		t.Error("bad buffer")
	}
	if _, err := json.Marshal(Presets); err != nil {
		t.Error(err)
	}
	// Silence passes through without error.
	out, lr, err := applyBuf(dsptest.Silence(24000, 1, 1), Broadcast, nil)
	if err != nil || dsp.Peak(out.Samples) != 0 || lr.Compliant {
		t.Errorf("silence: %v %+v", err, lr)
	}
}

func BenchmarkBroadcast24kMono(b *testing.B) {
	x := speech(24000, 1, -20)
	b.SetBytes(int64(len(x.Samples) * 4))
	for b.Loop() {
		applyBuf(x, Broadcast, nil)
	}
}
