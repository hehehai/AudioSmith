package services

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
)

func TestTakeRenderNativeWordTimingsSkipForcedAligner(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bus := core.NewBus()
	sched := jobs.New(jobs.Options{
		Store:   st.Jobs(),
		Publish: func(u jobs.Updated) { bus.Publish(u) },
		NewID:   func() string { return core.NewID(time.Now()) },
	})
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sched.Close() })

	var synthCalls atomic.Int32
	var alignCalls atomic.Int32

	nativeWords := []proto.Word{
		{Text: "Hello", Start: 0.05, End: 0.45},
		{Text: "world", Start: 0.45, End: 0.90},
	}

	synthExec := jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		var p proto.SynthesizeParams
		if err := json.Unmarshal(job.Params, &p); err != nil {
			return nil, err
		}
		synthCalls.Add(1)
		buf := dsptest.Sine(24000, 1, 220, -12, 1.0, 0)
		if err := wav.WriteFile(p.Output.Path, buf, wav.Float32, wav.Options{}); err != nil {
			return nil, err
		}
		res := proto.SynthesizeResult{
			Output:       p.Output.Path,
			Model:        p.Model,
			SampleRate:   24000,
			Channels:     1,
			Frames:       24000,
			AudioSeconds: 1.0,
			Seconds:      0.04,
			RTF:          25.0,
			Words:        nativeWords,
		}
		return json.Marshal(res)
	})

	alignExec := jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		alignCalls.Add(1)
		return json.Marshal(proto.AlignResult{
			Model: DefaultAlignerRepo,
			Words: []proto.Word{{Text: "forced", Start: 0.0, End: 0.5}},
		})
	})

	svc := New(Config{
		Store:     st,
		Bus:       bus,
		Scheduler: sched,
		CacheDir:  filepath.Join(dir, "cache"),
		Synth:     func() jobs.Executor { return synthExec },
		Engine: func(method string) jobs.Executor {
			if method == proto.MethodSTTAlign {
				return alignExec
			}
			return nil
		},
		Models: func(repo string) ModelInfo {
			return ModelInfo{
				ID:     "neutts-mini-1",
				Label:  "NeuTTS Mini 1",
				Traits: TraitsFor("neutts_mini", []string{"clone", "language", "stream", "seed"}),
			}
		},
		Aligner: DefaultAlignerRepo,
		Async:   func(fn func()) { fn() },
	})
	t.Cleanup(func() { _ = svc.Close(context.Background()) })

	// 1. First render with Align=true: uses native words, does NOT call ForcedAligner.
	jobID, err := svc.Takes.Generate(ctx, core.TakeRequest{
		Recipe: core.Take{
			ID:       "take-native-1",
			Model:    "actnowai/NeuTTS-Mini-1",
			Voice:    "arthur",
			Language: "en",
			Text:     "Hello world",
			Render:   &core.TakeRender{Master: MasterDefault, Align: true},
		},
	})
	if err != nil {
		t.Fatalf("Generate 1 failed: %v", err)
	}
	waitJobDone(t, sched, jobID)
	if err := svc.Render.Saved(ctx, "take-native-1"); err != nil {
		t.Fatal(err)
	}
	tk, err := svc.Takes.Get(ctx, "take-native-1")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Render == nil || len(tk.Render.Words) != 2 {
		t.Fatalf("expected 2 native words, got %+v", tk.Render)
	}
	if tk.Render.Aligner != "neutts-mini-1" {
		t.Errorf("Aligner = %q, want neutts-mini-1", tk.Render.Aligner)
	}
	if tk.Render.Words[0].Text != "Hello" || tk.Render.Words[1].Text != "world" {
		t.Errorf("unexpected words: %+v", tk.Render.Words)
	}
	if alignCalls.Load() != 0 {
		t.Fatalf("ForcedAligner was called %d times, want 0", alignCalls.Load())
	}
	if synthCalls.Load() != 1 {
		t.Fatalf("expected 1 synth call, got %d", synthCalls.Load())
	}

	// 2. Second render hits chunk cache + words sidecar: still keeps native words without ForcedAligner.
	jobID2, err := svc.Takes.Generate(ctx, core.TakeRequest{
		Recipe: core.Take{
			ID:       "take-native-2",
			Model:    "actnowai/NeuTTS-Mini-1",
			Voice:    "arthur",
			Language: "en",
			Text:     "Hello world",
			Render:   &core.TakeRender{Master: MasterDefault, Align: true},
		},
	})
	if err != nil {
		t.Fatalf("Generate 2 failed: %v", err)
	}
	waitJobDone(t, sched, jobID2)
	if err := svc.Render.Saved(ctx, "take-native-2"); err != nil {
		t.Fatal(err)
	}
	tk2, err := svc.Takes.Get(ctx, "take-native-2")
	if err != nil {
		t.Fatal(err)
	}
	if tk2.Render == nil || len(tk2.Render.Words) != 2 || tk2.Render.Aligner != "neutts-mini-1" {
		t.Fatalf("cached render lost native words: %+v", tk2.Render)
	}
	if synthCalls.Load() != 1 || alignCalls.Load() != 0 {
		t.Fatalf("expected cache hit without ForcedAligner: synth=%d align=%d", synthCalls.Load(), alignCalls.Load())
	}

	// 3. Render with Align=false: does not save words or call ForcedAligner.
	jobID3, err := svc.Takes.Generate(ctx, core.TakeRequest{
		Recipe: core.Take{
			ID:       "take-no-align",
			Model:    "actnowai/NeuTTS-Mini-1",
			Voice:    "arthur",
			Language: "en",
			Text:     "Hello world",
			Render:   &core.TakeRender{Master: MasterDefault, Align: false},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitJobDone(t, sched, jobID3)
	_ = svc.Render.Saved(ctx, "take-no-align")
	tk3, err := svc.Takes.Get(ctx, "take-no-align")
	if err != nil {
		t.Fatal(err)
	}
	if tk3.Render != nil && (len(tk3.Render.Words) > 0 || tk3.Render.Aligner != "") {
		t.Fatalf("Align=false should not persist words: %+v", tk3.Render)
	}
}

func TestTakeRenderWithoutNativeWordsFallsBackToForcedAligner(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bus := core.NewBus()
	sched := jobs.New(jobs.Options{
		Store:   st.Jobs(),
		Publish: func(u jobs.Updated) { bus.Publish(u) },
		NewID:   func() string { return core.NewID(time.Now()) },
	})
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sched.Close() })

	var alignCalls atomic.Int32
	synthExec := jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		var p proto.SynthesizeParams
		_ = json.Unmarshal(job.Params, &p)
		buf := dsptest.Sine(24000, 1, 220, -12, 1.0, 0)
		if err := wav.WriteFile(p.Output.Path, buf, wav.Float32, wav.Options{}); err != nil {
			return nil, err
		}
		return json.Marshal(proto.SynthesizeResult{
			Output: p.Output.Path, Model: p.Model, SampleRate: 24000, Channels: 1, Frames: 24000, AudioSeconds: 1.0,
		})
	})
	alignExec := jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		alignCalls.Add(1)
		return json.Marshal(proto.AlignResult{
			Model:        DefaultAlignerRepo,
			AudioSeconds: 1.0,
			Words: []proto.Word{
				{Text: "Hello", Start: 0.0, End: 0.4},
				{Text: "world", Start: 0.4, End: 0.9},
			},
		})
	})

	svc := New(Config{
		Store:     st,
		Bus:       bus,
		Scheduler: sched,
		CacheDir:  filepath.Join(dir, "cache"),
		Synth:     func() jobs.Executor { return synthExec },
		Engine: func(method string) jobs.Executor {
			if method == proto.MethodSTTAlign {
				return alignExec
			}
			return nil
		},
		Aligner: DefaultAlignerRepo,
		Async:   func(fn func()) { fn() },
	})
	t.Cleanup(func() { _ = svc.Close(context.Background()) })

	jobID, err := svc.Takes.Generate(ctx, core.TakeRequest{
		Recipe: core.Take{
			ID:       "take-forced-1",
			Model:    "mlx-community/Kokoro-82M-bf16",
			Voice:    "af_heart",
			Language: "en",
			Text:     "Hello world",
			Render:   &core.TakeRender{Master: MasterDefault, Align: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitJobDone(t, sched, jobID)
	_ = svc.Render.Saved(ctx, "take-forced-1")
	tk, err := svc.Takes.Get(ctx, "take-forced-1")
	if err != nil {
		t.Fatal(err)
	}
	if alignCalls.Load() != 1 {
		t.Fatalf("expected ForcedAligner to run once, got %d", alignCalls.Load())
	}
	if tk.Render == nil || tk.Render.Aligner != DefaultAlignerRepo || len(tk.Render.Words) != 2 {
		t.Fatalf("expected ForcedAligner result, got %+v", tk.Render)
	}
}

func TestTakeRenderNativeWordsSelfHealsCorruptAndMissingSidecar(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bus := core.NewBus()
	sched := jobs.New(jobs.Options{
		Store:   st.Jobs(),
		Publish: func(u jobs.Updated) { bus.Publish(u) },
		NewID:   func() string { return core.NewID(time.Now()) },
	})
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sched.Close() })

	var synthCalls atomic.Int32
	var alignCalls atomic.Int32
	nativeWords := []proto.Word{
		{Text: "Hello", Start: 0.05, End: 0.45},
		{Text: "world", Start: 0.45, End: 0.90},
	}

	synthExec := jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		var p proto.SynthesizeParams
		if err := json.Unmarshal(job.Params, &p); err != nil {
			return nil, err
		}
		synthCalls.Add(1)
		buf := dsptest.Sine(24000, 1, 220, -12, 1.0, 0)
		if err := wav.WriteFile(p.Output.Path, buf, wav.Float32, wav.Options{}); err != nil {
			return nil, err
		}
		return json.Marshal(proto.SynthesizeResult{
			Output:       p.Output.Path,
			Model:        p.Model,
			SampleRate:   24000,
			Channels:     1,
			Frames:       24000,
			AudioSeconds: 1.0,
			Seconds:      0.04,
			RTF:          25.0,
			Words:        nativeWords,
		})
	})

	alignExec := jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		alignCalls.Add(1)
		return json.Marshal(proto.AlignResult{
			Model: DefaultAlignerRepo,
			Words: []proto.Word{{Text: "forced", Start: 0.0, End: 0.5}},
		})
	})

	svc := New(Config{
		Store:     st,
		Bus:       bus,
		Scheduler: sched,
		CacheDir:  cacheDir,
		Synth:     func() jobs.Executor { return synthExec },
		Engine: func(method string) jobs.Executor {
			if method == proto.MethodSTTAlign {
				return alignExec
			}
			return nil
		},
		Models: func(repo string) ModelInfo {
			return ModelInfo{
				ID:     "neutts-mini-1",
				Label:  "NeuTTS Mini 1",
				Traits: TraitsFor("neutts_mini", []string{"clone", "language", "stream", "seed"}),
			}
		},
		Aligner: DefaultAlignerRepo,
		Async:   func(fn func()) { fn() },
	})
	t.Cleanup(func() { _ = svc.Close(context.Background()) })

	runTake := func(id string) core.Take {
		t.Helper()
		jobID, err := svc.Takes.Generate(ctx, core.TakeRequest{
			Recipe: core.Take{
				ID:       id,
				Model:    "actnowai/NeuTTS-Mini-1",
				Voice:    "arthur",
				Language: "en",
				Text:     "Hello world",
				Render:   &core.TakeRender{Master: MasterDefault, Align: true},
			},
		})
		if err != nil {
			t.Fatalf("Generate %s failed: %v", id, err)
		}
		waitJobDone(t, sched, jobID)
		if err := svc.Render.Saved(ctx, id); err != nil {
			t.Fatal(err)
		}
		tk, err := svc.Takes.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return tk
	}

	// 1. Seed cache with WAV + native words sidecar.
	tk1 := runTake("take-heal-1")
	if len(tk1.Render.Words) != 2 || synthCalls.Load() != 1 || alignCalls.Load() != 0 {
		t.Fatalf("initial render: words=%+v synth=%d align=%d", tk1.Render.Words, synthCalls.Load(), alignCalls.Load())
	}

	chunkDir := filepath.Join(cacheDir, "chunks")
	wavMatches, err := filepath.Glob(filepath.Join(chunkDir, "*.wav"))
	if err != nil || len(wavMatches) != 1 {
		t.Fatalf("expected 1 cached chunk wav, got %v (err=%v)", wavMatches, err)
	}
	sidecar := chunkWordsPath(wavMatches[0])

	// 2. Corrupt .words.json: cache hit must be treated as miss and re-synthesised.
	if err := os.WriteFile(sidecar, []byte("{corrupt-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	tk2 := runTake("take-heal-2")
	if synthCalls.Load() != 2 || alignCalls.Load() != 0 {
		t.Fatalf("corrupt sidecar should re-synthesise without ForcedAligner: synth=%d align=%d", synthCalls.Load(), alignCalls.Load())
	}
	if tk2.Render == nil || len(tk2.Render.Words) != 2 || tk2.Render.Aligner != "neutts-mini-1" {
		t.Fatalf("corrupt sidecar recovery failed: %+v", tk2.Render)
	}
	if got := loadChunkWords(wavMatches[0]); len(got) != 2 {
		t.Fatalf("corrupt sidecar was not healed on disk: %+v", got)
	}

	// 3. Remove .words.json while keeping .wav: must re-synthesise and restore sidecar.
	if err := os.Remove(sidecar); err != nil {
		t.Fatal(err)
	}
	tk3 := runTake("take-heal-3")
	if synthCalls.Load() != 3 || alignCalls.Load() != 0 {
		t.Fatalf("missing sidecar should re-synthesise without ForcedAligner: synth=%d align=%d", synthCalls.Load(), alignCalls.Load())
	}
	if tk3.Render == nil || len(tk3.Render.Words) != 2 || tk3.Render.Aligner != "neutts-mini-1" {
		t.Fatalf("missing sidecar recovery failed: %+v", tk3.Render)
	}
	if got := loadChunkWords(wavMatches[0]); len(got) != 2 {
		t.Fatalf("missing sidecar was not restored on disk: %+v", got)
	}
}

func TestChunkWordsAtomicWriteAndOrphanPrune(t *testing.T) {
	dir := t.TempDir()
	r := &renderer{cacheDir: dir, cacheMax: 1 << 30}
	if err := os.MkdirAll(r.chunkDir(), 0o755); err != nil {
		t.Fatal(err)
	}

	keepWav := filepath.Join(r.chunkDir(), "keep.wav")
	if err := os.WriteFile(keepWav, make([]byte, 128), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []proto.Word{{Text: "Hi", Start: 0.0, End: 0.3}}
	saveChunkWords(keepWav, want)

	if got := loadChunkWords(keepWav); len(got) != 1 || got[0].Text != "Hi" {
		t.Fatalf("loadChunkWords after atomic save = %+v, want %+v", got, want)
	}
	entries, err := os.ReadDir(r.chunkDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".audiosmith-") && strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover atomic temp file: %s", e.Name())
		}
	}

	// Create an orphan .words.json with no corresponding .wav; pruneCache must remove it
	// even when total cache size is below limit.
	orphanSidecar := chunkWordsPath(filepath.Join(r.chunkDir(), "orphan.wav"))
	if err := os.WriteFile(orphanSidecar, []byte(`[{"text":"old","start":0,"end":0.1}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	r.pruneCache()
	if _, err := os.Stat(orphanSidecar); !os.IsNotExist(err) {
		t.Fatalf("expected orphan sidecar to be removed, stat err=%v", err)
	}
	if _, err := os.Stat(chunkWordsPath(keepWav)); err != nil {
		t.Fatalf("expected paired sidecar to remain, stat err=%v", err)
	}
}

func waitJobDone(t *testing.T, sched jobs.Scheduler, id string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		j, err := sched.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if j.State.Terminal() {
			if j.State != jobs.StateSucceeded {
				t.Fatalf("job %s ended in %s: %+v", id, j.State, j.Err)
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("job %s timed out", id)
}
