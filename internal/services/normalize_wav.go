package services

import (
	"context"
	"io"
	"os"
	"slices"

	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/loudness"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
)

// audioPass replays the same interleaved float samples from the start. The
// receiver may use each block only until it returns.
type audioPass func(emit func([]float32) error) error

type wavNormalization struct {
	target   loudness.Target
	peakOnly bool // workflow sample peak instead of integrated loudness
	workflow bool // warn and keep audio below the sample-peak threshold
}

type normalizedAudio struct {
	wav    *wav.FileWriter // caller closes to commit after releasing the input
	lufs   float64
	silent bool
}

// readWAVBlocks streams interleaved samples from read in 16384-frame blocks,
// honouring ctx cancellation between blocks.
func readWAVBlocks(ctx context.Context, channels int, read func([]float32) (int, error), emit func([]float32) error) error {
	buf := make([]float32, 16384*max(channels, 1))
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := read(buf)
		if n > 0 {
			if emitErr := emit(buf[:n]); emitErr != nil {
				return emitErr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// plan measures the original once. Workflow silence depends on sample
// amplitude, not BS.1770 gating (short clips may not have a 400 ms block).
func (n wavNormalization) plan(fm wav.Format, read audioPass) (gain float64, limit, silent bool, err error) {
	var before *loudness.Meter
	if !n.peakOnly {
		before = loudness.NewMeter(fm.Rate, fm.Channels, loudness.Options{})
	}
	var peak float32
	err = read(func(s []float32) error {
		if n.workflow && (n.peakOnly || float64(peak) <= 1e-6) {
			peak = max(peak, dsp.Peak(s))
		}
		if before != nil {
			before.Write(s)
		}
		return nil
	})
	if err != nil {
		return 0, false, false, err
	}
	if n.workflow && float64(peak) <= 1e-6 {
		return 0, false, true, nil
	}
	if n.peakOnly {
		return n.target.Integrated - dsp.DB(float64(peak)), false, false, nil
	}
	gain, limit = loudness.Plan(before.Stats(), n.target)
	return gain, limit, false, nil
}

// write applies Normalize's gain and limiter without retaining the entire
// programme. Each correction replays the original, not the quantized output.
// Only the final pass is committed, using at most one temporary WAV at a time.
func (n wavNormalization) write(ctx context.Context, path string, fm wav.Format, read audioPass) (normalizedAudio, error) {
	gain, limit, silent, err := n.plan(fm, read)
	result := normalizedAudio{silent: silent}
	if err != nil {
		if n.workflow && ctx.Err() == nil {
			err = wfErr(WorkflowCodeFile, "%v", err)
		}
		return result, err
	}
	// An export reports integrated LUFS before quantization. A workflow
	// needs this measurement only to correct the limiter's gain reduction.
	var after *loudness.Meter
	if !n.workflow || limit {
		after = loudness.NewMeter(fm.Rate, fm.Channels, loudness.Options{SkipTruePeak: true})
	}
	var buf []float32
	for pass := 1; ; pass++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		w, err := wav.Create(path, fm, wav.Options{Dither: fm.Encoding == wav.PCM16})
		if err != nil {
			return result, err
		}
		stage := loudness.NewStream(fm.Rate, fm.Channels, gain, n.target.TruePeak, limit)
		write := func(s []float32) error {
			if len(s) == 0 {
				return nil
			}
			if after != nil {
				after.Write(s)
			}
			return w.Write(s)
		}
		err = read(func(s []float32) error {
			buf = stage.Process(buf[:0], s)
			return write(buf)
		})
		if err == nil {
			err = write(stage.Flush(buf[:0]))
		}
		if err != nil {
			w.Abort()
			return result, err
		}
		if after != nil {
			got := after.Integrated()
			if next, retry := n.target.CorrectGain(pass, gain, got); limit && retry {
				w.Abort()
				gain = next
				after.Reset()
				continue
			}
			result.lufs = loudness.Floor
			if got > loudness.Floor {
				result.lufs = got
			}
		}
		if err := ctx.Err(); err != nil {
			w.Abort()
			return result, err
		}
		result.wav = w
		return result, nil
	}
}

// workflowFile keeps the original sample rate and channel count. Release
// the input before the caller commits the output.
func (n wavNormalization) workflowFile(ctx context.Context, src, dst string) (normalizedAudio, error) {
	var fm wav.Format
	var read audioPass
	if fi, err := os.Stat(src); err == nil && !fi.Mode().IsRegular() {
		// Only a non-seekable source has to stay in memory for replay.
		b, format, err := wav.ReadFile(src)
		if err != nil {
			return normalizedAudio{}, wfErr(WorkflowCodeFile, "%v", err)
		}
		fm = format
		read = func(emit func([]float32) error) error {
			for s := range slices.Chunk(b.Samples, 16384*b.Channels) {
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := emit(s); err != nil {
					return err
				}
			}
			return nil
		}
	} else {
		f, err := wav.Open(src)
		if err != nil {
			return normalizedAudio{}, wfErr(WorkflowCodeFile, "%v", err)
		}
		defer f.Close()
		fm = f.Format()
		read = func(emit func([]float32) error) error {
			r, err := f.Stream(0, -1)
			if err != nil {
				return err
			}
			return readWAVBlocks(ctx, fm.Channels, r.Read, emit)
		}
	}
	fm.Encoding = wav.Float32
	return n.write(ctx, dst, fm, read)
}
