package mix

import (
	"math"
	"testing"

	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
)

func TestDucking(t *testing.T) {
	const r = 24000
	bg := dsptest.Sine(r, 1, 220, -6, 10, 0)
	span := func(at, sec float64) Span {
		return Span{Start: dsp.FramesAt(at, r), End: dsp.FramesAt(at+sec, r)}
	}
	// 2–4 and 4.3–5.3 merge under the default 0.6 s MergeGap.
	env := NewEnvelope(r, []Span{span(2, 2), span(4.3, 1), span(7, 1)}, Duck{DepthDB: -15})
	gain := func(at float64) float64 { return dsp.DB(env.At(dsp.FramesAt(at, r))) }
	checks := []struct{ at, want, tol float64 }{
		{0.5, 0, 0.01}, {1.84, 0, 0.01}, // before the attack ramp (0.15 s)
		{1.925, -4.6, 0.05},                                 // mid-ramp (raised cosine: half the amplitude change)
		{2.0, -15, 0.01}, {3, -15, 0.01}, {4.15, -15, 0.01}, // merged with 4.3–5.3: no recovery
		{5.3, -15, 0.01}, {5.75, 0, 0.01}, // released after 0.4 s
		{6.925, -4.6, 0.05}, {7.5, -15, 0.01}, {9, 0, 0.01},
	}
	for _, c := range checks {
		if g := gain(c.at); math.Abs(g-c.want) > c.tol {
			t.Errorf("gain at %.3f s = %.2f dB, want %.1f", c.at, g, c.want)
		}
	}
	if len(env.Regions()) != 2 {
		t.Errorf("regions %v", env.Regions())
	}
	// Gains matches At across unity and ducked windows.
	g := make([]float32, 4800)
	env.Gains(g, 0)
	if g[0] != 1 {
		t.Errorf("unity gains[0] = %v, want 1", g[0])
	}
	env.Gains(g, dsp.FramesAt(2.5, r))
	if math.Abs(dsp.DB(float64(g[0]))+15) > 0.01 {
		t.Errorf("ducked gains[0] = %.2f dB, want -15", dsp.DB(float64(g[0])))
	}
	// Apply scales buffer in place.
	d := bg.Clone()
	NewEnvelope(r, []Span{span(2, 2)}, Duck{}).Apply(d)
	at := func(b dsp.Buffer, s float64) float64 {
		x := b.Slice(dsp.FramesAt(s, r), dsp.FramesAt(s+0.1, r))
		return dsp.DB(dsp.RMS(x.Samples) * math.Sqrt2)
	}
	if l := at(d, 3); math.Abs(l+18) > 0.2 {
		t.Errorf("ducked level %.2f, want −18", l)
	}
	if l := at(d, 8); math.Abs(l+6) > 0.1 {
		t.Errorf("released level %.2f, want −6", l)
	}
}
