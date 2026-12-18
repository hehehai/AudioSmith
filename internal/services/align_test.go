package services

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
)

// fakeAlignEngine simulates media.decode and stt.align calls for alignment
// and render integration tests.
type fakeAlignEngine struct {
	mu        sync.Mutex
	calls     []string
	decodes   []proto.DecodeParams
	aligns    []proto.AlignParams
	decodeSec float64
	alignErr  error
	block     bool
}

func (f *fakeAlignEngine) executor(method string) jobs.Executor {
	return jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, report func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		f.mu.Lock()
		f.calls = append(f.calls, method)
		block := f.block
		alignErr := f.alignErr
		decodeSec := f.decodeSec
		f.mu.Unlock()

		if block {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		switch method {
		case proto.MethodMediaDecode:
			var p proto.DecodeParams
			if err := json.Unmarshal(job.Params, &p); err != nil {
				return nil, err
			}
			f.mu.Lock()
			f.decodes = append(f.decodes, p)
			f.mu.Unlock()
			report(jobs.Progress{Stage: "decoding", Fraction: 0.5})
			if decodeSec <= 0 {
				decodeSec = 2.0
			}
			rate := p.SampleRate
			if rate <= 0 {
				rate = AlignRate
			}
			ch := max(p.Channels, 1)
			frames := int(math.Round(decodeSec * float64(rate)))
			buf := dsp.Buffer{Rate: rate, Channels: ch, Samples: make([]float32, frames*ch)}
			if err := wav.WriteFile(p.Output.Path, buf, wav.PCM16, wav.Options{}); err != nil {
				return nil, err
			}
			return json.Marshal(proto.DecodeResult{
				AudioOut: proto.AudioOut{
					Output:       p.Output.Path,
					SampleRate:   rate,
					Channels:     ch,
					Frames:       int64(frames),
					AudioSeconds: decodeSec,
				},
			})
		case proto.MethodSTTAlign:
			var p proto.AlignParams
			if err := json.Unmarshal(job.Params, &p); err != nil {
				return nil, err
			}
			f.mu.Lock()
			f.aligns = append(f.aligns, p)
			f.mu.Unlock()
			report(jobs.Progress{Stage: "aligning", Fraction: 0.5})
			if alignErr != nil {
				return nil, alignErr
			}
			dur := 2.0
			if wf, err := wav.Open(p.Audio); err == nil {
				if wf.Format().Rate > 0 {
					dur = float64(wf.Frames()) / float64(wf.Format().Rate)
				}
				wf.Close()
			}
			wds := fakeEvenWords(p.Text, dur)
			return json.Marshal(proto.AlignResult{
				Model:        p.Model,
				Words:        wds,
				AudioSeconds: dur,
				Seconds:      0.02,
			})
		default:
			return nil, &jobs.Error{Code: proto.CodeBadRequest, Message: "unexpected method " + method}
		}
	})
}

func fakeEvenWords(text string, dur float64) []proto.Word {
	toks := tokenize(text)
	var norms []string
	for _, t := range toks {
		if t.norm != "" {
			norms = append(norms, t.norm)
		}
	}
	if len(norms) == 0 {
		return nil
	}
	step := dur / float64(len(norms))
	out := make([]proto.Word, len(norms))
	for i, w := range norms {
		start := float64(i) * step
		end := start + step*0.9
		out[i] = proto.Word{Text: w, Start: start, End: end}
	}
	return out
}

func writeSilentWAV(t *testing.T, path string, rate int, seconds float64) {
	t.Helper()
	frames := int(math.Round(float64(rate) * seconds))
	buf := dsp.Buffer{Rate: rate, Channels: 1, Samples: make([]float32, frames)}
	if err := wav.WriteFile(path, buf, wav.PCM16, wav.Options{}); err != nil {
		t.Fatalf("writeSilentWAV(%s): %v", path, err)
	}
}

func TestAlignShortWAVAndMarkup(t *testing.T) {
	dir := t.TempDir()
	wavPath := filepath.Join(dir, "sample.wav")
	writeSilentWAV(t, wavPath, 8000, 3.0)

	eng := &fakeAlignEngine{}
	svc := NewAlign(AlignConfig{
		Engine:   eng.executor,
		CacheDir: filepath.Join(dir, "cache"),
		Aligner:  DefaultAlignerRepo,
	})

	var stages []string
	raw := "[voice:Alice] Hello [pause 500ms] [slow]world![/slow]\n\n[sigh] Second [[line|line]]."
	out, err := svc.Run(context.Background(), AlignRequest{
		Audio: wavPath,
		Text:  raw,
	}, func(p jobs.Progress) {
		stages = append(stages, p.Stage)
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(eng.decodes) != 0 {
		t.Fatalf("expected direct WAV without media.decode, got %d decode calls", len(eng.decodes))
	}
	if len(eng.aligns) != 1 {
		t.Fatalf("expected 1 align call, got %d", len(eng.aligns))
	}
	if eng.aligns[0].Language != "en" || out.Language != "en" {
		t.Errorf("language: param=%q out=%q, want en", eng.aligns[0].Language, out.Language)
	}
	if strings.Contains(out.Text, "[") || strings.Contains(out.Text, "]") {
		t.Errorf("markup leaked into cleaned text: %q", out.Text)
	}
	if out.Text != "Hello world!\n\nSecond line." {
		t.Errorf("clean text = %q", out.Text)
	}
	if out.Model != DefaultAlignerRepo {
		t.Errorf("model = %q", out.Model)
	}
	if math.Abs(out.Duration-3.0) > 1e-3 {
		t.Errorf("duration = %v, want 3.0", out.Duration)
	}
	if len(out.Words) != 4 {
		t.Fatalf("words = %+v, want 4", out.Words)
	}
	if len(out.Segments) != 2 || out.Segments[0].Text != "Hello world!" || out.Segments[1].Text != "Second line." {
		t.Fatalf("segments = %+v", out.Segments)
	}
	if len(stages) == 0 || stages[0] != "aligning" {
		t.Errorf("expected aligning progress stage, got %v", stages)
	}
}

func TestAlignNonWAVDecodesAndCleansTemp(t *testing.T) {
	dir := t.TempDir()
	mp3Path := filepath.Join(dir, "clip.mp3")
	if err := os.WriteFile(mp3Path, []byte("fake-mp3-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(dir, "cache")
	eng := &fakeAlignEngine{decodeSec: 4.0}
	svc := NewAlign(AlignConfig{
		Engine:   eng.executor,
		CacheDir: cacheDir,
	})

	out, err := svc.Run(context.Background(), AlignRequest{
		Audio: mp3Path,
		Text:  "你好，世界。今天天气很好。",
	}, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(eng.decodes) != 1 {
		t.Fatalf("expected 1 media.decode call, got %d", len(eng.decodes))
	}
	if eng.decodes[0].SampleRate != AlignRate || eng.decodes[0].Channels != 1 {
		t.Errorf("decode params = %+v, want 16000 Hz mono", eng.decodes[0])
	}
	if out.Language != "zh" {
		t.Errorf("inferred language = %q, want zh", out.Language)
	}
	if len(out.Segments) != 2 || out.Segments[0].Text != "你好，世界。" || out.Segments[1].Text != "今天天气很好。" {
		t.Errorf("segments = %+v", out.Segments)
	}
	if len(out.Words) != 10 {
		t.Errorf("words count = %d, want 10", len(out.Words))
	}
	// Temp decoded WAV must be removed on exit.
	entries, err := os.ReadDir(filepath.Join(cacheDir, "align-tmp"))
	if err == nil && len(entries) != 0 {
		t.Errorf("expected align-tmp cleaned up, found %d files", len(entries))
	}
}

func TestAlignLongAudioEstimatedWindows(t *testing.T) {
	dir := t.TempDir()
	wavPath := filepath.Join(dir, "long.wav")
	// 400 s at 1 kHz PCM16 mono (~800 KB) exceeds AlignSingleMaxSeconds (270 s).
	writeSilentWAV(t, wavPath, 1000, 400.0)

	eng := &fakeAlignEngine{}
	cacheDir := filepath.Join(dir, "cache")
	svc := NewAlign(AlignConfig{
		Engine:   eng.executor,
		CacheDir: cacheDir,
	})

	sentences := []string{
		"Alpha one sentence here.",
		"Bravo two sentence here.",
		"Charlie three sentence here.",
		"Delta four sentence here.",
		"Echo five sentence here.",
		"Foxtrot six sentence here.",
	}
	out, err := svc.Run(context.Background(), AlignRequest{
		Audio: wavPath,
		Text:  strings.Join(sentences, " "),
	}, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(eng.aligns) < 2 {
		t.Fatalf("expected >=2 windowed stt.align calls for 400s audio, got %d", len(eng.aligns))
	}
	if len(out.Words) != 24 {
		t.Fatalf("got %d words, want 24", len(out.Words))
	}
	// Words must span across the full 400s and stay monotonically non-decreasing.
	if out.Words[0].Start > 10 || out.Words[len(out.Words)-1].End < 300 {
		t.Errorf("unexpected word time span: first=%+v last=%+v", out.Words[0], out.Words[len(out.Words)-1])
	}
	for i := 1; i < len(out.Words); i++ {
		if out.Words[i].Start+1e-6 < out.Words[i-1].Start {
			t.Errorf("word %d went backwards: prev=%+v cur=%+v", i, out.Words[i-1], out.Words[i])
		}
	}
	entries, err := os.ReadDir(filepath.Join(cacheDir, "align-tmp"))
	if err == nil && len(entries) != 0 {
		t.Errorf("expected window temp WAVs cleaned up, found %d", len(entries))
	}
}

func TestAlignLongAudioWithChunks(t *testing.T) {
	dir := t.TempDir()
	wavPath := filepath.Join(dir, "long_chunks.wav")
	writeSilentWAV(t, wavPath, 1000, 360.0)

	eng := &fakeAlignEngine{}
	svc := NewAlign(AlignConfig{
		Engine:   eng.executor,
		CacheDir: filepath.Join(dir, "cache"),
	})

	chunks := []core.TakeChunk{
		{Text: "First chunk spoken.", Start: 0, End: 150},
		{Text: "Second chunk spoken.", Start: 150, End: 300},
		{Text: "Third chunk spoken.", Start: 300, End: 360},
	}
	out, err := svc.Run(context.Background(), AlignRequest{
		Audio:  wavPath,
		Text:   "First chunk spoken. Second chunk spoken. Third chunk spoken.",
		Chunks: chunks,
	}, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(eng.aligns) != 2 {
		t.Fatalf("expected 2 chunk-based windows (<=240s each), got %d", len(eng.aligns))
	}
	if eng.aligns[0].Text != "First chunk spoken." || eng.aligns[1].Text != "Second chunk spoken. Third chunk spoken." {
		t.Errorf("unexpected chunk window texts: %q | %q", eng.aligns[0].Text, eng.aligns[1].Text)
	}
	// Second chunk starts at 150s, so its words must be shifted >= 150s.
	if out.Words[3].Start < 149.9 {
		t.Errorf("word in second window not shifted: %+v", out.Words[3])
	}
}

func TestAlignCancelAndLanguageResolve(t *testing.T) {
	dir := t.TempDir()
	wavPath := filepath.Join(dir, "cancel.wav")
	writeSilentWAV(t, wavPath, 8000, 1.0)

	eng := &fakeAlignEngine{block: true}
	svc := NewAlign(AlignConfig{Engine: eng.executor, CacheDir: dir})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := svc.Run(ctx, AlignRequest{Audio: wavPath, Text: "Hello."}, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}

	cases := []struct{ in, text, want string }{
		{"", "こんにちは世界", "ja"},
		{"", "안녕하세요", "ko"},
		{"", "你好世界", "zh"},
		{"", "Hello world", "en"},
		{"zh-Hans-CN", "Hello", "zh"},
		{"Chinese", "Hello", "zh"},
		{"en_US", "你好", "en"},
	}
	for _, c := range cases {
		if got := resolveAlignLanguage(c.in, c.text); got != c.want {
			t.Errorf("resolveAlignLanguage(%q, %q) = %q, want %q", c.in, c.text, got, c.want)
		}
	}
}

func TestExportAlignmentAllFormats(t *testing.T) {
	out := AlignOutput{
		Audio:    "/tmp/demo.wav",
		Text:     "Hello world. Welcome back.",
		Language: "en",
		Model:    DefaultAlignerRepo,
		Duration: 4.5,
		Words: []core.Word{
			{Text: "Hello", Start: 0.1, End: 0.5},
			{Text: "world.", Start: 0.6, End: 1.2},
			{Text: "Welcome", Start: 2.3, End: 2.8},
			{Text: "back.", Start: 2.9, End: 3.5},
		},
		Segments: []core.Segment{
			{
				Start: 0.1, End: 1.2, Text: "Hello world.",
				Words: []core.Word{{Text: "Hello", Start: 0.1, End: 0.5}, {Text: "world.", Start: 0.6, End: 1.2}},
			},
			{
				Start: 2.3, End: 3.5, Text: "Welcome back.",
				Words: []core.Word{{Text: "Welcome", Start: 2.3, End: 2.8}, {Text: "back.", Start: 2.9, End: 3.5}},
			},
		},
	}

	// Verify AlignExportExt for all 6 formats.
	for _, f := range []string{AlignFormatJSON, AlignFormatSRT, AlignFormatVTT, AlignFormatASS, AlignFormatLRC, AlignFormatMD} {
		if ext := AlignExportExt(f); ext != f {
			t.Errorf("AlignExportExt(%q) = %q", f, ext)
		}
	}

	// 1. JSON
	rawJSON, err := ExportAlignment(out, AlignFormatJSON, "Demo Title")
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	var parsed struct {
		Title    string  `json:"title"`
		Text     string  `json:"text"`
		Language string  `json:"language"`
		Model    string  `json:"model"`
		Duration float64 `json:"duration"`
		Words    []struct {
			Text  string  `json:"text"`
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"words"`
		Segments []struct {
			Text  string  `json:"text"`
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(rawJSON, &parsed); err != nil {
		t.Fatalf("JSON unmarshal: %v", err)
	}
	if parsed.Title != "Demo Title" || parsed.Language != "en" || parsed.Model != DefaultAlignerRepo ||
		len(parsed.Words) != 4 || len(parsed.Segments) != 2 || parsed.Duration != 4.5 {
		t.Errorf("unexpected JSON payload: %+v", parsed)
	}

	// 2. SRT
	srt, err := ExportAlignment(out, AlignFormatSRT, "Demo")
	if err != nil {
		t.Fatalf("SRT: %v", err)
	}
	if !strings.Contains(string(srt), "00:00:00,100 --> 00:00:01,200") || !strings.Contains(string(srt), "Welcome back.") {
		t.Errorf("SRT:\n%s", srt)
	}

	// 3. VTT
	vtt, err := ExportAlignment(out, AlignFormatVTT, "Demo")
	if err != nil {
		t.Fatalf("VTT: %v", err)
	}
	if !strings.HasPrefix(string(vtt), "WEBVTT\n") || !strings.Contains(string(vtt), "00:00:02.300 --> 00:00:03.500") {
		t.Errorf("VTT:\n%s", vtt)
	}

	// 4. ASS
	ass, err := ExportAlignment(out, AlignFormatASS, "Demo Title")
	if err != nil {
		t.Fatalf("ASS: %v", err)
	}
	if !strings.Contains(string(ass), "[Script Info]") || !strings.Contains(string(ass), "Title: Demo Title") || !strings.Contains(string(ass), "Dialogue:") {
		t.Errorf("ASS:\n%s", ass)
	}

	// 5. LRC
	lrc, err := ExportAlignment(out, AlignFormatLRC, "Demo Title")
	if err != nil {
		t.Fatalf("LRC: %v", err)
	}
	lrcStr := string(lrc)
	if !strings.Contains(lrcStr, "[ti:Demo Title]\n") || !strings.Contains(lrcStr, "[00:00.10]Hello world.\n") || !strings.Contains(lrcStr, "[00:02.30]Welcome back.\n") {
		t.Errorf("LRC:\n%s", lrcStr)
	}

	// 6. MD
	md, err := ExportAlignment(out, AlignFormatMD, "Demo Title")
	if err != nil {
		t.Fatalf("MD: %v", err)
	}
	mdStr := string(md)
	if !strings.Contains(mdStr, "# Demo Title") || !strings.Contains(mdStr, "[00:00:00] Hello world.") || !strings.Contains(mdStr, "[00:00:02] Welcome back.") {
		t.Errorf("MD:\n%s", mdStr)
	}

	// Unknown format fails cleanly.
	if _, err := ExportAlignment(out, "docx", ""); err == nil {
		t.Error("expected error for unknown format")
	}
}

func TestTakeAlignmentTrimAndChunkFallback(t *testing.T) {
	takeWithWords := core.Take{
		ID:           "t1",
		File:         "t1.wav",
		Text:         "Intro. First line. Second line. Outro.",
		Language:     "en",
		AudioSeconds: 8.0,
		Render: &core.TakeRender{
			Aligner: DefaultAlignerRepo,
			Words: []core.Word{
				{Text: "Intro.", Start: 0.2, End: 0.9},
				{Text: "First", Start: 1.5, End: 2.0},
				{Text: "line.", Start: 2.1, End: 2.8},
				{Text: "Second", Start: 4.0, End: 4.5},
				{Text: "line.", Start: 4.6, End: 5.5},
				{Text: "Outro.", Start: 6.5, End: 7.8},
			},
		},
	}
	if !takeWithWords.HasWords() {
		t.Fatal("expected HasWords() == true")
	}
	// Trim to [1.0, 5.0] -> offset=1.0, maxSeconds=4.0.
	got := TakeAlignment(takeWithWords, 1.0, 4.0)
	if got.Model != DefaultAlignerRepo || math.Abs(got.Duration-4.0) > 1e-6 {
		t.Errorf("meta = %+v", got)
	}
	if len(got.Words) != 4 {
		t.Fatalf("trimmed words = %+v, want 4", got.Words)
	}
	if math.Abs(got.Words[0].Start-0.5) > 1e-6 || math.Abs(got.Words[0].End-1.0) > 1e-6 {
		t.Errorf("first trimmed word = %+v, want [0.5, 1.0]", got.Words[0])
	}
	// Word "line." at [4.6, 5.5] shifted by -1.0 -> [3.6, 4.5] clamped to 4.0.
	if math.Abs(got.Words[3].Start-3.6) > 1e-6 || math.Abs(got.Words[3].End-4.0) > 1e-6 {
		t.Errorf("last trimmed word = %+v, want [3.6, 4.0]", got.Words[3])
	}
	if len(got.Segments) != 2 || got.Segments[0].Text != "First line." || got.Segments[1].Text != "Second line." {
		t.Errorf("trimmed segments = %+v", got.Segments)
	}

	// Fallback to Chunks when Words is empty.
	takeChunksOnly := core.Take{
		ID:           "t2",
		File:         "t2.wav",
		Text:         "Chunk A. Chunk B.",
		Language:     "en",
		AudioSeconds: 6.0,
		Render: &core.TakeRender{
			Chunks: []core.TakeChunk{
				{Text: "Chunk A.", Start: 0.0, End: 2.5},
				{Text: "Chunk B.", Start: 3.0, End: 5.5},
			},
		},
	}
	if takeChunksOnly.HasWords() {
		t.Fatal("expected HasWords() == false")
	}
	fallback := TakeAlignment(takeChunksOnly, 0.5, 0)
	if len(fallback.Words) != 0 {
		t.Errorf("expected no words on chunk fallback, got %d", len(fallback.Words))
	}
	if len(fallback.Segments) != 2 || fallback.Segments[0].Start != 0 || math.Abs(fallback.Segments[0].End-2.0) > 1e-6 ||
		math.Abs(fallback.Segments[1].Start-2.5) > 1e-6 || math.Abs(fallback.Segments[1].End-5.0) > 1e-6 {
		t.Errorf("chunk fallback segments = %+v", fallback.Segments)
	}
}

func TestTakesSaveAlignmentAndSubmitSaveToTake(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	bus := core.NewBus()
	sched := jobs.New(jobs.Options{Store: st.Jobs(), Publish: func(u jobs.Updated) { bus.Publish(u) }})
	eng := &fakeAlignEngine{}
	svc := New(Config{
		Store:     st,
		Bus:       bus,
		Scheduler: sched,
		Engine:    eng.executor,
		Aligner:   DefaultAlignerRepo,
		CacheDir:  filepath.Join(dir, "cache"),
		Async:     func(fn func()) { fn() },
	})
	defer svc.Close(ctx)
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer sched.Close()

	take := core.Take{
		ID:           "take-align-1",
		File:         "take-align-1.wav",
		Text:         "Hello [pause 200ms] world.",
		Model:        "m",
		Language:     "en",
		AudioSeconds: 2.0,
		Render:       &core.TakeRender{Bits: 16, Master: MasterDefault},
	}
	writeSilentWAV(t, filepath.Join(svc.Render.AudioDir(), take.File), 8000, 2.0)
	if _, err := svc.Render.Add(ctx, take); err != nil {
		t.Fatal(err)
	}

	var updated []core.Take
	unsub := core.On(bus, func(ev core.TakeUpdated) {
		updated = append(updated, ev.Take)
	})
	defer unsub()

	// 1. Direct SaveAlignment persistence + TakeUpdated event.
	manualWords := []core.Word{{Text: "Hello", Start: 0.1, End: 0.5}, {Text: "world.", Start: 0.6, End: 1.2}}
	saved, err := svc.Render.SaveAlignment(ctx, take.ID, "custom/aligner", manualWords)
	if err != nil {
		t.Fatalf("SaveAlignment: %v", err)
	}
	if !saved.HasWords() || saved.Render.Aligner != "custom/aligner" || len(saved.Render.Words) != 2 || saved.Render.Master != MasterDefault {
		t.Fatalf("saved take = %+v", saved)
	}
	reloaded, err := svc.Render.Get(ctx, take.ID)
	if err != nil || !reloaded.HasWords() || reloaded.Render.Aligner != "custom/aligner" || len(reloaded.Render.Words) != 2 {
		t.Fatalf("reloaded take = %+v err=%v", reloaded, err)
	}

	// 2. Align.Submit via Scheduler with TakeID + SaveToTake overwrites with aligned result.
	done := make(chan jobs.Job, 1)
	unsubJob := core.On(bus, func(u jobs.Updated) {
		if u.Job.Kind == KindAlign && u.Job.State.Terminal() {
			done <- u.Job
		}
	})
	defer unsubJob()

	_, jobID, err := svc.Align.Submit(ctx, AlignRequest{
		TakeID:     take.ID,
		SaveToTake: true,
	})
	if err != nil {
		t.Fatalf("Align.Submit: %v", err)
	}
	select {
	case j := <-done:
		if j.ID != jobID || j.State != jobs.StateSucceeded {
			t.Fatalf("align job = %+v", j)
		}
		var out AlignOutput
		if err := json.Unmarshal(j.Result, &out); err != nil {
			t.Fatalf("unmarshal align result: %v", err)
		}
		if len(out.Words) != 2 || out.Model != DefaultAlignerRepo {
			t.Errorf("align output = %+v", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for align job")
	}
	after, err := svc.Render.Get(ctx, take.ID)
	if err != nil || !after.HasWords() || after.Render.Aligner != DefaultAlignerRepo || len(after.Render.Words) != 2 {
		t.Fatalf("take after SaveToTake = %+v err=%v", after, err)
	}
	if len(updated) < 2 {
		t.Errorf("expected >=2 TakeUpdated events, got %d", len(updated))
	}
}

func TestRenderAutoAlignSuccessAndFailureFallback(t *testing.T) {
	ctx := context.Background()

	runCase := func(t *testing.T, alignErr error, modelPathErr error) (core.Take, RenderResult) {
		t.Helper()
		dir := t.TempDir()
		st, err := sqlitestore.Open(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })

		bus := core.NewBus()
		sched := jobs.New(jobs.Options{Store: st.Jobs(), Publish: func(u jobs.Updated) { bus.Publish(u) }})
		synth := &fakeSynth{}
		eng := &fakeAlignEngine{alignErr: alignErr}
		svc := New(Config{
			Store:     st,
			Bus:       bus,
			Scheduler: sched,
			Synth:     func() jobs.Executor { return synth },
			Engine:    eng.executor,
			ModelPath: func(_ context.Context, model string) (string, error) {
				if model == DefaultAlignerRepo && modelPathErr != nil {
					return "", modelPathErr
				}
				return "/models/" + model, nil
			},
			Aligner:  DefaultAlignerRepo,
			CacheDir: filepath.Join(dir, "cache"),
			Async:    func(fn func()) { fn() },
		})
		t.Cleanup(func() { svc.Close(ctx) })
		if err := sched.Start(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { sched.Close() })

		done := make(chan jobs.Job, 1)
		unsub := core.On(bus, func(u jobs.Updated) {
			if u.Job.Kind == KindRender && u.Job.State.Terminal() {
				done <- u.Job
			}
		})
		defer unsub()

		takeID := "render-align-take"
		_, err = svc.Takes.Generate(ctx, core.TakeRequest{
			Recipe: core.Take{
				ID:       takeID,
				Text:     "Hello there. General Kenobi!",
				Model:    "tts/model",
				Language: "en",
				Render:   &core.TakeRender{Bits: 16, Align: true},
			},
		})
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		var job jobs.Job
		select {
		case job = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for render job")
		}
		if job.State != jobs.StateSucceeded {
			t.Fatalf("render job did not succeed: state=%s err=%+v", job.State, job.Err)
		}
		if err := svc.Render.Saved(ctx, takeID); err != nil {
			t.Fatalf("Saved: %v", err)
		}
		var rr RenderResult
		if err := json.Unmarshal(job.Result, &rr); err != nil {
			t.Fatalf("unmarshal RenderResult: %v", err)
		}
		tk, err := svc.Takes.Get(ctx, takeID)
		if err != nil {
			t.Fatalf("Get take: %v", err)
		}
		if _, err := os.Stat(svc.Takes.AudioPath(tk)); err != nil {
			t.Fatalf("expected rendered audio file to exist: %v", err)
		}
		return tk, rr
	}

	t.Run("success persists words and aligner", func(t *testing.T) {
		tk, _ := runCase(t, nil, nil)
		if !tk.HasWords() {
			t.Fatalf("expected take to have words: %+v", tk.Render)
		}
		if tk.Render.Aligner != DefaultAlignerRepo || !tk.Render.Align {
			t.Errorf("aligner=%q align=%v", tk.Render.Aligner, tk.Render.Align)
		}
		if len(tk.Render.Words) != 4 {
			t.Errorf("words = %+v, want 4", tk.Render.Words)
		}
		for _, w := range tk.Render.Warnings {
			if w.Code == NoticeAlignSkipped {
				t.Errorf("unexpected NoticeAlignSkipped warning: %+v", w)
			}
		}
	})

	t.Run("aligner missing still saves audio with NoticeAlignSkipped", func(t *testing.T) {
		tk, _ := runCase(t, nil, core.ErrNotDownloaded)
		if tk.HasWords() {
			t.Fatalf("expected no words when aligner missing, got %+v", tk.Render.Words)
		}
		if tk.Render.Aligner != "" {
			t.Errorf("expected empty aligner on skip, got %q", tk.Render.Aligner)
		}
		found := false
		for _, w := range tk.Render.Warnings {
			if w.Code == NoticeAlignSkipped {
				found = true
				if w.Params["reason"] == "" {
					t.Errorf("expected non-empty reason in NoticeAlignSkipped: %+v", w)
				}
			}
		}
		if !found {
			t.Fatalf("expected NoticeAlignSkipped warning, got %+v", tk.Render.Warnings)
		}
	})

	t.Run("aligner engine failure still saves audio with NoticeAlignSkipped", func(t *testing.T) {
		tk, _ := runCase(t, &jobs.Error{Code: proto.CodeOOM, Message: "aligner out of memory"}, nil)
		if tk.HasWords() {
			t.Fatalf("expected no words on failure")
		}
		found := false
		for _, w := range tk.Render.Warnings {
			if w.Code == NoticeAlignSkipped && strings.Contains(w.Params["reason"], "out of memory") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected NoticeAlignSkipped with oom reason, got %+v", tk.Render.Warnings)
		}
	})
}
