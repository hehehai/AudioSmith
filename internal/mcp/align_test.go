package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
)

type alignFake struct {
	*fake
	alignCalls      int
	skipRenderAlign bool
}

func newAlignFake(t *testing.T) *alignFake {
	t.Helper()
	af := &alignFake{fake: newFake(t)}
	af.sched.Register(services.KindRender, jobs.ExecutorFunc(af.renderWithAlign))
	af.sched.Register(services.KindAlign, jobs.ExecutorFunc(af.runAlign))
	return af
}

func (f *alignFake) Take(ctx context.Context, id string) (core.Take, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.takes[id]
	if !ok {
		return t, fmt.Errorf("take %s: %w", id, core.ErrNotFound)
	}
	return t, nil
}

func (f *alignFake) Generate(ctx context.Context, req api.SpeakRequest) (core.Take, string, error) {
	f.mu.Lock()
	f.generated = append(f.generated, req)
	f.mu.Unlock()
	t := core.Take{
		ID:     req.ID,
		Text:   req.Text,
		Model:  req.Model.Repo,
		File:   req.ID + ".wav",
		Render: &core.TakeRender{Align: req.Align},
	}
	p, _ := json.Marshal(services.RenderParams{Take: t, Output: f.TakeAudio(t), Stream: true})
	id, err := f.sched.Submit(ctx, jobs.Spec{Kind: services.KindRender, Lane: jobs.LaneGPU, Params: p, Owner: "take:" + req.ID})
	return t, id, err
}

func (f *alignFake) renderWithAlign(ctx context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
	var p services.RenderParams
	json.Unmarshal(job.Params, &p)
	buf := dsp.New(24000, 1, 24000)
	for i := range buf.Samples {
		buf.Samples[i] = float32(0.2 * math.Sin(float64(i)/10))
	}
	os.MkdirAll(filepath.Dir(p.Output), 0o755)
	if err := wav.WriteFile(p.Output, buf, wav.PCM16, wav.Options{}); err != nil {
		return nil, err
	}
	t := p.Take
	t.CreatedAt, t.AudioSeconds = time.Now(), 1.0
	render := core.TakeRender{}
	if t.Render != nil {
		render = *t.Render
	}
	if render.Align {
		f.mu.Lock()
		skip := f.skipRenderAlign
		f.mu.Unlock()
		if skip {
			render.Warnings = append(render.Warnings, core.TakeNotice{
				Code:   services.NoticeAlignSkipped,
				Params: map[string]string{"code": "model_not_downloaded", "reason": "aligner not downloaded"},
			})
		} else {
			render.Aligner = services.DefaultAlignerRepo
			render.Words = makeFakeWords(t.Text, 1.0)
		}
	}
	t.Render = &render
	f.mu.Lock()
	f.takes[t.ID] = t
	f.mu.Unlock()
	return json.Marshal(services.RenderResult{
		Output: p.Output, SampleRate: 24000, Channels: 1, Frames: 24000,
		AudioSeconds: 1.0, Seconds: 0.05, Seed: 7, Render: render,
	})
}

func (f *alignFake) Align(ctx context.Context, req services.AlignRequest) (string, error) {
	p, _ := json.Marshal(req)
	return f.sched.Submit(ctx, jobs.Spec{Kind: services.KindAlign, Lane: jobs.LaneGPU, Params: p, Owner: services.AlignOwner + req.ID})
}

func (f *alignFake) runAlign(ctx context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
	var req services.AlignRequest
	json.Unmarshal(job.Params, &req)
	f.mu.Lock()
	f.alignCalls++
	f.mu.Unlock()
	words := makeFakeWords(req.Text, 1.2)
	out := services.AlignOutput{
		Audio:    req.Audio,
		Text:     req.Text,
		Language: firstNonEmpty(req.Language, "en"),
		Model:    services.DefaultAlignerRepo,
		Duration: 1.2,
		Seconds:  0.03,
		Words:    words,
		Segments: []core.Segment{{Start: 0, End: 1.2, Text: req.Text, Words: words}},
	}
	if req.TakeID != "" && req.SaveToTake {
		f.mu.Lock()
		if t, ok := f.takes[req.TakeID]; ok {
			r := core.TakeRender{}
			if t.Render != nil {
				r = *t.Render
			}
			r.Aligner = out.Model
			r.Words = words
			t.Render = &r
			f.takes[req.TakeID] = t
		}
		f.mu.Unlock()
	}
	return json.Marshal(out)
}

func makeFakeWords(text string, dur float64) []core.Word {
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return nil
	}
	step := dur / float64(len(parts))
	out := make([]core.Word, len(parts))
	for i, w := range parts {
		out[i] = core.Word{Text: w, Start: float64(i) * step, End: float64(i+1) * step}
	}
	return out
}

func serveAlign(t *testing.T, f *alignFake) (*Server, *api.Server, *httptest.Server) {
	t.Helper()
	a := api.New(api.Options{Backend: f, Sched: f.sched, Bus: f.bus, Version: "1.0", Logf: t.Logf})
	m := New(Options{API: a, Backend: f, Version: "1.0"})
	a.MountMCP(m.Handler())
	ts := httptest.NewServer(a.Handler())
	t.Cleanup(func() {
		ts.Close()
		a.Close(context.Background())
	})
	return m, a, ts
}

func TestMCPGenerateSpeechWithAlignAndSubtitles(t *testing.T) {
	f := newAlignFake(t)
	_, _, ts := serveAlign(t, f)
	cs := connect(t, ts.URL, "claude-code", nil)

	// 1. generate_speech with subtitle_format implies align: true and saves companion .srt
	res := call(t, cs, "generate_speech", map[string]any{
		"text":            "Hello aligned speech.",
		"output":          "file",
		"filename":        "demo",
		"subtitle_format": "srt",
	})
	if res.IsError {
		t.Fatalf("generate_speech: %s", textOf(res))
	}
	var sp speechOut
	if err := json.Unmarshal([]byte(textOf(res)), &sp); err != nil {
		t.Fatal(err)
	}
	if !sp.Aligned || sp.WordCount != 3 || len(sp.Words) != 3 {
		t.Fatalf("expected aligned words, got %+v", sp)
	}
	if !strings.Contains(sp.Subtitle, "Hello aligned speech.") || !strings.Contains(sp.Subtitle, "-->") {
		t.Fatalf("subtitle = %q", sp.Subtitle)
	}
	if sp.SubtitleFile == "" || filepath.Ext(sp.SubtitleFile) != ".srt" || filepath.Dir(sp.SubtitleFile) != filepath.Dir(sp.File) {
		t.Fatalf("subtitle_file=%q file=%q", sp.SubtitleFile, sp.File)
	}
	if data, err := os.ReadFile(sp.SubtitleFile); err != nil || !strings.Contains(string(data), "Hello aligned speech.") {
		t.Fatalf("read subtitle_file: %v %q", err, string(data))
	}

	// 2. list_takes shows aligned=true and word_count=3
	res = call(t, cs, "list_takes", map[string]any{"take_id": sp.TakeID})
	if res.IsError {
		t.Fatalf("list_takes: %s", textOf(res))
	}
	var lt struct {
		Takes []takeOut `json:"takes"`
	}
	json.Unmarshal([]byte(textOf(res)), &lt)
	if len(lt.Takes) != 1 || !lt.Takes[0].Aligned || lt.Takes[0].WordCount != 3 {
		t.Fatalf("list_takes = %+v", lt)
	}

	// 3. get_take_timestamps reads saved timestamps in VTT and writes file when save=true
	res = call(t, cs, "get_take_timestamps", map[string]any{"take_id": sp.TakeID, "format": "vtt", "save": true})
	if res.IsError {
		t.Fatalf("get_take_timestamps: %s", textOf(res))
	}
	var tsOut alignOut
	json.Unmarshal([]byte(textOf(res)), &tsOut)
	if tsOut.TakeID != sp.TakeID || tsOut.WordCount != 3 || !strings.Contains(tsOut.Formatted, "WEBVTT") || tsOut.File == "" {
		t.Fatalf("get_take_timestamps = %+v", tsOut)
	}
	if _, err := os.Stat(tsOut.File); err != nil {
		t.Fatalf("saved vtt missing: %v", err)
	}
	if f.alignCalls != 0 {
		t.Fatalf("get_take_timestamps should not run aligner, got %d calls", f.alignCalls)
	}

	// 4. When render alignment is skipped, generate_speech still succeeds with align_warning
	f.mu.Lock()
	f.skipRenderAlign = true
	f.mu.Unlock()
	res = call(t, cs, "generate_speech", map[string]any{"text": "Fallback audio.", "output": "file", "align": true})
	if res.IsError {
		t.Fatalf("skipped align generate_speech: %s", textOf(res))
	}
	sp = speechOut{}
	json.Unmarshal([]byte(textOf(res)), &sp)
	if sp.Aligned || sp.File == "" || !strings.Contains(sp.AlignWarning, "model_not_downloaded") {
		t.Fatalf("expected align_warning, got %+v", sp)
	}
}

func TestMCPAlignAudioAndSecurity(t *testing.T) {
	f := newAlignFake(t)
	_, a, ts := serveAlign(t, f)
	cs := connect(t, ts.URL, "claude-code", nil)

	// Tool annotations: get_take_timestamps can write files (save: true) so it is not read-only;
	// align_audio can overwrite take timestamps and write files so it is destructive.
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]*sdk.Tool{}
	for _, tl := range tools.Tools {
		by[tl.Name] = tl
	}
	if by["get_take_timestamps"].Annotations.ReadOnlyHint || by["get_take_timestamps"].Annotations.IdempotentHint {
		t.Errorf("get_take_timestamps annotations should not be read-only/idempotent: %+v", by["get_take_timestamps"].Annotations)
	}
	if a := by["align_audio"].Annotations; a.ReadOnlyHint || a.DestructiveHint == nil || !*a.DestructiveHint {
		t.Errorf("align_audio should be non-readonly and destructive: %+v", a)
	}

	// 1. align_audio on a local file with format=lrc and save=true
	wavPath := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(wavPath, []byte("RIFFfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := call(t, cs, "align_audio", map[string]any{
		"file":   wavPath,
		"text":   "Align this file.",
		"format": "lrc",
		"save":   true,
	})
	if res.IsError {
		t.Fatalf("align_audio file: %s", textOf(res))
	}
	var out alignOut
	json.Unmarshal([]byte(textOf(res)), &out)
	if out.WordCount != 3 || !strings.Contains(out.Formatted, "[00:00.00]") || filepath.Ext(out.File) != ".lrc" {
		t.Fatalf("align_audio file out = %+v", out)
	}

	// 2. align_audio on an existing take: fresh -> cached -> force
	f.mu.Lock()
	f.takes["t1"] = core.Take{ID: "t1", Text: "Two words.", Model: "kokoro", File: "t1.wav", CreatedAt: time.Now()}
	f.mu.Unlock()
	if r := call(t, cs, "get_take_timestamps", map[string]any{"take_id": "t1"}); !r.IsError || !strings.HasPrefix(textOf(r), api.CodeNotAligned+":") {
		t.Fatalf("expected not_aligned before align: %s", textOf(r))
	}

	res = call(t, cs, "align_audio", map[string]any{"take_id": "t1", "format": "md"})
	if res.IsError {
		t.Fatalf("align_audio take: %s", textOf(res))
	}
	out = alignOut{}
	json.Unmarshal([]byte(textOf(res)), &out)
	if out.TakeID != "t1" || out.WordCount != 2 || out.Cached || !strings.Contains(out.Formatted, "Two words.") {
		t.Fatalf("align_audio take out = %+v", out)
	}
	callsAfterFirst := f.alignCalls

	// Cached hit without force
	res = call(t, cs, "align_audio", map[string]any{"take_id": "t1"})
	out = alignOut{}
	json.Unmarshal([]byte(textOf(res)), &out)
	if res.IsError || !out.Cached || f.alignCalls != callsAfterFirst {
		t.Fatalf("expected cached hit, got %+v calls=%d", out, f.alignCalls)
	}

	// Force re-run
	res = call(t, cs, "align_audio", map[string]any{"take_id": "t1", "force": true})
	out = alignOut{}
	json.Unmarshal([]byte(textOf(res)), &out)
	if res.IsError || out.Cached || f.alignCalls != callsAfterFirst+1 {
		t.Fatalf("expected forced rerun, got %+v calls=%d", out, f.alignCalls)
	}

	// 3. LAN PIN-only client cannot call align_audio or get_take_timestamps
	lanCS := lanSession(t, a)
	for _, name := range []string{"align_audio", "get_take_timestamps"} {
		r := call(t, lanCS, name, map[string]any{"take_id": "t1"})
		if !r.IsError || !strings.HasPrefix(textOf(r), api.CodeUnauthorized+":") {
			t.Errorf("LAN %s: %s", name, textOf(r))
		}
	}
}
