package services

// The longform service: renders of Stories and Audiobook projects.
//
// A render is a DAG of jobs owned by "longform:<render id>":
//
//	chapter 1 ─┐
//	chapter 2 ─┼─▶ assemble (cpu lane) ─▶ book.wav, cues.txt, stems, report.json, (M4B)
//	chapter n ─┘
//
// The chapter jobs (gpu lane, normal priority, idempotent) run one after
// the other in chapter order — the gpu lane has one slot and the job ids
// sort in the order they were made — so a Studio take may run between two
// chapters. The assemble job waits on a lane of its own, so it never holds
// the gpu lane while chapters run (the deadlock thread G found for a join
// job inside the gpu lane). A failed chapter fails the assembly; the other
// chapters still render. Retry (Resume) submits the render's jobs again:
// chapters whose files were made from the same program are kept, the
// others come mostly from the chunk cache. A render the app quit in the
// middle of goes on at the next start (its jobs are idempotent).
//
// Only one full render runs at a time; auditions (one chapter or line, for
// listening) may run beside it.
//
// The render's record (core.Render, migration 003) keeps the manifest and
// the chapters' states; RenderChanged is published on every change.
//
// Files: longform.go (types, the service, the library: get, list,
// delete, reconcile), longform_start.go (start, stop, resume),
// longform_jobs.go (job updates), longform_render.go and its program /
// chapter files (one chapter), longform_assemble.go (the book).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store"
)

// Chapter states.
const (
	ChapterPending   = "pending"
	ChapterRendering = "rendering"
	ChapterDone      = "done"
	ChapterCached    = "cached" // no synthesis was needed
	ChapterFailed    = "failed"
	ChapterStopped   = "stopped"
)

// RenderBody is a render's JSON (core.Render.Body).
type RenderBody struct {
	// Spec is the manifest. Bodies published with RenderChanged carry its
	// summary only (Summary), not its chapters and voices.
	Spec     LongformSpec    `json:"spec"`
	Summary  RenderSummary   `json:"summary"`
	Dir      string          `json:"dir"` // the render's files
	Chapters []RenderChapter `json:"chapters"`
	// The assembly: its job, whether it runs and how far.
	AssembleJob string            `json:"assembleJob,omitempty"`
	Assembling  bool              `json:"assembling,omitempty"`
	Assembled   float64           `json:"assembled,omitempty"`
	Output      *AssembleResult   `json:"output,omitempty"`
	Aligner     string            `json:"aligner,omitempty"`
	Words       []core.Word       `json:"words,omitempty"`
	Warnings    []core.TakeNotice `json:"warnings,omitempty"`
	Error       *jobs.Error       `json:"error,omitempty"`
	Stopping    bool              `json:"stopping,omitempty"`
	Runs        int               `json:"runs"` // 1 + how often it was resumed
	Started     time.Time         `json:"started"`
	Finished    time.Time         `json:"finished,omitzero"`
}

// RenderChapter is a chapter of a render.
type RenderChapter struct {
	Title        string            `json:"title,omitempty"`
	Chars        int               `json:"chars"` // runes to say, for the ETA
	Lines        int               `json:"lines"`
	Job          string            `json:"job,omitempty"`
	State        string            `json:"state"`
	Fraction     float64           `json:"fraction,omitempty"`
	Error        *jobs.Error       `json:"error,omitempty"`
	File         string            `json:"file,omitempty"`
	AudioSeconds float64           `json:"audioSeconds,omitempty"`
	Seconds      float64           `json:"seconds,omitempty"` // wall time
	Chunks       int               `json:"chunks,omitempty"`
	Cached       int               `json:"cached,omitempty"` // chunks from the cache
	Aligner      string            `json:"aligner,omitempty"`
	Words        []core.Word       `json:"words,omitempty"`
	Warnings     []core.TakeNotice `json:"warnings,omitempty"`
	Started      time.Time         `json:"started,omitzero"`
	Finished     time.Time         `json:"finished,omitzero"`
}

// RenderSummary is how a render was made, for the library's details.
type RenderSummary struct {
	Model    string     `json:"model"`
	Lang     string     `json:"lang,omitempty"`
	Format   string     `json:"format,omitempty"`
	Loudness string     `json:"loudness,omitempty"`
	Voices   []string   `json:"voices,omitempty"`   // VoiceIDs, or speakers ("speaker:<id>")
	MinSpeed float64    `json:"minSpeed,omitempty"` // of the lines
	MaxSpeed float64    `json:"maxSpeed,omitempty"`
	Chapters int        `json:"chapters"`
	Lines    int        `json:"lines"`
	Words    int        `json:"words"`
	Chars    int        `json:"chars"` // unspaced-script characters
	Prod     Production `json:"production"`
	Stems    bool       `json:"stems,omitempty"`
	// Credits are the attributions the audio must carry when published
	// (its VOICEVOX characters', thread #171), also in the render's
	// folder as credits.txt.
	Credits []string `json:"credits,omitempty"`
}

// Done reports whether every chapter is made.
func (b *RenderBody) Done() int {
	n := 0
	for _, c := range b.Chapters {
		if c.State == ChapterDone || c.State == ChapterCached {
			n++
		}
	}
	return n
}

// Failed counts the failed chapters.
func (b *RenderBody) Failed() int {
	n := 0
	for _, c := range b.Chapters {
		if c.State == ChapterFailed {
			n++
		}
	}
	return n
}

// DecodeRender reads a render's body.
func DecodeRender(r core.Render) (RenderBody, error) {
	var b RenderBody
	if len(r.Body) == 0 {
		return b, nil
	}
	err := json.Unmarshal(r.Body, &b)
	return b, err
}

// Longform runs and keeps longform renders.
type Longform struct {
	renders  store.Renders
	sched    jobs.Scheduler
	bus      *core.Bus
	now      func() time.Time
	logf     func(string, ...any)
	async    func(func())
	dataDir  string
	cacheDir string
	encode   func() jobs.Executor
	render   *renderer

	mu      sync.Mutex
	live    map[string]*liveRender   // renders followed in memory, by id
	writing map[string]chan struct{} // see lockRender

	qmu      sync.Mutex
	queue    []jobs.Job
	draining bool
	closed   bool
	drained  sync.WaitGroup
	unsub    func()
}

type liveRender struct {
	rec  core.Render
	body RenderBody

	submitting bool // graph IDs have not been saved yet
	bookEnded  bool // this run's assembly reported a terminal state
	stop       *renderStop
}

func newLongform(cfg Config, t *Takes) *Longform {
	s := &Longform{renders: cfg.Store.Renders(), sched: cfg.Scheduler, bus: cfg.Bus, now: cfg.Now, logf: cfg.Logf,
		async: cfg.Async, dataDir: cfg.DataDir, cacheDir: cfg.CacheDir, encode: cfg.Encode, render: t.render,
		live: map[string]*liveRender{}}
	if s.dataDir == "" {
		s.dataDir = filepath.Dir(cfg.Store.Takes().AudioDir())
	}
	t.render.dataDir = s.dataDir // longform chunks live there (longformChunkDir)
	if cfg.Scheduler != nil {
		cfg.Scheduler.Register(KindChapter, chapterRenderer{t.render})
		cfg.Scheduler.Register(KindAssemble, assembler{s})
	}
	s.unsub = core.On(cfg.Bus, s.onJob)
	return s
}

// ChapterExecutor and AssembleExecutor are the executors New registers,
// for tests that run them.
func (s *Longform) ChapterExecutor() jobs.Executor { return chapterRenderer{s.render} }

func (s *Longform) AssembleExecutor() jobs.Executor { return assembler{s} }

// EncodeSupported reports whether books can be encoded as M4B (the engine
// has media.encode).
func (s *Longform) EncodeSupported() bool { return s.encode != nil && s.encode() != nil }

// Close stops following jobs and waits for the updates being applied.
func (s *Longform) Close() {
	s.unsub()
	s.qmu.Lock()
	s.closed = true
	s.queue = nil
	s.qmu.Unlock()
	s.drained.Wait()
}

// Get returns a render with its whole body (manifest included).
func (s *Longform) Get(ctx context.Context, id string) (core.Render, RenderBody, error) {
	return s.load(ctx, id)
}

// List lists renders (their bodies as stored).
func (s *Longform) List(ctx context.Context, q store.RenderQuery) ([]core.Render, error) {
	out, err := s.renders.List(ctx, q)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	for i, r := range out {
		if lr := s.live[r.ID]; lr != nil {
			out[i].State, out[i].UpdatedAt = lr.rec.State, lr.rec.UpdatedAt
		}
	}
	s.mu.Unlock()
	return out, nil
}

// Active is the full render running now, if any (published body).
func (s *Longform) Active() (core.Render, bool) {
	s.mu.Lock()
	var id string
	for _, l := range s.live {
		if !l.rec.Audition && l.rec.State == core.RenderRunning {
			id = l.rec.ID
		}
	}
	s.mu.Unlock()
	if id == "" {
		return core.Render{}, false
	}
	return s.snapshot(id)
}

// Delete removes a render's record and files; a running render is refused.
func (s *Longform) Delete(ctx context.Context, id string) error {
	_, err := s.delete(ctx, id, false)
	return err
}

// A project's list is only a set of candidates: the render may have
// stopped, resumed or even finished between List and our turn to delete.
func (s *Longform) delete(ctx context.Context, id string, unfinishedOnly bool) (bool, error) {
	unlock, err := s.lockRender(ctx, id)
	if err != nil {
		return false, err
	}
	rec, body, err := s.load(ctx, id)
	if err == nil {
		switch {
		case unfinishedOnly && !slices.Contains(unfinished, rec.State):
			unlock()
			return false, nil
		case rec.State == core.RenderRunning:
			err = fmt.Errorf("longform: %q is rendering: %w", rec.Title, core.ErrBusy)
		default:
			if err = s.renders.Delete(ctx, id); err == nil {
				s.forget(id)
			}
		}
	}
	unlock()
	if err == nil {
		s.removeDir(body.Dir)
		s.bus.Publish(core.RenderChanged{Render: rec, Deleted: true})
	}
	logDelete(ctx, "render", id, "", err)
	return err == nil, err
}

// removeDir deletes a render's folder if it is one of ours.
func (s *Longform) removeDir(dir string) {
	for _, root := range []string{filepath.Join(s.dataDir, "renders"), filepath.Join(s.cacheDir, "auditions")} {
		if rel, err := filepath.Rel(root, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !strings.Contains(rel, string(filepath.Separator)) {
			os.RemoveAll(dir)
		}
	}
}

// pruneAuditions deletes auditions older than an hour.
func (s *Longform) pruneAuditions(ctx context.Context) {
	old, err := s.renders.List(ctx, store.RenderQuery{Headers: true, Auditions: true, States: []core.RenderState{core.RenderDone, core.RenderFailed, core.RenderStopped}})
	if err != nil {
		return
	}
	for _, r := range old {
		if r.Audition && s.now().Sub(r.UpdatedAt) > time.Hour {
			s.Delete(ctx, r.ID)
		}
	}
}

// Reconcile catches up on job updates missed at shutdown. Call it once
// the scheduler has started: jobs may already be running even if their
// first updates haven't reached us yet.
func (s *Longform) Reconcile(ctx context.Context) error {
	running, err := s.renders.List(ctx, store.RenderQuery{Headers: true, Auditions: true, States: []core.RenderState{core.RenderRunning}})
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range running {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.reconcile(ctx, r.ID); err != nil && !errors.Is(err, core.ErrNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Longform) reconcile(ctx context.Context, id string) error {
	rec, body, err := s.load(ctx, id)
	if err != nil || rec.State != core.RenderRunning {
		return err
	}
	s.mu.Lock()
	lr := s.live[id]
	submitting := lr != nil && lr.submitting
	s.mu.Unlock()
	if submitting {
		return nil
	}
	// Never call the scheduler under the writer lock. It may call back
	// into the service. Merge into the latest copy of this same run below.
	updates, err := s.runJobs(ctx, rec, body)
	if err != nil {
		return err
	}
	unlock, err := s.lockRender(ctx, id)
	if err != nil {
		return err
	}
	next, err := s.reconcileRun(ctx, id, body.Runs, updates)
	unlock()
	if next.ID != "" {
		s.publish(id)
		if next.State == core.RenderDone && err == nil {
			s.dropSuperseded(ctx, next)
		}
	}
	return err
}

// runJobs returns one job per chapter, followed by the assembly. Only
// a crash between saving the graph and recording its IDs needs a search
// by owner. Include terminal jobs too: Start won't publish them again.
func (s *Longform) runJobs(ctx context.Context, rec core.Render, b RenderBody) ([]jobs.Job, error) {
	n := len(b.Chapters)
	out := make([]jobs.Job, n+1)
	missing := !rec.Audition && b.AssembleJob == ""
	for i := range out {
		id := b.AssembleJob
		if i < n {
			id = b.Chapters[i].Job
			missing = missing || id == ""
		}
		if id == "" {
			continue
		}
		j, err := s.sched.Get(ctx, id)
		if errors.Is(err, jobs.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if run := runOf(j); run == 0 || run == b.Runs {
			j.Params = nil
			out[i] = j
		}
	}
	if !missing {
		return out, nil
	}
	js, err := s.sched.List(ctx, jobs.Filter{Owner: OwnerLongform + rec.ID, States: []jobs.State{
		jobs.StateWaiting, jobs.StateQueued, jobs.StateRunning, jobs.StateInterrupted,
		jobs.StateSucceeded, jobs.StateCancelled, jobs.StateFailed,
	}})
	if err != nil {
		return nil, err
	}
	for _, j := range js {
		var p struct{ Run, Index int }
		// Untagged legacy jobs are safe by known ID above or on the first run.
		if json.Unmarshal(j.Params, &p) != nil || (p.Run != b.Runs && !(p.Run == 0 && b.Runs == 1)) {
			continue
		}
		j.Params = nil
		switch j.Kind {
		case KindChapter:
			if p.Index >= 0 && p.Index < n && b.Chapters[p.Index].Job == "" {
				out[p.Index] = j
			}
		case KindAssemble:
			if !rec.Audition && b.AssembleJob == "" {
				out[n] = j
			}
		}
	}
	return out, nil
}

// reconcileRun holds lockRender. A missing job (including the unsaved
// tail of a graph) must not leave a pending chapter behind forever.
func (s *Longform) reconcileRun(ctx context.Context, id string, run int, updates []jobs.Job) (core.Render, error) {
	rec, b, err := s.load(ctx, id)
	if err != nil || rec.State != core.RenderRunning || b.Runs != run {
		return core.Render{}, err
	}
	next := liveRender{rec: rec, body: b}
	s.mu.Lock()
	if lr := s.live[id]; lr != nil {
		if lr.submitting {
			s.mu.Unlock()
			return core.Render{}, nil
		}
		next.bookEnded, next.stop = lr.bookEnded, lr.stop
	}
	s.mu.Unlock()
	now := s.now()
	for i := range b.Chapters {
		c, j := &b.Chapters[i], updates[i]
		if c.Job == "" && j.ID != "" {
			// A reusable file is not the outcome of this job.
			c.Job, c.State = j.ID, ChapterPending
		}
		if c.State != ChapterPending && c.State != ChapterRendering || c.Job != j.ID && j.ID != "" {
			continue // the outbox got there first
		}
		switch {
		case j.ID == "" || j.State == jobs.StateInterrupted:
			c.State = ChapterStopped
		case j.State.Terminal():
			applyChapter(c, j, now)
		}
	}
	if !rec.Audition && !next.bookEnded {
		j := updates[len(b.Chapters)]
		if next.body.AssembleJob == "" {
			next.body.AssembleJob = j.ID
		}
		switch {
		case j.ID == "" || j.State == jobs.StateInterrupted:
			next.bookEnded, next.body.Assembling = true, false
		case j.State.Terminal():
			next.applyAssembly(j)
		}
	}
	settle(&next, now)
	if next.rec.State == core.RenderFailed && next.body.Error == nil && next.body.Failed() == 0 {
		next.body.Error = &jobs.Error{Code: jobs.CodeInterrupted, Message: "AudioSmith stopped while the book rendered"}
	}
	return next.rec, s.save(ctx, next)
}
