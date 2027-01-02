package services

// Starting a longform render: Start (one full render at a time, beside
// auditions), the checks and summary of its spec, submitting the chapter
// and assemble jobs, Stop and Resume; split from longform.go.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/text"
)

// Start begins a render of spec. A full render is refused with
// core.ErrBusy while another runs.
func (s *Longform) Start(ctx context.Context, spec LongformSpec) (core.Render, error) {
	if s.sched == nil {
		return core.Render{}, fmt.Errorf("longform: no job scheduler: %w", core.ErrUnsupported)
	}
	if err := checkSpec(&spec); err != nil {
		return core.Render{}, err
	}
	now := s.now()
	id := core.NewID(now)
	dir := filepath.Join(s.dataDir, "renders", id)
	if spec.Audition {
		dir = filepath.Join(s.cacheDir, "auditions", id)
		s.pruneAuditions(ctx)
	}
	rec := core.Render{ID: id, ProjectID: spec.Project, Kind: spec.Kind, Title: spec.Title, State: core.RenderRunning,
		Audition: spec.Audition, CreatedAt: now, UpdatedAt: now}
	body := RenderBody{Spec: spec, Summary: summarize(&spec), Dir: dir, Runs: 1, Started: now}
	body.Summary.Credits = s.credits(ctx, &spec) // longform_credits.go
	for _, ch := range spec.Chapters {
		body.Chapters = append(body.Chapters, RenderChapter{Title: ch.Title, Chars: chapterChars(ch), Lines: len(ch.Lines), State: ChapterPending})
	}
	// Refused up front when the disk cannot hold the render (code
	// review 1102 M4).
	if err := checkFree("the render", filepath.Dir(dir), bookNeed(spec.Chapters, spec.Stems)); err != nil {
		return core.Render{}, err
	}
	if err := s.create(ctx, rec, body); err != nil {
		return core.Render{}, err
	}
	return s.submit(ctx, id)
}

func (s *Longform) create(ctx context.Context, rec core.Render, body RenderBody) error {
	id, dir := rec.ID, body.Dir
	unlock, err := s.lockRender(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	lr := liveRender{rec: rec, body: body, submitting: true}
	if err := s.reserveRun(ctx, lr); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "chapters"), 0o755); err != nil {
		s.forget(id)
		return err
	}
	if err := WriteCredits(dir, body.Summary.Credits); err != nil {
		s.forget(id)
		return err
	}
	if err := s.save(ctx, lr); err != nil {
		s.forget(id)
		return err
	}
	return nil
}

// reserveRun is the hand-off between cache maintenance and rendering.
// Hold the cache lock only for admission, never for saving or submitting.
// The caller owns this render's writer lock; reads need neither lock.
func (s *Longform) reserveRun(ctx context.Context, next liveRender) error {
	s.render.pruneChunksMu.Lock()
	defer s.render.pruneChunksMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !next.rec.Audition {
		title, busy, err := s.rendering(ctx, next.rec.ID, false)
		if err != nil {
			return err
		}
		if busy {
			return fmt.Errorf("longform: %q is rendering: %w", title, core.ErrBusy)
		}
	}
	s.mu.Lock()
	s.live[next.rec.ID] = &next
	s.mu.Unlock()
	return nil
}

// checkSpec validates a manifest.
func checkSpec(spec *LongformSpec) error {
	if spec.Model == "" {
		return fmt.Errorf("longform: no model: %w", core.ErrInvalid)
	}
	if spec.Kind != core.ProjectStory && spec.Kind != core.ProjectAudiobook {
		return fmt.Errorf("longform: kind %q: %w", spec.Kind, core.ErrInvalid)
	}
	if len(spec.Chapters) == 0 {
		return fmt.Errorf("longform: nothing to say: %w", core.ErrInvalid)
	}
	for ci, ch := range spec.Chapters {
		if len(ch.Lines) == 0 {
			return fmt.Errorf("longform: chapter %d has no lines: %w", ci+1, core.ErrInvalid)
		}
		for li, l := range ch.Lines {
			for _, sp := range l.Spans {
				if _, ok := spec.Voices[sp.Voice]; !ok {
					return fmt.Errorf("longform: chapter %d, line %d: voice %q: %w", ci+1, li+1, sp.Voice, core.ErrInvalid)
				}
			}
		}
	}
	if spec.Book.Loudness != LoudnessOff && loudnessTarget(spec.Book.Loudness) == nil {
		return fmt.Errorf("longform: loudness %q: %w", spec.Book.Loudness, core.ErrInvalid)
	}
	if spec.Title == "" {
		spec.Title = "Untitled"
	}
	return nil
}

func chapterChars(ch ChapterSpec) int {
	n := 0
	for _, l := range ch.Lines {
		for _, sp := range l.Spans {
			w, c := text.Count(sp.Text)
			n += w*6 + c // a spaced-script word is about six characters
		}
	}
	return max(n, 1)
}

// summarize is how a spec renders, for the library.
func summarize(spec *LongformSpec) RenderSummary {
	sum := RenderSummary{Model: spec.Model, Lang: spec.Lang, Format: spec.Format, Loudness: spec.Book.Loudness,
		Chapters: len(spec.Chapters), Prod: spec.Production, Stems: spec.Stems}
	used := map[string]bool{}
	for _, ch := range spec.Chapters {
		for _, l := range ch.Lines {
			sum.Lines++
			sp := l.Speed
			if sp <= 0 {
				sp = 1
			}
			if sum.MinSpeed == 0 || sp < sum.MinSpeed {
				sum.MinSpeed = sp
			}
			sum.MaxSpeed = max(sum.MaxSpeed, sp)
			for _, s := range l.Spans {
				w, c := text.Count(s.Text)
				sum.Words += w
				sum.Chars += c
				if !used[s.Voice] {
					used[s.Voice] = true
					v := spec.Voices[s.Voice]
					switch {
					case v.VoiceID != "":
						sum.Voices = append(sum.Voices, v.VoiceID)
					case v.Voice != "":
						sum.Voices = append(sum.Voices, SpeakerRef+v.Voice)
					}
				}
			}
		}
	}
	sum.Voices = slices.Compact(sum.Voices)
	return sum
}

// submit queues the render's jobs: its chapters, then the assembly.
func (s *Longform) submit(ctx context.Context, id string) (core.Render, error) {
	s.mu.Lock()
	lr := s.live[id]
	if lr == nil {
		s.mu.Unlock()
		return core.Render{}, fmt.Errorf("render %s: %w", id, core.ErrNotFound)
	}
	spec, dir, title, run := lr.body.Spec, lr.body.Dir, lr.rec.Title, lr.body.Runs
	s.mu.Unlock()
	ids, err := s.submitGraph(ctx, id, spec, dir, title, run)
	// Once submitted, jobs run even if the caller has gone away. Save
	// their IDs (or the submission failure) unless overtaken by a later
	// run or a deletion while SubmitGraph was publishing updates.
	ctx = context.WithoutCancel(ctx)
	unlock, _ := s.lockRender(ctx, id)
	s.mu.Lock()
	lr = s.live[id]
	if lr == nil || lr.body.Runs != run {
		s.mu.Unlock()
		unlock()
		return core.Render{}, fmt.Errorf("render %s: %w", id, core.ErrNotFound)
	}
	next := *lr
	next.submitting = false
	var cancel []string
	if err != nil {
		next.stop, next.body.Stopping = nil, false
		next.rec.State, next.body.Error = core.RenderFailed, &jobs.Error{Code: CodeRenderFailed, Message: err.Error()}
	} else {
		for i := range next.body.Chapters {
			c := &next.body.Chapters[i]
			if j := ids["c"+strconv.Itoa(i)]; j != "" && c.Job == "" {
				// Even a reusable file gets a new job. Only mark it pending
				// once submitted, so failed submissions keep the old result.
				c.Job, c.State = j, ChapterPending
			}
		}
		if next.body.AssembleJob == "" {
			next.body.AssembleJob = ids["book"]
		}
		// Stop may have seen only some of the graph. Job updates may
		// also have supplied IDs (or finished jobs) since then.
		if next.stop != nil {
			cancel = next.jobsToStop()
			ctx = jobs.WithActor(ctx, next.stop.by)
		}
	}
	s.mu.Unlock()
	saveErr := s.save(ctx, next)
	unlock()
	if saveErr != nil {
		s.logf("render %s: %v", id, saveErr)
	}
	if err != nil {
		return core.Render{}, err
	}
	if len(cancel) != 0 {
		saveErr = errors.Join(saveErr, s.cancelJobs(ctx, next.stop, cancel))
	}
	// Cancel may itself have published the terminal update, leading
	// to deletion or Resume. Return only this run's latest snapshot.
	s.mu.Lock()
	defer s.mu.Unlock()
	lr = s.live[id]
	if lr == nil || lr.body.Runs != run {
		return core.Render{}, errors.Join(saveErr, fmt.Errorf("render %s: %w", id, core.ErrNotFound))
	}
	return lr.published(), saveErr
}

func (s *Longform) submitGraph(ctx context.Context, id string, spec LongformSpec, dir, title string, run int) (map[string]string, error) {
	priority := jobs.PriorityNormal
	loud := spec.Book.Loudness
	if spec.Audition {
		priority, loud = jobs.PriorityInteractive, LoudnessOff
	}
	var nodes []jobs.Node
	var keys []string
	for i, ch := range spec.Chapters {
		chIdx := i
		if ch.Index > 0 {
			chIdx = ch.Index
		}
		p := ChapterParams{Render: id, Run: run, Index: chIdx, Title: ch.Title, Model: spec.Model, Lang: spec.Lang, Seed: spec.Seed,
			Voices: map[string]core.Take{}, Lines: ch.Lines, Production: spec.Production, Lexicon: spec.Lexicon,
			Loudness: loud, Output: chapterPath(dir, i), Scene: spec.Scene, Workflow: string(spec.Kind)}
		for _, l := range ch.Lines {
			for _, sp := range l.Spans {
				p.Voices[sp.Voice] = spec.Voices[sp.Voice]
			}
		}
		params, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		label := ch.Title
		if label == "" {
			label = strconv.Itoa(i + 1)
		}
		key := "c" + strconv.Itoa(i)
		keys = append(keys, key)
		jt := i18n.T("Chapter %s · %s", label, title)
		if spec.Audition {
			jt = i18n.T("Audition · %s", title)
		}
		nodes = append(nodes, jobs.Node{Key: key, Spec: jobs.Spec{Kind: KindChapter, Lane: jobs.LaneGPU, Priority: priority,
			Params: params, Title: jt, Owner: OwnerLongform + id, MaxAttempts: 2, Idempotent: true}})
	}
	if !spec.Audition {
		params, _ := json.Marshal(AssembleParams{Render: id, Run: run})
		nodes = append(nodes, jobs.Node{Key: "book", Spec: jobs.Spec{Kind: KindAssemble, Lane: jobs.LaneCPU, Priority: priority,
			Params: params, Title: i18n.T("Assemble · %s", title), Owner: OwnerLongform + id, After: keys, Idempotent: true}})
	}
	return s.sched.SubmitGraph(ctx, nodes)
}

// A Stop can straddle SubmitGraph. Remember which IDs were already
// requested for this run, including while Cancel calls back into us.
type renderStop struct {
	by   string
	sent map[string]bool
}

// Stop cancels a render's jobs; the chapters made are kept, and Resume
// goes on from them.
func (s *Longform) Stop(ctx context.Context, id string) error {
	unlock, err := s.lockRender(ctx, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	lr := s.live[id]
	if lr == nil || lr.rec.State != core.RenderRunning {
		s.mu.Unlock()
		unlock()
		return nil
	}
	lr.body.Stopping = true
	if lr.stop == nil {
		lr.stop = &renderStop{by: jobs.ActorOf(ctx), sent: make(map[string]bool)}
	}
	stop, ids := lr.stop, lr.jobsToStop()
	s.mu.Unlock()
	unlock()
	return s.cancelJobs(ctx, stop, ids)
}

// jobsToStop claims the currently known unfinished jobs. Caller holds mu.
func (lr *liveRender) jobsToStop() []string {
	var ids []string
	add := func(id string) {
		if id != "" && !lr.stop.sent[id] {
			lr.stop.sent[id] = true
			ids = append(ids, id)
		}
	}
	for _, c := range lr.body.Chapters {
		if c.State == ChapterPending || c.State == ChapterRendering {
			add(c.Job)
		}
	}
	if !lr.bookEnded {
		add(lr.body.AssembleJob)
	}
	return ids
}

func (s *Longform) cancelJobs(ctx context.Context, stop *renderStop, ids []string) error {
	var errs []error
	for _, j := range ids {
		if err := s.sched.Cancel(ctx, j); err != nil && !errors.Is(err, jobs.ErrNotFound) {
			s.mu.Lock()
			delete(stop.sent, j) // allow a retry
			s.mu.Unlock()
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Resume renders again what a stopped or failed render lacks: its
// chapters made from the same program are kept, the rest (failed or not
// yet made) are rendered, then the book is assembled.
func (s *Longform) Resume(ctx context.Context, id string) (core.Render, error) {
	unlock, err := s.lockRender(ctx, id)
	if err != nil {
		return core.Render{}, err
	}
	rec, err := s.prepareResume(ctx, id)
	unlock()
	if err != nil {
		return rec, err
	}
	return s.submit(ctx, id)
}

func (s *Longform) prepareResume(ctx context.Context, id string) (core.Render, error) {
	rec, body, err := s.load(ctx, id)
	if err != nil {
		return core.Render{}, err
	}
	if rec.State == core.RenderRunning {
		return rec, fmt.Errorf("longform: %q is rendering: %w", rec.Title, core.ErrBusy)
	}
	if rec.State == core.RenderDone {
		return rec, fmt.Errorf("longform: %q already finished: %w", rec.Title, core.ErrInvalid)
	}
	if err := checkFree("the render", filepath.Dir(body.Dir), bookNeed(chaptersLeft(body), body.Spec.Stems)); err != nil {
		return core.Render{}, err
	}
	lr := liveRender{rec: rec, body: body, submitting: true}
	lr.rec.State, lr.rec.UpdatedAt = core.RenderRunning, s.now()
	b := &lr.body
	b.Runs++
	b.Stopping, b.Error, b.Assembling, b.Assembled, b.Finished = false, nil, false, 0, time.Time{}
	b.AssembleJob, b.Output, lr.rec.AudioSeconds = "", nil, 0
	for i := range b.Chapters {
		c := &b.Chapters[i]
		c.Job, c.Fraction, c.Error = "", 0, nil
		if c.State != ChapterDone && c.State != ChapterCached {
			c.State = ChapterPending
		}
	}
	// Persist the generation before SubmitGraph can save even its first
	// job. After a crash the scheduler will restart that job independently.
	s.mu.Lock()
	prev := s.live[id]
	s.mu.Unlock()
	if err := s.reserveRun(ctx, lr); err != nil {
		return rec, err
	}
	if err := s.save(ctx, lr); err != nil {
		s.mu.Lock()
		if prev == nil {
			delete(s.live, id)
		} else {
			s.live[id] = prev
		}
		s.mu.Unlock()
		return rec, err
	}
	return rec, nil
}

// chaptersLeft are the chapters of a render Resume renders again: those
// not done.
func chaptersLeft(b RenderBody) []ChapterSpec {
	var out []ChapterSpec
	for i, ch := range b.Spec.Chapters {
		if i < len(b.Chapters) && (b.Chapters[i].State == ChapterDone || b.Chapters[i].State == ChapterCached) {
			continue
		}
		out = append(out, ch)
	}
	return out
}
