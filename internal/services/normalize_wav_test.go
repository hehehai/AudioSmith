package services

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
	"github.com/hehehai/AudioSmith/internal/dsp/loudness"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/store"
	"github.com/hehehai/AudioSmith/internal/workflow"
)

type normalizeStore struct {
	store.Workflows
	dir string
}

func (s normalizeStore) Dir() string { return s.dir }

func normalizeStep(dir string) *wfStep {
	return &wfStep{s: NewWorkflows(WorkflowsConfig{Store: normalizeStore{dir: dir}}), w: &workflow.Workflow{},
		n: &workflow.Node{ID: "normalize", P: workflow.Params{Level: workflow.LevelLoudness, Target: -16}}}
}

// Peaks straddle a read boundary, and the final peak comes out in Flush.
func limitedSignal() dsp.Buffer {
	b := dsptest.Noise(24000, 2, -36, 1.51, 42)
	for _, i := range []int{16383, 16384, 32769, b.Frames() - 1} {
		b.Samples[i*2+1] = -1
	}
	return b
}

func TestWorkflowNormalizeStream(t *testing.T) {
	st := normalizeStep(t.TempDir())
	in := &workflow.Value{File: "input.wav", Lang: "fr"}
	ri := &workflow.RunItem{Key: "take"}
	short := func(peak float32) dsp.Buffer {
		return dsp.Buffer{Rate: 44100, Channels: 1, Samples: []float32{0, -peak, 0}}
	}
	for _, tc := range []struct {
		name         string
		input        dsp.Buffer
		peak, silent bool
	}{
		{"correct", limitedSignal(), false, false},
		{"gain", dsptest.Sine(24000, 1, 370, -20, 1.5, 0), false, false},
		{"peak", limitedSignal(), true, false},
		{"zero", dsptest.Silence(24000, 2, 1), false, true},
		{"threshold", short(1e-6), true, true},
		{"above", short(math.Nextafter32(1e-6, 1)), true, false},
		{"ungated", short(0.3), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := writeWAVFloat(st.path(in.File), tc.input); err != nil {
				t.Fatal(err)
			}
			st.n.P.Level = workflow.LevelLoudness
			want := tc.input.Clone()
			if tc.peak {
				st.n.P.Level = workflow.LevelPeak
				if !tc.silent {
					dsp.Gain(want.Samples, float32(dsp.Amp(-16-dsp.DB(float64(dsp.Peak(want.Samples))))))
				}
			} else if !tc.silent {
				var report loudness.Report
				want, report = loudness.Normalize(want, loudness.Target{Integrated: -16, TruePeak: -1}, loudness.NormalizeOptions{})
				if tc.name == "correct" && report.GainDB == -16-report.Before.Integrated {
					t.Fatal("fixture needs a correction")
				}
			}
			res, err := st.normalize(ctx, ri, in)
			if err != nil {
				t.Fatal(err)
			}
			b, fm := readWAV(t, st.path(res.out.File))
			if res.out.Lang != in.Lang || res.out.Seconds != round3(want.Seconds()) || fm.Encoding != wav.Float32 || fm.Rate != want.Rate || fm.Channels != want.Channels || !slices.Equal(b.Samples, want.Samples) {
				t.Fatal("output differs from whole-buffer normalization")
			}
			var warnings []string
			if tc.silent {
				warnings = []string{WorkflowWarnSilent}
			}
			if !slices.Equal(res.warnings, warnings) {
				t.Fatalf("warnings: %v", res.warnings)
			}
		})
	}
}

func TestExportNormalizedStream(t *testing.T) {
	dir := t.TempDir()
	src, dst, wantPath := filepath.Join(dir, "src.wav"), filepath.Join(dir, "out.wav"), filepath.Join(dir, "want.wav")
	pad := dsptest.Silence(24000, 2, 0.22)
	b := dsptest.Concat(pad, limitedSignal(), pad)
	for _, tc := range []struct {
		input   dsp.Buffer
		options AudioExport
	}{
		{b, AudioExport{Bits: 16, Loudness: "podcast", Trim: true}},
		{b, AudioExport{Bits: 32, Loudness: "speech", Trim: true, SampleRate: 44100, Channels: 1}},
		{b, AudioExport{Bits: 24, Loudness: "broadcast", SampleRate: 16000}},
		{pad, AudioExport{Bits: 32, Loudness: "speech", Trim: true}},
		{dsp.New(24000, 1, 0), AudioExport{Bits: 16, Loudness: "podcast"}},
	} {
		o := tc.options
		if err := writeWAVFloat(src, tc.input); err != nil {
			t.Fatal(err)
		}
		got, err := ExportAudio(ctx, src, dst, o, nil)
		if err != nil {
			t.Fatal(err)
		}
		want, offset, lufs := ProcessAudio(tc.input, o)
		e := encodingOf(o.Bits)
		if err := wav.WriteFile(wantPath, want, e, wav.Options{Dither: e == wav.PCM16}); err != nil {
			t.Fatal(err)
		}
		x, err := os.ReadFile(dst)
		if err != nil {
			t.Fatal(err)
		}
		y, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(x, y) || got.Seconds != want.Seconds() || got.Offset != offset || got.Loudness != lufs || got.Bytes != int64(len(y)) {
			t.Fatalf("%+v: got %+v; want %v seconds, offset %v, LUFS %v, %d bytes", o, got, want.Seconds(), offset, lufs, len(y))
		}
	}
}

func TestNormalizedWAVAbort(t *testing.T) {
	b := limitedSignal()
	dir := t.TempDir()
	dst := filepath.Join(dir, "existing.wav")
	if err := os.WriteFile(dst, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cancelPass := range []int{1, 2, 3} {
		c, cancel := context.WithCancel(ctx)
		pass := 0
		n := wavNormalization{target: loudness.Podcast}
		_, err := n.write(c, dst, wav.Format{Rate: b.Rate, Channels: b.Channels, Encoding: wav.Float32}, func(emit func([]float32) error) error {
			pass++
			for block := range slices.Chunk(b.Samples, 16384*b.Channels) {
				if err := emit(block); err != nil {
					return err
				}
				if pass == cancelPass {
					cancel()
					return c.Err()
				}
			}
			return nil
		})
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pass %d: %v", cancelPass, err)
		}
		if got, err := os.ReadFile(dst); err != nil || string(got) != "old" {
			t.Fatalf("changed output: %v", err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
			t.Fatalf("leaked temp: %v %v", files, err)
		}
	}
}

// Compare the former and current export routes on the same 15 s take.
// Both include decoding and atomic WAV writing; neither runs an encoder.
func BenchmarkNormalizedExport(b *testing.B) {
	dir := b.TempDir()
	src, dst := filepath.Join(dir, "in.wav"), filepath.Join(dir, "out.wav")
	in := dsptest.Noise(48000, 2, -26, 15, 42)
	if err := wav.WriteFile(src, in, wav.PCM16, wav.Options{}); err != nil {
		b.Fatal(err)
	}
	o := AudioExport{Format: FormatWAV, Bits: 32, Loudness: "speech"}
	for _, tc := range []struct {
		name string
		run  func(context.Context, string, string, AudioExport, AudioEncoder) (ExportedAudio, error)
	}{{"whole", exportWhole}, {"stream", exportStreamed}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := tc.run(ctx, src, dst, o, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestNormalizeCancelInPlace(t *testing.T) {
	st := normalizeStep(t.TempDir())
	in := &workflow.Value{File: "input.wav"}
	src := st.path(in.File)
	b := limitedSignal()
	if err := writeWAVFloat(src, b); err != nil {
		t.Fatal(err)
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := st.normalize(c, &workflow.RunItem{Key: "take"}, in); !errors.Is(err, context.Canceled) {
		t.Fatalf("workflow: %v", err)
	}
	o := AudioExport{Format: FormatWAV, Bits: 32, Loudness: "podcast"}
	if _, err := ExportAudio(c, src, src, o, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("export: %v", err)
	}
	if got, _ := readWAV(t, src); !slices.Equal(b.Samples, got.Samples) {
		t.Fatal("overwrote input on cancellation")
	}
	if _, err := ExportAudio(ctx, src, src, o, nil); err != nil {
		t.Fatal(err)
	}
	want, _, _ := ProcessAudio(b, o)
	if got, _ := readWAV(t, src); !slices.Equal(want.Samples, got.Samples) {
		t.Fatal("wrong output after in-place export")
	}
}

func BenchmarkWorkflowNormalize(b *testing.B) {
	st := normalizeStep(b.TempDir())
	in := &workflow.Value{File: "input.wav"}
	if err := writeWAVFloat(st.path(in.File), dsptest.Noise(48000, 2, -26, 15, 42)); err != nil {
		b.Fatal(err)
	}
	for _, level := range []string{workflow.LevelPeak, workflow.LevelLoudness} {
		st.n.P.Level = level
		b.Run(level, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := st.normalize(ctx, &workflow.RunItem{Key: "take"}, in); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
