package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
)

func TestStripMusicLyricsTags(t *testing.T) {
	raw := "[Intro]\n\n[Verse 1]\nHello midnight rain\n[Pre-Chorus] Running through the glow\n[Chorus]\nSing it loud tonight\n[Guitar Solo]\n[Bridge]\nHold on to the light\n[Outro]\n[主歌]\n星光洒满夜空\n[副歌]\n一起唱到天亮"
	got := StripMusicLyricsTags(raw)
	for _, banned := range []string{"[Intro]", "[Verse", "[Pre-Chorus]", "[Chorus]", "[Guitar Solo]", "[Bridge]", "[Outro]", "[主歌]", "[副歌]"} {
		if strings.Contains(got, banned) {
			t.Errorf("stripped lyrics still contain %q: %q", banned, got)
		}
	}
	for _, want := range []string{"Hello midnight rain", "Running through the glow", "Sing it loud tonight", "Hold on to the light", "星光洒满夜空", "一起唱到天亮"} {
		if !strings.Contains(got, want) {
			t.Errorf("stripped lyrics missing %q: %q", want, got)
		}
	}
	if StripMusicLyricsTags("[Intro]\n[Outro]\n  ") != "" {
		t.Errorf("tag-only lyrics should strip to empty")
	}
}

func makeFakeAlignExecutor(calls *atomic.Int32, lastText *atomic.Value, failErr func() error) jobs.Executor {
	return jobs.ExecutorFunc(func(_ context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		var p proto.AlignParams
		if err := json.Unmarshal(job.Params, &p); err != nil {
			return nil, err
		}
		if calls != nil {
			calls.Add(1)
		}
		if lastText != nil {
			lastText.Store(p.Text)
		}
		if failErr != nil {
			if err := failErr(); err != nil {
				return nil, err
			}
		}
		fields := strings.Fields(p.Text)
		var words []proto.Word
		t0 := 0.2
		for _, f := range fields {
			words = append(words, proto.Word{Text: f, Start: t0, End: t0 + 0.15})
			t0 += 0.2
		}
		return json.Marshal(proto.AlignResult{Words: words, AudioSeconds: t0, Model: p.Model})
	})
}

func TestLongformAlignWordsDefaultOnAndGracefulSkip(t *testing.T) {
	if DefaultProduction().AlignWords || DefaultStoryProduction().AlignWords || NewLongformDoc(core.ProjectStory, "m").Production.AlignWords || NewLongformDoc(core.ProjectAudiobook, "m").Production.AlignWords {
		t.Fatal("Production.AlignWords must default to false")
	}

	dir := t.TempDir()
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	bus := core.NewBus()
	sched := jobs.New(jobs.Options{Store: st.Jobs(), Publish: func(u jobs.Updated) { bus.Publish(u) }, RetryDelay: func(int) time.Duration { return time.Millisecond }})

	var alignCalls atomic.Int32
	var failMode atomic.Int32 // 0 = ok, 1 = missing model, 2 = engine error
	alignExec := makeFakeAlignExecutor(&alignCalls, nil, func() error {
		if failMode.Load() == 2 {
			return &jobs.Error{Code: proto.CodeInternal, Message: "align oom"}
		}
		return nil
	})
	synth := &fakeSynth{}
	svc := New(Config{
		Store: st, Bus: bus, Scheduler: sched, CacheDir: filepath.Join(dir, "cache"),
		Synth: func() jobs.Executor { return synth },
		Engine: func(m string) jobs.Executor {
			if m == proto.MethodSTTAlign {
				return alignExec
			}
			return nil
		},
		Aligner: DefaultAlignerRepo,
		ModelPath: func(_ context.Context, m string) (string, error) {
			if m == DefaultAlignerRepo && failMode.Load() == 1 {
				return "", fmt.Errorf("%s: %w", m, core.ErrNotDownloaded)
			}
			return "/models/" + m, nil
		},
		Models: kokoroInfo,
	})
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sched.Close(); svc.Close(ctx); st.Close() })

	waitRender := func(id string) (core.Render, RenderBody) {
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			r, b, err := svc.Longform.Get(ctx, id)
			if err == nil && r.State != core.RenderRunning {
				return r, b
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("render %s timed out", id)
		return core.Render{}, RenderBody{}
	}

	// 1. Default off: no stt.align call, no words.
	spOff := storySpec()
	spOff.Production.AlignWords = false
	rOff, err := svc.Longform.Start(ctx, spOff)
	if err != nil {
		t.Fatal(err)
	}
	rOff, bOff := waitRender(rOff.ID)
	if rOff.State != core.RenderDone {
		t.Fatalf("off render state %s", rOff.State)
	}
	if alignCalls.Load() != 0 || RenderHasWords(bOff) {
		t.Fatalf("default off should not align: calls=%d hasWords=%v", alignCalls.Load(), RenderHasWords(bOff))
	}

	// 2. AlignWords on: 2 chapters aligned, chapter 2 words shifted by chapter 2 offset, all formats export cleanly.
	spOn := storySpec()
	spOn.Production.AlignWords = true
	rOn, err := svc.Longform.Start(ctx, spOn)
	if err != nil {
		t.Fatal(err)
	}
	rOn, bOn := waitRender(rOn.ID)
	if rOn.State != core.RenderDone {
		t.Fatalf("aligned render state %s", rOn.State)
	}
	if alignCalls.Load() != 2 {
		t.Fatalf("expected 2 chapter align calls, got %d", alignCalls.Load())
	}
	if !RenderHasWords(bOn) || len(bOn.Words) == 0 || bOn.Aligner != DefaultAlignerRepo {
		t.Fatalf("expected persisted words & aligner, got words=%d aligner=%q", len(bOn.Words), bOn.Aligner)
	}
	if len(bOn.Chapters) != 2 || len(bOn.Chapters[0].Words) == 0 || len(bOn.Chapters[1].Words) == 0 {
		t.Fatalf("expected per-chapter words: %+v", bOn.Chapters)
	}
	ch2Start := bOn.Output.Chapters[1].Start
	lastWord := bOn.Words[len(bOn.Words)-1]
	if lastWord.Start < ch2Start {
		t.Fatalf("chapter 2 words should be shifted by >= %.3f, got lastWord=%+v", ch2Start, lastWord)
	}
	if _, err := os.Stat(bOn.Chapters[0].File + ".words.json"); err != nil {
		t.Fatalf("expected read-along words sidecar: %v", err)
	}
	al := RenderAlignment(rOn, bOn)
	for _, fmtID := range []string{AlignFormatSRT, AlignFormatVTT, AlignFormatASS, AlignFormatLRC, AlignFormatJSON} {
		data, err := ExportAlignment(al, fmtID, rOn.Title)
		if err != nil || len(data) == 0 {
			t.Errorf("ExportAlignment(%s) failed: err=%v len=%d", fmtID, err, len(data))
		}
	}

	// 3. Missing aligner model: audio still succeeds, NoticeAlignSkipped recorded.
	failMode.Store(1)
	spMiss := storySpec()
	spMiss.Production.AlignWords = true
	rMiss, err := svc.Longform.Start(ctx, spMiss)
	if err != nil {
		t.Fatal(err)
	}
	rMiss, bMiss := waitRender(rMiss.ID)
	if rMiss.State != core.RenderDone || bMiss.Output == nil || bMiss.Output.Book == "" {
		t.Fatalf("missing aligner must not fail longform audio: state=%s err=%+v", rMiss.State, bMiss.Error)
	}
	if LongformAlignWarning(bMiss) == "" {
		t.Fatalf("expected NoticeAlignSkipped warning on missing aligner, got warnings=%+v", bMiss.Warnings)
	}

	// 4. Engine align failure: audio still succeeds, NoticeAlignSkipped mentions reason.
	failMode.Store(2)
	spErr := storySpec()
	spErr.Production.AlignWords = true
	rErr, err := svc.Longform.Start(ctx, spErr)
	if err != nil {
		t.Fatal(err)
	}
	rErr, bErr := waitRender(rErr.ID)
	if rErr.State != core.RenderDone {
		t.Fatalf("align engine failure must not fail longform audio: state=%s", rErr.State)
	}
	if warn := LongformAlignWarning(bErr); !strings.Contains(warn, "align oom") {
		t.Fatalf("expected NoticeAlignSkipped with 'align oom', got %q", warn)
	}
}

func TestMusicAlignWordsDefaultOnInstrumentalAndGracefulSkip(t *testing.T) {
	dir := t.TempDir()
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	bus := core.NewBus()
	var alignCalls atomic.Int32
	var lastText atomic.Value
	var failMode atomic.Int32 // 0 = ok, 1 = missing model, 2 = engine error

	alignExec := makeFakeAlignExecutor(&alignCalls, &lastText, func() error {
		if failMode.Load() == 2 {
			return &jobs.Error{Code: proto.CodeInternal, Message: "align failed"}
		}
		return nil
	})
	runner := &fakeMusicRunner{fn: func(_ context.Context, req music.Request, _ func(music.Progress)) (music.Result, error) {
		writeMusicToneWAV(t, req.OutPath, 48000, 1.5)
		return music.Result{OutPath: req.OutPath, Duration: 1.5, SampleRate: 48000, Channels: 2, GenSeconds: 0.2}, nil
	}}
	svc := New(Config{
		Store: st, Bus: bus, CacheDir: filepath.Join(dir, "cache"),
		Engine: func(m string) jobs.Executor {
			if m == proto.MethodSTTAlign {
				return alignExec
			}
			return nil
		},
		Aligner: DefaultAlignerRepo,
		ModelPath: func(_ context.Context, m string) (string, error) {
			if m == DefaultAlignerRepo && failMode.Load() == 1 {
				return "", fmt.Errorf("%s: %w", m, core.ErrNotDownloaded)
			}
			return "/models/" + m, nil
		},
		MusicModels: func(context.Context) ([]MusicModelInfo, error) {
			return []MusicModelInfo{{ID: "ace-step-1.5-turbo-gguf", Name: "ACE-Step", Repo: "ace/repo", Downloaded: true, Snapshot: "/m/ace", Recommended: true}}, nil
		},
		MusicRunner: func(MusicModelInfo) music.Runner { return runner },
	})
	t.Cleanup(func() { svc.Close(ctx); st.Close() })

	lyrics := "[Verse 1]\nStars shine bright\n[Chorus]\nDance all night"

	// 1. Default off: no alignment.
	tkOff, err := svc.Music.Generate(ctx, MusicRequest{Prompt: "synth pop", Lyrics: lyrics, Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if alignCalls.Load() != 0 || tkOff.HasWords() {
		t.Fatalf("default off should not align: calls=%d hasWords=%v", alignCalls.Load(), tkOff.HasWords())
	}

	// 2. AlignWords on + vocal lyrics: strips section tags, saves Words & Aligner in store.
	tkOn, err := svc.Music.Generate(ctx, MusicRequest{Prompt: "synth pop", Lyrics: lyrics, Language: "en", AlignWords: true})
	if err != nil {
		t.Fatal(err)
	}
	if alignCalls.Load() != 1 || !tkOn.HasWords() || tkOn.Render.Aligner != DefaultAlignerRepo {
		t.Fatalf("expected aligned music take: calls=%d render=%+v", alignCalls.Load(), tkOn.Render)
	}
	gotText, _ := lastText.Load().(string)
	if strings.Contains(gotText, "[Verse") || strings.Contains(gotText, "[Chorus]") || !strings.Contains(gotText, "Stars shine bright") {
		t.Fatalf("aligner should receive stripped lyrics, got %q", gotText)
	}
	stored, err := svc.Takes.Get(ctx, tkOn.ID)
	if err != nil || !stored.HasWords() {
		t.Fatalf("alignment not persisted to takes store: err=%v take=%+v", err, stored)
	}
	lrcData, err := ExportAlignment(TakeAlignment(stored, 0, 0), AlignFormatLRC, stored.Text)
	if err != nil || !strings.Contains(string(lrcData), "Stars") {
		t.Fatalf("music LRC export failed: err=%v data=%q", err, string(lrcData))
	}

	// 3. Instrumental ignores AlignWords cleanly without warning.
	tkInst, err := svc.Music.Generate(ctx, MusicRequest{Prompt: "piano", Lyrics: lyrics, Instrumental: true, AlignWords: true})
	if err != nil {
		t.Fatal(err)
	}
	if alignCalls.Load() != 1 || tkInst.HasWords() || len(tkInst.Render.Warnings) != 0 {
		t.Fatalf("instrumental should skip align without warning: calls=%d render=%+v", alignCalls.Load(), tkInst.Render)
	}

	// 4. Missing aligner model: music audio still saved, NoticeAlignSkipped appended.
	failMode.Store(1)
	tkMiss, err := svc.Music.Generate(ctx, MusicRequest{Prompt: "synth pop", Lyrics: lyrics, Language: "en", AlignWords: true})
	if err != nil {
		t.Fatalf("missing aligner must not fail music audio: %v", err)
	}
	if tkMiss.HasWords() || len(tkMiss.Render.Warnings) == 0 || tkMiss.Render.Warnings[0].Code != NoticeAlignSkipped {
		t.Fatalf("expected NoticeAlignSkipped warning, got %+v", tkMiss.Render)
	}

	// 5. Engine failure: music audio still saved, NoticeAlignSkipped records reason.
	failMode.Store(2)
	tkErr, err := svc.Music.Generate(ctx, MusicRequest{Prompt: "synth pop", Lyrics: lyrics, Language: "en", AlignWords: true})
	if err != nil {
		t.Fatalf("align error must not fail music audio: %v", err)
	}
	if len(tkErr.Render.Warnings) == 0 || tkErr.Render.Warnings[0].Code != NoticeAlignSkipped || !strings.Contains(tkErr.Render.Warnings[0].Params["reason"], "align failed") {
		t.Fatalf("expected NoticeAlignSkipped with 'align failed', got %+v", tkErr.Render)
	}
}

func TestDubAlignWordsDefaultOnExportAndGracefulSkip(t *testing.T) {
	if dub.DefaultSettings().AlignWords {
		t.Fatal("dub.DefaultSettings().AlignWords must default to false")
	}

	// 1. Default off: Track.Words empty, default SRT works, JSON export returns DubCodeNotAligned.
	eOff := newDubEnv(t, 2)
	pOff := eOff.create(t, func(p *dub.Project) {
		p.Targets = []string{"es"}
		p.Settings.AlignWords = false
	})
	pOff = eOff.run(t, pOff.ID, RunRequest{Through: dub.StageMix})
	trOff := pOff.Track("es")
	if trOff.File == "" || len(trOff.Words) != 0 {
		t.Fatalf("default off dub track: file=%q words=%d", trOff.File, len(trOff.Words))
	}
	_, err := eOff.dubs.Export(ctx, ExportRequest{Dub: pOff.ID, Format: dub.ExportJSON, Lang: "es", Output: filepath.Join(t.TempDir(), "out.json")}, nil)
	var je *jobs.Error
	if !errors.As(err, &je) || je.Code != DubCodeNotAligned {
		t.Fatalf("unaligned JSON export: got %v, want %s", err, DubCodeNotAligned)
	}

	// 2. AlignWords on: persists track & per-line words, supports word-level SRT/VTT/ASS + LRC/JSON without breaking default SRT.
	eOn := newDubEnv(t, 2)
	pOn := eOn.create(t, func(p *dub.Project) {
		p.Targets = []string{"es"}
		p.Settings.AlignWords = true
	})
	pOn = eOn.run(t, pOn.ID, RunRequest{Through: dub.StageMix})
	trOn := pOn.Track("es")
	if trOn.File == "" || trOn.Speech == "" {
		t.Fatalf("aligned dub track missing audio: %+v", trOn)
	}
	if len(trOn.Words) == 0 || trOn.Aligner == "" {
		t.Fatalf("expected aligned words on dub track, got words=%d aligner=%q warn=%q", len(trOn.Words), trOn.Aligner, trOn.AlignWarning)
	}
	if !DubTrackHasWords(pOn, "es") {
		t.Fatal("DubTrackHasWords should be true")
	}

	outDir := t.TempDir()
	// Default segment-based SRT stays intact.
	segSRT := filepath.Join(outDir, "seg.srt")
	if _, err := eOn.dubs.Export(ctx, ExportRequest{Dub: pOn.ID, Format: dub.ExportSRT, Lang: "es", Output: segSRT}, nil); err != nil {
		t.Fatalf("segment SRT export: %v", err)
	}
	// Word-level SRT, VTT, ASS, LRC, JSON all succeed.
	for _, tc := range []struct {
		fmtID string
		word  bool
		name  string
	}{
		{dub.ExportSRT, true, "word.srt"},
		{dub.ExportVTT, true, "word.vtt"},
		{dub.ExportASS, true, "word.ass"},
		{dub.ExportLRC, false, "word.lrc"},
		{dub.ExportJSON, false, "word.json"},
	} {
		dst := filepath.Join(outDir, tc.name)
		res, err := eOn.dubs.Export(ctx, ExportRequest{Dub: pOn.ID, Format: tc.fmtID, Lang: "es", WordTimestamps: tc.word, Output: dst}, nil)
		if err != nil || res.Bytes == 0 {
			t.Errorf("dub export %s (word=%v) failed: err=%v res=%+v", tc.fmtID, tc.word, err, res)
		}
	}
	assData, _ := os.ReadFile(filepath.Join(outDir, "word.ass"))
	if !strings.Contains(string(assData), `{\kf`) {
		t.Errorf("expected karaoke \\kf tags in word-level ASS: %s", string(assData))
	}
	jsonData, _ := os.ReadFile(filepath.Join(outDir, "word.json"))
	if !strings.Contains(string(jsonData), `"words"`) {
		t.Errorf("expected words array in dub JSON export: %s", string(jsonData))
	}

	// 3. Missing aligner model during mix: dubbed audio still succeeds, DubWarnAlignSkipped + AlignWarning recorded.
	eMiss := newDubEnv(t, 2)
	pMiss := eMiss.create(t, func(p *dub.Project) {
		p.Targets = []string{"es"}
		p.Settings.AlignWords = true
	})
	// Run through synthesize first, then mark aligner not downloaded before mix.
	pMiss = eMiss.run(t, pMiss.ID, RunRequest{Through: dub.StageSynthesize})
	eMiss.mu.Lock()
	eMiss.notDown = append(eMiss.notDown, "align")
	eMiss.mu.Unlock()
	pMiss = eMiss.run(t, pMiss.ID, RunRequest{Through: dub.StageMix})
	trMiss := pMiss.Track("es")
	if trMiss.File == "" || trMiss.Speech == "" {
		t.Fatalf("missing aligner must not fail dub audio: %+v", trMiss)
	}
	if trMiss.AlignWarning == "" {
		t.Fatalf("expected Track.AlignWarning when aligner missing, got %+v", trMiss)
	}
	stMix := pMiss.Stages[dub.StageKey(dub.StageMix, "es")]
	foundWarn := false
	for _, w := range stMix.Warnings {
		if w == DubWarnAlignSkipped {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("expected %s in mix stage warnings, got %+v", DubWarnAlignSkipped, stMix.Warnings)
	}
}
