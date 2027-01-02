package services

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

func TestDialogueRerollParams(t *testing.T) {
	seed0, temp0 := dialogueRerollParams(42, 2, 0)
	if seed0 != 42 || temp0 != nil {
		t.Fatalf("reroll=0: got seed=%d temp=%v, want 42 nil", seed0, temp0)
	}
	wantTemps := []float64{0.64, 0.58, 0.66, 0.62, 0.64}
	seenSeeds := map[int64]bool{42: true}
	for rr := 1; rr <= 5; rr++ {
		seed, temp := dialogueRerollParams(42, 2, rr)
		if seenSeeds[seed] {
			t.Errorf("reroll=%d produced duplicate seed %d", rr, seed)
		}
		seenSeeds[seed] = true
		if temp == nil {
			t.Fatalf("reroll=%d: want non-nil temperature", rr)
		}
		if math.Abs(*temp-wantTemps[rr-1]) > 1e-9 {
			t.Errorf("reroll=%d: got temp=%.2f, want %.2f", rr, *temp, wantTemps[rr-1])
		}
		if *temp < 0.55 || *temp >= 0.75 {
			t.Errorf("reroll=%d: temp %.2f outside safe natural range", rr, *temp)
		}
	}
}

func TestCompilePassesThroughReroll(t *testing.T) {
	doc := NewLongformDoc(core.ProjectStory, "m/kokoro")
	doc.Voice = "v1"
	doc.Lines = []StoryLine{
		{ID: "l1", Text: "First line.", Reroll: 0},
		{ID: "l2", Text: "Second line.", Reroll: 2},
		{ID: "l3", Text: "Third line.", Reroll: 5},
	}
	spec, probs := Compile(&doc, func(ref string) (string, core.Take, bool) {
		return ref, core.Take{Voice: ref}, true
	})
	if len(probs) != 0 {
		t.Fatalf("unexpected problems: %+v", probs)
	}
	if len(spec.Chapters) != 1 || len(spec.Chapters[0].Lines) != 3 {
		t.Fatalf("chapters: %+v", spec.Chapters)
	}
	got := []int{spec.Chapters[0].Lines[0].Reroll, spec.Chapters[0].Lines[1].Reroll, spec.Chapters[0].Lines[2].Reroll}
	if !slices.Equal(got, []int{0, 2, 5}) {
		t.Fatalf("compiled rerolls = %v, want [0 2 5]", got)
	}
}

func TestStoryRerollNonDialogueNoMergeAndCacheHit(t *testing.T) {
	e := newLongformEnv(t, t.TempDir(), false)
	defer e.close()

	type synthCall struct {
		text string
		seed int64
	}
	var mu sync.Mutex
	var calls []synthCall
	e.svc.Longform.render.synth = func() jobs.Executor {
		return jobs.ExecutorFunc(func(_ context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
			var p proto.SynthesizeParams
			if err := json.Unmarshal(job.Params, &p); err != nil {
				return nil, err
			}
			var seed int64
			if p.Seed != nil {
				seed = *p.Seed
			}
			mu.Lock()
			calls = append(calls, synthCall{text: p.Text, seed: seed})
			mu.Unlock()
			buf := dsptest.Sine(24000, 1, 220, -14, 0.8, 0)
			if err := wav.WriteFile(p.Output.Path, buf, wav.Float32, wav.Options{}); err != nil {
				return nil, err
			}
			return json.Marshal(proto.SynthesizeResult{
				Output: p.Output.Path, Model: p.Model, SampleRate: 24000, Channels: 1,
				Frames: int64(buf.Frames()), AudioSeconds: buf.Seconds(), Seconds: 0.01, Seed: p.Seed,
			})
		})
	}
	e.svc.Longform.render.models = func(repo string) ModelInfo { return kokoroInfo(repo) }

	// Two consecutive lines of the same speaker merge when Reroll==0,
	// and split when Reroll>0.
	baseLines := []LineSpec{
		{ID: "1", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "Hello there."}}},
		{ID: "2", Character: "B", Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "Good morning."}}},
		{ID: "3", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "Nice weather today."}}},
		{ID: "4", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "Shall we walk?"}}},
	}
	info := kokoroInfo("m/kokoro")
	if gs := mergeGroups(baseLines, info, false); len(gs) != 1 || !slices.Equal(gs[0], []int{2, 3}) {
		t.Fatalf("baseline mergeGroups = %v, want [[2 3]]", gs)
	}
	rerolledMerge := slices.Clone(baseLines)
	rerolledMerge[2].Reroll = 1
	if gs := mergeGroups(rerolledMerge, info, false); len(gs) != 0 {
		t.Fatalf("mergeGroups with reroll on line 2 = %v, want empty", gs)
	}

	// Render a 3-line chapter, then reroll only line 1: lines 0 & 2 must hit
	// cache and only line 1 synthesises with a fresh seed.
	prod := DefaultStoryProduction()
	prod.NoMerge = true
	spec := LongformSpec{
		Kind: core.ProjectStory, Title: "Solo", Model: "m/kokoro", Lang: "en", Seed: 11,
		Voices: map[string]core.Take{"a": {Voice: "af_heart"}, "b": {Voice: "am_michael"}},
		Chapters: []ChapterSpec{{Lines: []LineSpec{
			{ID: "1", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "Line one."}}},
			{ID: "2", Character: "B", Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "Line two."}}},
			{ID: "3", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "Line three."}}},
		}}},
		Production: prod, Audition: true,
	}
	rr, err := e.svc.Longform.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := e.wait(t, rr.ID); r.State != core.RenderDone {
		t.Fatalf("initial render state = %s", r.State)
	}
	if len(calls) != 3 {
		t.Fatalf("initial render calls = %d, want 3", len(calls))
	}
	origSeed := calls[1].seed

	// Reroll only line 1 (Reroll=1).
	calls = nil
	spec.Chapters[0].Lines[1].Reroll = 1
	rr, err = e.svc.Longform.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := e.wait(t, rr.ID); r.State != core.RenderDone {
		t.Fatalf("reroll=1 render state = %s", r.State)
	}
	if len(calls) != 1 || !strings.Contains(calls[0].text, "Line two") {
		t.Fatalf("reroll=1 calls = %+v, want only Line two", calls)
	}
	seed1 := calls[0].seed
	if seed1 == origSeed {
		t.Fatalf("reroll=1 kept original seed %d", seed1)
	}

	// Reroll line 1 again (Reroll=2): still only 1 synthesis and another seed.
	calls = nil
	spec.Chapters[0].Lines[1].Reroll = 2
	rr, err = e.svc.Longform.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := e.wait(t, rr.ID); r.State != core.RenderDone {
		t.Fatalf("reroll=2 render state = %s", r.State)
	}
	if len(calls) != 1 || calls[0].seed == seed1 || calls[0].seed == origSeed {
		t.Fatalf("reroll=2 calls = %+v, want 1 call with fresh seed (orig=%d, r1=%d)", calls, origSeed, seed1)
	}
}

func setupSoulXRerollEnv(t *testing.T) (*lfEnv, *fakeDialogue, LongformSpec) {
	t.Helper()
	e := newLongformEnv(t, t.TempDir(), false)
	t.Cleanup(e.close)
	fd := &fakeDialogue{said: map[string]string{}}
	r := e.svc.Longform.render
	r.engine, r.recognizer = fd.executor, "m/asr"
	r.models = func(repo string) ModelInfo {
		if repo == "m/soulx" {
			return ModelInfo{Traits: TraitsFor("soulx_podcast", []string{"dialogue", "nonVerbal"}), Revision: "rs"}
		}
		return kokoroInfo(repo)
	}
	refA := filepath.Join(e.dir, "a.wav")
	refB := filepath.Join(e.dir, "b.wav")
	wav.WriteFile(refA, dsptest.Sine(24000, 1, 220, -14, 5, 0), wav.Float32, wav.Options{})
	wav.WriteFile(refB, dsptest.Sine(24000, 1, 300, -14, 5, 0), wav.Float32, wav.Options{})
	prod := DefaultStoryProduction()
	prod.Dialogue, prod.DialogueModel = true, "m/soulx"
	spec := LongformSpec{
		Kind: core.ProjectStory, Title: "播客", Model: "m/kokoro", Lang: "zh", Seed: 19,
		Voices: map[string]core.Take{
			"a": {RefAudio: refA, RefText: "你好，欢迎收听。"},
			"b": {RefAudio: refB, RefText: "今天聊点轻松的。"},
		},
		Chapters: []ChapterSpec{{Lines: []LineSpec{
			{ID: "l0", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "大家好，欢迎来到今天的节目。"}}},
			{ID: "l1", Character: "B", Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "今天的话题特别有意思。"}}},
			{ID: "l2", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "[laughter] 我刚才差点笑喷了。"}}},
			{ID: "l3", Character: "B", Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "快给大家讲讲怎么回事。"}}},
		}}},
		Production: prod, Audition: true,
	}
	return e, fd, spec
}

func TestSoulXDialogueRerollTurnZeroAndMiddle(t *testing.T) {
	e, fd, spec := setupSoulXRerollEnv(t)

	// 1. Initial full-segment render: 1 tts.dialogue call generating all 4 turns.
	rr, err := e.svc.Longform.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := e.wait(t, rr.ID); r.State != core.RenderDone {
		t.Fatalf("initial render state = %s", r.State)
	}
	if len(fd.calls) != 1 || len(fd.calls[0].Turns) != 4 {
		t.Fatalf("initial calls: %d, turns: %d", len(fd.calls), len(fd.calls[0].Turns))
	}
	for i, turn := range fd.calls[0].Turns {
		if len(turn.Codes) != 0 {
			t.Fatalf("initial turn %d unexpectedly carried codes", i)
		}
	}
	baseSeed := *fd.calls[0].Seed

	// Locate cached turn files.
	chunkDir := e.svc.Longform.render.longformChunkDir()
	matches, _ := filepath.Glob(filepath.Join(chunkDir, "*-dlg3-2.wav"))
	if len(matches) != 1 {
		t.Fatalf("expected 1 base cache file for turn 2, got %v", matches)
	}
	prefix := strings.TrimSuffix(matches[0], "-2.wav")

	// 2. Reroll middle turn k=2 (Reroll=1, 2, 3): each must make exactly 1
	// continuation call carrying turns 0..1 codes, rotating temp and seed,
	// leaving turns 0, 1, 3 100% cached.
	seenSeeds := map[int64]bool{baseSeed: true}
	wantTemps := []float64{0.64, 0.58, 0.66}
	for rr := 1; rr <= 3; rr++ {
		prevCalls := len(fd.calls)
		spec.Chapters[0].Lines[2].Reroll = rr
		rec, err := e.svc.Longform.Start(ctx, spec)
		if err != nil {
			t.Fatal(err)
		}
		if r, _ := e.wait(t, rec.ID); r.State != core.RenderDone {
			t.Fatalf("reroll=%d render state = %s", rr, r.State)
		}
		if len(fd.calls) != prevCalls+1 {
			t.Fatalf("reroll=%d on k=2: got %d new dialogue calls, want 1", rr, len(fd.calls)-prevCalls)
		}
		call := fd.calls[len(fd.calls)-1]
		if len(call.Turns) != 3 {
			t.Fatalf("reroll=%d on k=2: got %d turns, want 3 (2 context + 1 target)", rr, len(call.Turns))
		}
		if len(call.Turns[0].Codes) == 0 || len(call.Turns[1].Codes) == 0 || len(call.Turns[2].Codes) != 0 {
			t.Fatalf("reroll=%d on k=2: unexpected codes presence: %v %v %v", rr,
				len(call.Turns[0].Codes), len(call.Turns[1].Codes), len(call.Turns[2].Codes))
		}
		wantSeed, _ := dialogueRerollParams(baseSeed, 2, rr)
		if call.Seed == nil || *call.Seed != wantSeed || seenSeeds[*call.Seed] {
			t.Fatalf("reroll=%d on k=2: seed=%v, want unique %d", rr, call.Seed, wantSeed)
		}
		seenSeeds[*call.Seed] = true
		if call.Temperature == nil || math.Abs(*call.Temperature-wantTemps[rr-1]) > 1e-9 {
			t.Fatalf("reroll=%d on k=2: temp=%v, want %.2f", rr, call.Temperature, wantTemps[rr-1])
		}
		wantFile := filepath.Join(chunkDir, filepath.Base(prefix)+"-2-r"+string(rune('0'+rr))+".wav")
		if fi, err := os.Stat(wantFile); err != nil || fi.Size() <= 44 {
			t.Fatalf("reroll=%d: missing cached wav %s (%v)", rr, wantFile, err)
		}
		if len(dialogueCodes(wantFile)) == 0 {
			t.Fatalf("reroll=%d: missing cached codes for %s", rr, wantFile)
		}
	}

	// 3. Reroll first turn k=0 (Reroll=1) while keeping k=2 at Reroll=3:
	// must make exactly 1 call with 1 turn and no Codes, reusing turns 1, 2-r3, 3.
	prevCalls := len(fd.calls)
	spec.Chapters[0].Lines[0].Reroll = 1
	rec0, err := e.svc.Longform.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := e.wait(t, rec0.ID); r.State != core.RenderDone {
		t.Fatalf("reroll=1 on k=0 render state = %s", r.State)
	}
	if len(fd.calls) != prevCalls+1 {
		t.Fatalf("reroll=1 on k=0: got %d new dialogue calls, want 1", len(fd.calls)-prevCalls)
	}
	call0 := fd.calls[len(fd.calls)-1]
	if len(call0.Turns) != 1 || len(call0.Turns[0].Codes) != 0 {
		t.Fatalf("reroll=1 on k=0: got turns=%+v, want single turn with no codes", call0.Turns)
	}
	wantSeed0, wantTemp0 := dialogueRerollParams(baseSeed, 0, 1)
	if call0.Seed == nil || *call0.Seed != wantSeed0 {
		t.Fatalf("reroll=1 on k=0: seed=%v, want %d", call0.Seed, wantSeed0)
	}
	if call0.Temperature == nil || math.Abs(*call0.Temperature-*wantTemp0) > 1e-9 {
		t.Fatalf("reroll=1 on k=0: temp=%v, want %.2f", call0.Temperature, *wantTemp0)
	}
	// Original turn 0 & turn 2 cache files remain intact alongside rerolled files.
	for _, name := range []string{"-0.wav", "-0-r1.wav", "-2.wav", "-2-r1.wav", "-2-r2.wav", "-2-r3.wav"} {
		if fi, err := os.Stat(prefix + name); err != nil || fi.Size() <= 44 {
			t.Errorf("expected cache file %s to exist", prefix+name)
		}
	}
}

func TestSoulXDialogueRerollProgressReported(t *testing.T) {
	e := newRunnerEnv(t)
	j := e.job(t, "m/soulx-podcast", "incprog", scene...)
	if _, err := e.dr.Run(ctx, j); err != nil {
		t.Fatal(err)
	}
	e.reset()
	j.rerolls = []int{0, 0, 1, 0}
	j.paths[2] = strings.TrimSuffix(j.paths[2], ".wav") + "-r1.wav"
	var reports []jobs.Progress
	j.report = func(pr jobs.Progress) { reports = append(reports, pr) }
	out, err := e.dr.Run(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	if out.cached || len(out.failed) != 0 {
		t.Fatalf("unexpected outcome: %+v", out)
	}
	if len(e.dialogues()) != 1 {
		t.Fatalf("expected 1 continuation call, got %d", len(e.dialogues()))
	}
	if len(reports) == 0 {
		t.Fatal("expected progress reports during incremental reroll")
	}
	if reports[len(reports)-1].Fraction < 1 {
		t.Errorf("last progress fraction = %v, want 1", reports[len(reports)-1].Fraction)
	}
}

func TestOneTrackDialogueRerollChangesKeyAndSeed(t *testing.T) {
	r := &renderer{cacheDir: t.TempDir()}
	r.models = func(repo string) ModelInfo {
		if repo == "m/moss" {
			return ModelInfo{Traits: TraitsFor(FamilyMossTTSD, []string{"dialogue"}), Revision: "rm"}
		}
		return kokoroInfo(repo)
	}
	cr := chapterRenderer{r: r}
	refA := filepath.Join(t.TempDir(), "a.wav")
	refB := filepath.Join(t.TempDir(), "b.wav")
	wav.WriteFile(refA, dsptest.Sine(24000, 1, 220, -14, 5, 0), wav.Float32, wav.Options{})
	wav.WriteFile(refB, dsptest.Sine(24000, 1, 300, -14, 5, 0), wav.Float32, wav.Options{})

	makeSpec := func(rr int) *ChapterParams {
		prod := DefaultStoryProduction()
		prod.Dialogue, prod.DialogueModel = true, "m/moss"
		return &ChapterParams{
			Model: "m/kokoro", Lang: "zh", Seed: 7, Production: prod,
			Voices: map[string]core.Take{
				"a": {RefAudio: refA, RefText: "你好。"},
				"b": {RefAudio: refB, RefText: "你好呀。"},
			},
			Lines: []LineSpec{
				{ID: "1", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "第一句。"}}},
				{ID: "2", Character: "B", Reroll: rr, Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "第二句。"}}},
			},
		}
	}
	planFor := func(p *ChapterParams) *dialogueSeg {
		pg := &chapterProgram{cr: cr, p: p, info: kokoroInfo("m/kokoro"), gaps: gapsOf(p.Production), reported: map[string]bool{}}
		d, err := cr.dialogues(p, pg.take, pg.planOf, pg.planDialogue, pg.lineSteps, nil, pg.info, "", r.model("m/moss"))
		if err != nil {
			t.Fatal(err)
		}
		return d[0].seg
	}
	seg0 := planFor(makeSpec(0))
	seg1 := planFor(makeSpec(1))
	if !seg0.job.oneTrack || !seg1.job.oneTrack {
		t.Fatal("expected oneTrack")
	}
	if seg0.job.key == seg1.job.key || seg0.job.seed == seg1.job.seed {
		t.Errorf("oneTrack reroll must change key and seed: (%s,%d) vs (%s,%d)", seg0.job.key, seg0.job.seed, seg1.job.key, seg1.job.seed)
	}
}

func TestChapterSpecIndexPreservesDialogueCacheKey(t *testing.T) {
	e, fd, spec := setupSoulXRerollEnv(t)
	// Build a 2-chapter story; render both chapters first.
	ch0 := spec.Chapters[0]
	ch1 := ChapterSpec{Title: "Chapter 2", Lines: []LineSpec{
		{ID: "c1l0", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "第二章开始了。"}}},
		{ID: "c1l1", Character: "B", Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "太期待了！"}}},
	}}
	spec.Audition = false
	spec.Chapters = []ChapterSpec{ch0, ch1}
	rrFull, err := e.svc.Longform.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := e.wait(t, rrFull.ID); r.State != core.RenderDone {
		t.Fatalf("full render state = %s", r.State)
	}
	if len(fd.calls) != 2 {
		t.Fatalf("expected 2 dialogue calls (one per chapter), got %d", len(fd.calls))
	}

	// Single-chapter reroll of chapter 1 turn 1 with ChapterSpec.Index=1:
	// must reuse chapter 1 turn 0's cached codes and make only 1 continuation call.
	ch1Reroll := ch1
	ch1Reroll.Index = 1
	ch1Reroll.Lines = slices.Clone(ch1.Lines)
	ch1Reroll.Lines[1].Reroll = 1
	aud := spec
	aud.Audition = true
	aud.Chapters = []ChapterSpec{ch1Reroll}
	rr, err := e.svc.Longform.Start(ctx, aud)
	if err != nil {
		t.Fatal(err)
	}
	got, body := e.wait(t, rr.ID)
	if got.State != core.RenderDone || len(body.Chapters) != 1 {
		t.Fatalf("audition state=%s chapters=%d", got.State, len(body.Chapters))
	}
	if len(fd.calls) != 3 {
		t.Fatalf("expected 1 incremental call (total 3), got %d", len(fd.calls))
	}
	last := fd.calls[2]
	if len(last.Turns) != 2 || len(last.Turns[0].Codes) == 0 || len(last.Turns[1].Codes) != 0 {
		t.Fatalf("chapter 1 reroll did not reuse chapter 1 context codes: %+v", last.Turns)
	}
}
