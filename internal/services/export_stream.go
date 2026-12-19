package services

import (
	"context"
	"io"
	"math"

	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/edit"
	"github.com/hehehai/AudioSmith/internal/dsp/loudness"
	"github.com/hehehai/AudioSmith/internal/dsp/resample"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
)

// exportStreamed is ExportAudio in streaming passes: optional silence trim
// scan, optional loudness meter/plan pass, then resample + loudness gain/limiter
// + WAV write a chunk at a time, so a long take is never held whole in RAM.
// It matches ProcessAudio's semantics.
func exportStreamed(ctx context.Context, src, dst string, o AudioExport, enc AudioEncoder) (ExportedAudio, error) {
	var res ExportedAudio
	f, err := wav.Open(src)
	if err != nil {
		return res, err
	}
	defer f.Close()
	fm := f.Format()
	total := f.Frames()
	if total < 0 {
		// Not a regular file: read it whole.
		f.Close()
		in, _, err := wav.ReadFile(src)
		if err != nil {
			return res, err
		}
		out, offset, lufs := ProcessAudio(in, o)
		res.Seconds, res.Offset, res.Loudness = out.Seconds(), offset, lufs
		res.Bytes, err = writeExport(ctx, dst, o, enc, func(path string, e wav.Encoding) error {
			return wav.WriteFile(path, out, e, wav.Options{Dither: e == wav.PCM16})
		})
		return res, err
	}
	start, end := int64(0), total
	fadeIn, fadeOut := 0, 0
	if o.Trim && total > 0 {
		sc := edit.NewTrimScanner(fm.Rate, fm.Channels, exportTrim)
		r, err := f.Stream(0, -1)
		if err != nil {
			return res, err
		}
		buf := make([]float32, 16384*fm.Channels)
		for {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			k, err := r.Read(buf)
			sc.Write(buf[:k])
			if err == io.EOF {
				break
			}
			if err != nil {
				return res, err
			}
		}
		s, e := sc.Range()
		if e > s && (s > 0 || int64(e) < total) {
			start, end = int64(s), int64(e)
			res.Offset = dsp.SecondsAt(s, fm.Rate)
			if s > 0 {
				fadeIn = sc.FadeFrames()
			}
			if int64(e) < total {
				fadeOut = sc.FadeFrames()
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	rate, ch := fm.Rate, fm.Channels
	if o.SampleRate > 0 {
		rate = o.SampleRate
	}
	if o.Channels > 0 {
		ch = o.Channels
	}

	target, hasLoudness := ExportLoudness[o.Loudness]
	var gainDB float64
	var limit bool
	var applyNorm bool
	if hasLoudness {
		before, err := measureStreamLoudness(ctx, f, start, end, fadeIn, fadeOut, rate, ch)
		if err != nil {
			return res, err
		}
		if before.Integrated <= loudness.Floor {
			res.Loudness = before.Integrated
		} else {
			gainDB, limit = loudness.Plan(before, target)
			applyNorm = true
			if limit {
				gainDB, err = refineStreamGain(ctx, f, start, end, fadeIn, fadeOut, rate, ch, gainDB, target)
				if err != nil {
					return res, err
				}
			}
		}
	}

	var frames int64
	var afterLUFS float64
	res.Bytes, err = writeExport(ctx, dst, o, enc, func(path string, e wav.Encoding) error {
		r, err := f.Stream(start, end)
		if err != nil {
			return err
		}
		fs := &fadeSource{r: r, n: end - start, in: fadeIn, out: fadeOut}
		w, err := wav.Create(path, wav.Format{Rate: rate, Channels: ch, Encoding: e}, wav.Options{Dither: e == wav.PCM16})
		if err != nil {
			return err
		}
		var norm *loudness.Stream
		var afterMeter *loudness.Meter
		var proc []float32
		var written int64
		if applyNorm {
			norm = loudness.NewStream(rate, ch, gainDB, target.TruePeak, limit)
			afterMeter = loudness.NewMeter(rate, ch, loudness.Options{SkipTruePeak: true})
		}
		n, err := resample.Stream(fs, rate, ch, resample.Good, func(s []float32) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if norm == nil {
				written += int64(len(s) / ch)
				return w.Write(s)
			}
			proc = norm.Process(proc[:0], s)
			if len(proc) == 0 {
				return nil
			}
			afterMeter.Write(proc)
			written += int64(len(proc) / ch)
			return w.Write(proc)
		})
		if err == nil && norm != nil {
			proc = norm.Flush(proc[:0])
			if len(proc) > 0 {
				afterMeter.Write(proc)
				written += int64(len(proc) / ch)
				err = w.Write(proc)
			}
		}
		if err != nil {
			w.Abort()
			return err
		}
		if norm != nil {
			frames = written
			afterLUFS = afterMeter.Integrated()
		} else {
			frames = n
		}
		return w.Close()
	})
	if applyNorm {
		res.Loudness = afterLUFS
	}
	res.Seconds = dsp.SecondsAt(int(frames), rate)
	return res, err
}

func measureStreamLoudness(ctx context.Context, f *wav.File, start, end int64, fadeIn, fadeOut, rate, ch int) (loudness.Stats, error) {
	r, err := f.Stream(start, end)
	if err != nil {
		return loudness.Stats{}, err
	}
	fs := &fadeSource{r: r, n: end - start, in: fadeIn, out: fadeOut}
	m := loudness.NewMeter(rate, ch, loudness.Options{})
	_, err = resample.Stream(fs, rate, ch, resample.Good, func(s []float32) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		m.Write(s)
		return nil
	})
	if err != nil {
		return loudness.Stats{}, err
	}
	return m.Stats(), nil
}

// refineStreamGain mirrors loudness.Normalize's gain refinement (at most 2
// correction passes) when peak limiting lowers integrated loudness below target.
func refineStreamGain(ctx context.Context, f *wav.File, start, end int64, fadeIn, fadeOut, rate, ch int, gainDB float64, target loudness.Target) (float64, error) {
	var proc []float32
	for range 2 {
		r, err := f.Stream(start, end)
		if err != nil {
			return gainDB, err
		}
		fs := &fadeSource{r: r, n: end - start, in: fadeIn, out: fadeOut}
		norm := loudness.NewStream(rate, ch, gainDB, target.TruePeak, true)
		m := loudness.NewMeter(rate, ch, loudness.Options{SkipTruePeak: true})
		_, err = resample.Stream(fs, rate, ch, resample.Good, func(s []float32) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			proc = norm.Process(proc[:0], s)
			if len(proc) > 0 {
				m.Write(proc)
			}
			return nil
		})
		if err != nil {
			return gainDB, err
		}
		proc = norm.Flush(proc[:0])
		if len(proc) > 0 {
			m.Write(proc)
		}
		got := m.Integrated()
		if got <= loudness.Floor || math.Abs(got-target.Integrated) <= 0.1 {
			break
		}
		gainDB += target.Integrated - got
	}
	return gainDB, nil
}

// fadeSource reads n frames from r with Trim's fades: in frames up from
// silence at the start, out frames down to silence at the end
// (dsp.FadeIn and dsp.FadeOut, equal power).
type fadeSource struct {
	r       *wav.Reader
	n       int64
	in, out int
	pos     int64
}

func (s *fadeSource) Format() wav.Format { return s.r.Format() }

func (s *fadeSource) Read(dst []float32) (int, error) {
	k, err := s.r.Read(dst)
	ch := s.r.Format().Channels
	in, out := int64(min(int64(s.in), s.n)), int64(min(int64(s.out), s.n))
	for i := range k / ch {
		p := s.pos + int64(i)
		if p < in {
			g := float32(dsp.EqualPower.FadeGain((float64(p) + 0.5) / float64(in)))
			for c := range ch {
				dst[i*ch+c] *= g
			}
		}
		if q := s.n - 1 - p; q < out {
			g := float32(dsp.EqualPower.FadeGain((float64(q) + 0.5) / float64(out)))
			for c := range ch {
				dst[i*ch+c] *= g
			}
		}
	}
	s.pos += int64(k / ch)
	return k, err
}
