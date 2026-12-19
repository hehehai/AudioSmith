package services

import (
	"context"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
	"github.com/hehehai/AudioSmith/internal/dsp/loudness"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
)

func TestWorkflowNormalizeStreamMatchesInMemory(t *testing.T) {
	dir := t.TempDir()
	// Stereo noise with spikes across chunk boundaries forces limiting and gain correction.
	b := dsptest.Noise(48000, 2, -32, 1.2, 19)
	for _, frame := range []int{16383, 16384, 32768, b.Frames() - 1} {
		b.Samples[frame*2] = 0.95
	}
	src := filepath.Join(dir, "in.wav")
	if err := wav.WriteFile(src, b, wav.Float32, wav.Options{}); err != nil {
		t.Fatal(err)
	}

	t.Run("LUFS", func(t *testing.T) {
		target := loudness.Target{ID: "workflow", Integrated: -16, MinIntegrated: -17, MaxIntegrated: -15, TruePeak: -1}
		want, _ := loudness.Normalize(b, target, loudness.NormalizeOptions{})

		dst := filepath.Join(dir, "lufs.wav")
		n := wavNormalization{workflow: true, target: loudness.Target{ID: "workflow", Integrated: -16, TruePeak: -1}}
		res, err := n.workflowFile(t.Context(), src, dst)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.wav.Close(); err != nil {
			t.Fatal(err)
		}
		if res.silent {
			t.Fatal("non-silent audio flagged silent")
		}
		got, _, err := wav.ReadFile(dst)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Samples, want.Samples) {
			t.Fatalf("streamed LUFS normalize diverged from in-memory Normalize (len %d vs %d)", len(got.Samples), len(want.Samples))
		}
	})

	t.Run("Peak", func(t *testing.T) {
		want := slices.Clone(b.Samples)
		peak := float64(dsp.Peak(want))
		dsp.Gain(want, float32(dsp.Amp(-3-dsp.DB(peak))))

		dst := filepath.Join(dir, "peak.wav")
		n := wavNormalization{workflow: true, peakOnly: true, target: loudness.Target{ID: "workflow", Integrated: -3, TruePeak: -1}}
		res, err := n.workflowFile(t.Context(), src, dst)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.wav.Close(); err != nil {
			t.Fatal(err)
		}
		got, _, err := wav.ReadFile(dst)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Samples, want) {
			t.Fatalf("streamed peak normalize diverged from in-memory peak gain")
		}
	})

	t.Run("Silent", func(t *testing.T) {
		silentSrc := filepath.Join(dir, "silent.wav")
		sb := dsp.Buffer{Rate: 24000, Channels: 1, Samples: make([]float32, 24000)}
		if err := wav.WriteFile(silentSrc, sb, wav.Float32, wav.Options{}); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(dir, "silent-out.wav")
		n := wavNormalization{workflow: true, target: loudness.Target{ID: "workflow", Integrated: -16, TruePeak: -1}}
		res, err := n.workflowFile(t.Context(), silentSrc, dst)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.wav.Close(); err != nil {
			t.Fatal(err)
		}
		if !res.silent {
			t.Fatal("silent clip did not report silent=true")
		}
	})

	t.Run("Cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		dst := filepath.Join(dir, "cancelled.wav")
		n := wavNormalization{workflow: true, target: loudness.Target{ID: "workflow", Integrated: -16, TruePeak: -1}}
		if _, err := n.workflowFile(ctx, src, dst); err == nil {
			t.Fatal("expected cancellation error")
		}
	})
}

// TestWorkflowNormalizeBoundedMemory verifies that streaming normalization of
// a 30-second 48 kHz stereo WAV (~11.5 MB of float32 samples) does not load
// the full audio into RAM (allocations stay far below a whole-file copy).
func TestWorkflowNormalizeBoundedMemory(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "long.wav")
	dst := filepath.Join(dir, "long-out.wav")

	const rate, ch, secs = 48000, 2, 30
	w, err := wav.Create(src, wav.Format{Rate: rate, Channels: ch, Encoding: wav.Float32}, wav.Options{})
	if err != nil {
		t.Fatal(err)
	}
	block := make([]float32, 16384*ch)
	for i := range block {
		block[i] = float32(0.1 * math.Sin(float64(i/ch)*0.05))
	}
	totalFrames := rate * secs
	for written := 0; written < totalFrames; {
		n := min(16384, totalFrames-written)
		if err := w.Write(block[:n*ch]); err != nil {
			w.Abort()
			t.Fatal(err)
		}
		written += n
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	n := wavNormalization{workflow: true, target: loudness.Target{ID: "workflow", Integrated: -16, TruePeak: -1}}
	res, err := n.workflowFile(t.Context(), src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.wav.Close(); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)

	fileBytes := uint64(totalFrames * ch * 4) // ~11.5 MB
	alloc := after.TotalAlloc - before.TotalAlloc
	t.Logf("30s 48kHz stereo (%d KB raw PCM): TotalAlloc=%d KB", fileBytes>>10, alloc>>10)
	if alloc > fileBytes/2 {
		t.Errorf("streaming normalize allocated %d KB for %d KB audio (expected < 50%%)", alloc>>10, fileBytes>>10)
	}
}
