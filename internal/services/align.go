package services

// Forced audio-text alignment (align.run): aligns arbitrary audio/video
// files or existing takes against a transcript to produce word-level
// timestamps and naturally segmented cues. Non-WAV inputs are decoded via
// the engine's media.decode into a temporary 16 kHz mono WAV; audio longer
// than AlignSingleMaxSeconds is split into windows (by TakeChunk bounds
// when available, else by sentence/weight estimates) so long files stay
// within the aligner's context and memory budget.
//
// Files: align.go (service, job executor, render integration, core loop),
// align_window.go (audio decoding, long-audio windowing, markup cleaning,
// language resolution, segment assembly), align_export.go (multi-format
// exporters and TakeAlignment).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// KindAlign is the job kind of a forced alignment run.
const KindAlign = "align.run"

// AlignOwner prefixes the owners of alignment jobs: "align:<id>".
const AlignOwner = "align:"

// AlignRate is the sample rate of temporary WAVs decoded for alignment.
const AlignRate = 16000

// AlignTargetWindowSeconds is the target window length when splitting long
// audio without explicit chunk timestamps.
const AlignTargetWindowSeconds = 180.0

// DefaultAlignerRepo is the fallback forced-aligner repo when none is
// configured on AlignConfig or AlignRequest.
const DefaultAlignerRepo = "mlx-community/Qwen3-ForcedAligner-0.6B-4bit"

// AlignConfig wires the forced-alignment service.
type AlignConfig struct {
	Scheduler jobs.Scheduler // nil: Submit fails with core.ErrUnsupported
	Bus       *core.Bus      // optional: wakes SubmitAndWait on jobs.Updated
	Engine    func(method string) jobs.Executor
	ModelPath func(ctx context.Context, repo string) (string, error)
	Licences  core.LicenceService
	Aligner   string // default forced-aligner repo (catalog.DefaultAlign)
	Takes     *Takes // optional: resolves TakeID and persists SaveToTake
	CacheDir  string // directory for temporary decoded and windowed WAVs
	Now       func() time.Time
	Logf      func(format string, args ...any)
}

// AlignRequest asks to align Text against Audio (or against an existing
// Take identified by TakeID). It is also the params of a KindAlign job.
type AlignRequest struct {
	ID         string           `json:"id,omitempty"`
	Audio      string           `json:"audio"`
	Text       string           `json:"text"`
	Language   string           `json:"language,omitempty"`   // BCP-47; "" infers from text
	Aligner    string           `json:"aligner,omitempty"`    // forced-aligner repo; "" uses default
	TakeID     string           `json:"takeId,omitempty"`     // optional take to resolve / update
	SaveToTake bool             `json:"saveToTake,omitempty"` // when true with TakeID, persist Words & Aligner onto the take
	Chunks     []core.TakeChunk `json:"chunks,omitempty"`     // optional exact chunk boundaries for long-audio windowing
}

// AlignOutput is the result of aligning text against audio.
type AlignOutput struct {
	Audio    string         `json:"audio,omitempty"`
	Text     string         `json:"text"`
	Language string         `json:"language,omitempty"`
	Model    string         `json:"model,omitempty"`
	Duration float64        `json:"duration"`
	Seconds  float64        `json:"seconds,omitempty"`
	Words    []core.Word    `json:"words,omitempty"`
	Segments []core.Segment `json:"segments,omitempty"`
}

// Align runs forced audio-text alignment jobs and direct alignment calls.
// Goroutine-safe.
type Align struct {
	sched     jobs.Scheduler
	bus       *core.Bus
	engine    func(string) jobs.Executor
	modelPath func(context.Context, string) (string, error)
	licences  core.LicenceService
	aligner   string
	takes     *Takes
	cacheDir  string
	now       func() time.Time
	logf      func(string, ...any)
}

// NewAlign builds the alignment service and registers KindAlign on
// cfg.Scheduler when provided.
func NewAlign(cfg AlignConfig) *Align {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = filepath.Join(os.TempDir(), "AudioSmith")
	}
	if cfg.Aligner == "" {
		cfg.Aligner = DefaultAlignerRepo
	}
	s := &Align{
		sched: cfg.Scheduler, bus: cfg.Bus, engine: cfg.Engine, modelPath: cfg.ModelPath,
		licences: cfg.Licences, aligner: cfg.Aligner, takes: cfg.Takes,
		cacheDir: cfg.CacheDir, now: cfg.Now, logf: cfg.Logf,
	}
	if cfg.Scheduler != nil {
		cfg.Scheduler.Register(KindAlign, s.Executor())
	}
	return s
}

func newAlign(cfg Config, takes *Takes) *Align {
	return NewAlign(AlignConfig{
		Scheduler: cfg.Scheduler,
		Bus:       cfg.Bus,
		Engine:    cfg.Engine,
		ModelPath: cfg.ModelPath,
		Licences:  cfg.Licences,
		Aligner:   cfg.Aligner,
		Takes:     takes,
		CacheDir:  cfg.CacheDir,
		Now:       cfg.Now,
		Logf:      cfg.Logf,
	})
}

// DefaultAligner returns the default forced-aligner model repo.
func (s *Align) DefaultAligner() string { return s.aligner }

// Ready reports whether repo (or the default aligner when empty) is
// downloaded and ready to run.
func (s *Align) Ready(ctx context.Context, repo string) error {
	if repo == "" {
		repo = s.aligner
	}
	if s.modelPath == nil || repo == "" {
		return nil
	}
	_, err := s.modelPath(ctx, repo)
	return err
}

// Executor runs KindAlign jobs (registered by NewAlign).
func (s *Align) Executor() jobs.Executor {
	return jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, report func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		var req AlignRequest
		if err := json.Unmarshal(job.Params, &req); err != nil {
			return nil, &jobs.Error{Code: proto.CodeBadRequest, Message: "align.run: bad params: " + err.Error()}
		}
		prepared, err := s.prepareRequest(ctx, req)
		if err != nil {
			if errors.Is(err, core.ErrInvalid) || errors.Is(err, core.ErrNotFound) {
				return nil, &jobs.Error{Code: proto.CodeBadRequest, Message: err.Error()}
			}
			return nil, err
		}
		out, err := s.run(ctx, job, prepared, report)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	})
}

// Submit validates req, checks aligner availability and licences, and
// queues a KindAlign job on the GPU lane.
func (s *Align) Submit(ctx context.Context, req AlignRequest) (AlignRequest, string, error) {
	if s.sched == nil {
		return req, "", fmt.Errorf("align: no job queue: %w", core.ErrUnsupported)
	}
	req, err := s.prepareRequest(ctx, req)
	if err != nil {
		return req, "", err
	}
	if err := s.Ready(ctx, req.Aligner); err != nil {
		return req, "", fmt.Errorf("aligner: %w", err)
	}
	if s.licences != nil {
		if err := s.licences.Check(ctx, req.Aligner); err != nil {
			return req, "", fmt.Errorf("aligner: %w", err)
		}
	}
	if req.ID == "" {
		req.ID = core.NewID(s.now())
	}
	params, err := json.Marshal(req)
	if err != nil {
		return req, "", err
	}
	id, err := s.sched.Submit(ctx, jobs.Spec{
		Kind:        KindAlign,
		Lane:        jobs.LaneGPU,
		Priority:    jobs.PriorityInteractive,
		Params:      params,
		Title:       i18n.T("Align audio"),
		Owner:       AlignOwner + req.ID,
		MaxAttempts: 2,
		Idempotent:  true,
	})
	return req, id, err
}

// Run executes forced alignment directly in-process (without the job
// queue) and optionally persists the result when TakeID and SaveToTake
// are set. Callers outside LaneGPU should prefer Submit / SubmitAndWait.
func (s *Align) Run(ctx context.Context, req AlignRequest, report func(jobs.Progress)) (AlignOutput, error) {
	req, err := s.prepareRequest(ctx, req)
	if err != nil {
		return AlignOutput{}, err
	}
	if err := s.Ready(ctx, req.Aligner); err != nil {
		return AlignOutput{}, fmt.Errorf("aligner: %w", err)
	}
	if s.licences != nil {
		if err := s.licences.Check(ctx, req.Aligner); err != nil {
			return AlignOutput{}, fmt.Errorf("aligner: %w", err)
		}
	}
	if req.ID == "" {
		req.ID = core.NewID(s.now())
	}
	job := jobs.Job{ID: req.ID, Spec: jobs.Spec{Kind: KindAlign, Lane: jobs.LaneGPU, Owner: AlignOwner + req.ID}}
	return s.run(ctx, job, req, report)
}

// SubmitAndWait queues a KindAlign job on LaneGPU when a scheduler is
// configured and waits until it finishes (cancelling it if ctx ends).
// Must NOT be called from inside an already-running LaneGPU job.
// When no scheduler is wired (lightweight tests), it falls back to Run.
func (s *Align) SubmitAndWait(ctx context.Context, req AlignRequest, report func(jobs.Progress)) (AlignOutput, error) {
	if s.sched == nil {
		return s.Run(ctx, req, report)
	}
	_, jobID, err := s.Submit(ctx, req)
	if err != nil {
		return AlignOutput{}, err
	}
	var wake chan struct{}
	if s.bus != nil {
		wake = make(chan struct{}, 1)
		unsub := core.On(s.bus, func(u jobs.Updated) {
			if u.Job.ID == jobID {
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		})
		defer unsub()
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		j, err := s.sched.Get(ctx, jobID)
		if err != nil || ctx.Err() != nil {
			_ = s.sched.Cancel(context.Background(), jobID)
			if ctx.Err() != nil {
				return AlignOutput{}, ctx.Err()
			}
			return AlignOutput{}, err
		}
		if report != nil && j.State == jobs.StateRunning {
			report(j.Progress)
		}
		switch j.State {
		case jobs.StateSucceeded:
			var out AlignOutput
			if err := json.Unmarshal(j.Result, &out); err != nil {
				return AlignOutput{}, err
			}
			return out, nil
		case jobs.StateCancelled:
			return AlignOutput{}, context.Canceled
		case jobs.StateFailed, jobs.StateInterrupted:
			if j.Err != nil {
				return AlignOutput{}, j.Err
			}
			return AlignOutput{}, core.ErrUnsupported
		}
		select {
		case <-ctx.Done():
			_ = s.sched.Cancel(context.Background(), jobID)
			return AlignOutput{}, ctx.Err()
		case <-wake:
		case <-tick.C:
		}
	}
}

func (s *Align) prepareRequest(ctx context.Context, req AlignRequest) (AlignRequest, error) {
	if req.TakeID != "" && s.takes != nil {
		t, err := s.takes.Get(ctx, req.TakeID)
		if err != nil {
			return req, err
		}
		if strings.TrimSpace(req.Audio) == "" {
			req.Audio = s.takes.AudioPath(t)
		}
		if strings.TrimSpace(req.Text) == "" {
			if t.Music != nil && strings.TrimSpace(t.Music.Lyrics) != "" {
				req.Text = StripMusicLyricsTags(t.Music.Lyrics)
			} else {
				req.Text = t.Text
			}
		}
		if strings.TrimSpace(req.Language) == "" {
			req.Language = t.Language
		}
		if len(req.Chunks) == 0 && t.Render != nil && len(t.Render.Chunks) > 0 {
			req.Chunks = t.Render.Chunks
		}
	}
	req.Audio = strings.TrimSpace(req.Audio)
	if req.Audio == "" {
		return req, fmt.Errorf("align: no audio: %w", core.ErrInvalid)
	}
	clean := cleanAlignText(req.Text)
	if clean == "" {
		return req, fmt.Errorf("align: no text: %w", core.ErrInvalid)
	}
	req.Aligner = strings.TrimSpace(req.Aligner)
	if req.Aligner == "" {
		req.Aligner = s.aligner
	}
	req.Language = resolveAlignLanguage(req.Language, clean)
	return req, nil
}

func (s *Align) run(ctx context.Context, job jobs.Job, req AlignRequest, report func(jobs.Progress)) (AlignOutput, error) {
	tmpDir := filepath.Join(s.cacheDir, "align-tmp")
	out, err := alignCore(ctx, engineCaller{s.engine, s.modelPath}, job, tmpDir, req, report, s.logf)
	if err != nil {
		return AlignOutput{}, err
	}
	if req.TakeID != "" && req.SaveToTake && s.takes != nil {
		if _, err := s.takes.SaveAlignment(ctx, req.TakeID, out.Model, out.Words); err != nil {
			return out, err
		}
	}
	return out, nil
}

// SaveAlignment persists forced-alignment word timestamps and the aligner
// repo on take id, preserving other Render fields, and publishes TakeUpdated.
func (s *Takes) SaveAlignment(ctx context.Context, id, aligner string, words []core.Word) (core.Take, error) {
	s.rmw.Lock()
	t, err := s.store.Get(ctx, id)
	if err == nil {
		r := core.TakeRender{}
		if t.Render != nil {
			r = *t.Render
		}
		r.Aligner = aligner
		if len(words) > 0 {
			cp := make([]core.Word, len(words))
			copy(cp, words)
			r.Words = cp
		} else {
			r.Words = nil
		}
		t.Render = &r
		err = s.store.Put(ctx, t)
	}
	s.rmw.Unlock()
	if err != nil {
		return t, err
	}
	s.bus.Publish(core.TakeUpdated{Take: t})
	return t, nil
}

// AppendWarning appends notice to take id under the read-modify-write lock,
// preserving concurrent edits such as starring, and publishes TakeUpdated.
func (s *Takes) AppendWarning(ctx context.Context, id string, notice core.TakeNotice) (core.Take, error) {
	s.rmw.Lock()
	t, err := s.store.Get(ctx, id)
	if err == nil {
		r := core.TakeRender{}
		if t.Render != nil {
			r = *t.Render
		}
		r.Warnings = append(append([]core.TakeNotice(nil), r.Warnings...), notice)
		t.Render = &r
		err = s.store.Put(ctx, t)
	}
	s.rmw.Unlock()
	if err != nil {
		return t, err
	}
	s.bus.Publish(core.TakeUpdated{Take: t})
	return t, nil
}

// alignRendered runs forced alignment on a freshly rendered take's final
// WAV. Context cancellation aborts the render; any other failure returns a
// NoticeAlignSkipped warning so the rendered audio is still saved.
func (r *renderer) alignRendered(ctx context.Context, job jobs.Job, p *RenderParams, chunks []core.TakeChunk, duration float64, report func(jobs.Progress)) ([]core.Word, *core.TakeNotice, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if r.licences != nil {
		if err := r.licences.Check(ctx, p.Aligner); err != nil {
			return nil, alignSkipNotice(err), nil
		}
	}
	alignText := joinChunkTexts(chunks)
	if alignText == "" {
		alignText = cleanAlignText(p.Take.Text)
	}
	if alignText == "" {
		return nil, nil, nil
	}
	langTag := p.Lang
	if langTag == "" {
		langTag = p.Take.Language
	}
	req := AlignRequest{
		Audio:    p.Output,
		Text:     alignText,
		Language: resolveAlignLanguage(langTag, alignText),
		Aligner:  p.Aligner,
		Chunks:   chunks,
	}
	out, err := alignCore(ctx, engineCaller{r.engine, r.modelPath}, job, r.tmpDir(), req, report, r.logf)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		r.logf("render: align %s: %v", p.Output, err)
		return nil, alignSkipNotice(err), nil
	}
	if duration > 0 && out.Duration == 0 {
		out.Duration = duration
	}
	return out.Words, nil, nil
}

func alignSkipNotice(err error) *core.TakeNotice {
	reason := err.Error()
	params := map[string]string{"reason": reason}
	var je *jobs.Error
	if errors.As(err, &je) {
		if je.Message != "" {
			params["reason"] = je.Message
		}
		if je.Code != "" {
			params["code"] = je.Code
		}
	}
	return &core.TakeNotice{
		Code:     NoticeAlignSkipped,
		Severity: "warning",
		Params:   params,
	}
}

// alignCore performs audio preparation (decoding non-WAV inputs), single
// or windowed stt.align execution, and natural segment/word assembly.
func alignCore(ctx context.Context, caller engineCaller, job jobs.Job, tmpDir string, req AlignRequest, report func(jobs.Progress), logf func(string, ...any)) (AlignOutput, error) {
	if report == nil {
		report = func(jobs.Progress) {}
	}
	if logf == nil {
		logf = log.Printf
	}
	if err := ctx.Err(); err != nil {
		return AlignOutput{}, err
	}
	cleanText := cleanAlignText(req.Text)
	if cleanText == "" {
		return AlignOutput{}, fmt.Errorf("align: no text: %w", core.ErrInvalid)
	}
	langCode := resolveAlignLanguage(req.Language, cleanText)
	aligner := req.Aligner
	if aligner == "" {
		aligner = DefaultAlignerRepo
	}

	started := time.Now()
	wavPath, duration, cleanup, err := prepareAlignAudio(ctx, caller, job, tmpDir, req.Audio, report)
	if err != nil {
		return AlignOutput{}, err
	}
	defer cleanup()

	base := proto.AlignParams{
		Model:    aligner,
		Audio:    wavPath,
		Text:     cleanText,
		Language: langCode,
	}
	var wins []alignWindow
	if duration > AlignSingleMaxSeconds {
		if len(req.Chunks) > 0 {
			wins = alignWindows(chunksToProtoSegments(req.Chunks), duration)
		}
		if len(wins) < 2 {
			wins = estimateAlignWindows(cleanText, duration, AlignTargetWindowSeconds)
		}
	}

	var rawWords []proto.Word
	if len(wins) >= 2 {
		rawWords, err = runAlignWindows(ctx, caller, job, tmpDir, base, wins, report, logf)
	} else {
		var res proto.AlignResult
		err = caller.call(ctx, job, proto.MethodSTTAlign, aligner, &base, &base.ModelPath, &res, func(p jobs.Progress) {
			p.Stage = "aligning"
			report(p)
		})
		if err == nil {
			rawWords = res.Words
			if duration <= 0 && res.AudioSeconds > 0 {
				duration = res.AudioSeconds
			}
		}
	}
	if err != nil {
		return AlignOutput{}, err
	}

	words, segs := buildAlignSegments(cleanText, rawWords, duration)
	if duration <= 0 && len(words) > 0 {
		duration = words[len(words)-1].End
	}
	return AlignOutput{
		Audio:    req.Audio,
		Text:     cleanText,
		Language: langCode,
		Model:    aligner,
		Duration: duration,
		Seconds:  time.Since(started).Seconds(),
		Words:    words,
		Segments: segs,
	}, nil
}
