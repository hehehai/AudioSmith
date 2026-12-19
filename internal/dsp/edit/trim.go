package edit

import "github.com/hehehai/AudioSmith/internal/dsp"

// TrimOptions configure silence detection for trimming.
type TrimOptions struct {
	ThresholdDB float64 // window RMS (dBFS, all channels) under which audio is silence; default −50
	Window      float64 // detection window, seconds; default 0.010
	Keep        float64 // silence kept next to the sound, seconds; default 0.030
	Fade        float64 // fade at each cut, seconds; default 0.005 (never longer than Keep)
}

func (o TrimOptions) norm() TrimOptions {
	if o.ThresholdDB == 0 {
		o.ThresholdDB = -50
	}
	if o.Window <= 0 {
		o.Window = 0.010
	}
	if o.Keep < 0 {
		o.Keep = 0
	} else if o.Keep == 0 {
		o.Keep = 0.030
	}
	if o.Fade < 0 {
		o.Fade = 0
	} else if o.Fade == 0 {
		o.Fade = 0.005
	}
	o.Fade = min(o.Fade, o.Keep)
	return o
}

// TrimRange returns the frames [start, end) of b to keep: from Keep before
// the first window above the threshold to Keep after the last. All-silent
// audio gives start == end.
func TrimRange(b dsp.Buffer, o TrimOptions) (start, end int) {
	sc := NewTrimScanner(b.Rate, b.Channels, o)
	sc.Write(b.Samples)
	return sc.Range()
}

// Trim returns a copy of b without its leading and trailing silence,
// faded at the cuts that removed audio.
func Trim(b dsp.Buffer, o TrimOptions) dsp.Buffer {
	o = o.norm()
	s, e := TrimRange(b, o)
	out := b.Slice(s, e).Clone()
	f := dsp.FramesAt(o.Fade, b.Rate)
	if s > 0 {
		dsp.FadeIn(out, f, dsp.EqualPower)
	}
	if e < b.Frames() {
		dsp.FadeOut(out, f, dsp.EqualPower)
	}
	return out
}
