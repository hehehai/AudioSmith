package services

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store"
)

// A stopped book left by the previous process; no job updates in flight.
func coldBook(t *testing.T, e *lfEnv, state core.RenderState, run int) string {
	t.Helper()
	const id = "cold-book"
	b := RenderBody{Spec: storySpec(), Dir: filepath.Join(e.dir, "renders", id), Runs: run, Chapters: []RenderChapter{{State: ChapterPending}, {State: ChapterPending}}}
	if state == core.RenderStopped {
		b.AssembleJob = "old-book"
		b.Chapters[0] = RenderChapter{Job: "old-one", State: ChapterDone}
		b.Chapters[1] = RenderChapter{Job: "old-two", State: ChapterStopped}
	}
	body, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.Renders().Put(ctx, core.Render{ID: id, Title: b.Spec.Title, Kind: b.Spec.Kind, State: state, Body: body}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestLongformResumeDurableBeforeJobs(t *testing.T) {
	e := newLongformEnv(t, t.TempDir(), false)
	defer e.close()
	s := e.svc.Longform
	id := coldBook(t, e, core.RenderStopped, 1)
	checked := false
	inspect := func(j jobs.Job) {
		if j.State != jobs.StateQueued || checked {
			return
		}
		checked = true
		rec, err := e.st.Renders().Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		b, err := DecodeRender(rec)
		if err != nil {
			t.Fatal(err)
		}
		if rec.State != core.RenderRunning || b.Runs != runOf(j) || b.Runs != 2 || b.AssembleJob != "" || b.Chapters[0].Job != "" || b.Chapters[1].Job != "" {
			t.Errorf("first job of run %d: stored %s, run %d, assembly %q", runOf(j), rec.State, b.Runs, b.AssembleJob)
		}
		// Startup reconciliation can overlap a request. This run is not abandoned.
		if err := s.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		if r, _, err := s.Get(ctx, id); err != nil || r.State != core.RenderRunning {
			t.Errorf("during submit: %s, %v", r.State, err)
		}
	}
	e.beforeSave.Store(&inspect)
	if _, err := s.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	if !checked {
		t.Fatal("no jobs submitted")
	}
}

type rejectRunStore struct {
	store.Renders
	err error
}

func (r rejectRunStore) Put(context.Context, core.Render) error { return r.err }

func TestLongformResumeWriteFailure(t *testing.T) {
	e := newLongformEnv(t, t.TempDir(), false)
	defer e.close()
	s := e.svc.Longform
	id := coldBook(t, e, core.RenderStopped, 1)
	fail := errors.New("cannot persist run")
	s.renders = rejectRunStore{s.renders, fail}
	if _, err := s.Resume(ctx, id); !errors.Is(err, fail) {
		t.Fatalf("resume error: %v", err)
	}
	if r, b, err := s.Get(ctx, id); err != nil || r.State != core.RenderStopped || b.Runs != 1 || b.AssembleJob != "old-book" {
		t.Errorf("rollback: %s run %d %q, %v", r.State, b.Runs, b.AssembleJob, err)
	}
	if js, err := s.sched.List(ctx, jobs.Filter{Owner: OwnerLongform + id}); err != nil || len(js) != 0 {
		t.Errorf("jobs: %d, %v", len(js), err)
	}
}

// Crash after SaveJob, before graph IDs reached the render. The recovered
// jobs are visible to the scheduler, but its outbox has not delivered any.
func TestLongformReconcileMissingIDs(t *testing.T) {
	e := newLongformEnv(t, t.TempDir(), false)
	defer e.close()
	s := e.svc.Longform
	id := coldBook(t, e, core.RenderRunning, 2)
	save := func(jid, kind string, state jobs.State, params, result string) {
		t.Helper()
		j := jobs.Job{ID: jid, Spec: jobs.Spec{Kind: kind, Owner: OwnerLongform + id, Lane: jobs.LaneGPU, Params: json.RawMessage(params)}, State: state, Result: json.RawMessage(result)}
		if err := e.st.Jobs().SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	save("a-prev", KindChapter, jobs.StateCancelled, `{"index":0,"run":1}`, "")
	save("b-prev", KindAssemble, jobs.StateFailed, `{"run":1}`, "")
	save("one", KindChapter, jobs.StateSucceeded, `{"index":0,"run":2}`, `{"output":"one.wav"}`)
	save("two", KindChapter, jobs.StateQueued, `{"index":1,"run":2}`, "")
	save("book", KindAssemble, jobs.StateWaiting, `{"run":2}`, "")
	if err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	r, b, err := s.Get(ctx, id)
	if err != nil || r.State != core.RenderRunning || b.AssembleJob != "book" || b.Chapters[0].File != "one.wav" || b.Chapters[1].Job != "two" {
		t.Fatalf("recovered %s, assembly %q, chapters %+v: %v", r.State, b.AssembleJob, b.Chapters, err)
	}
	if _, err := s.ClearChunks(ctx); !errors.Is(err, core.ErrBusy) {
		t.Errorf("clear: %v", err)
	}
	save("two", KindChapter, jobs.StateSucceeded, `{"index":1,"run":2}`, `{"output":"two.wav"}`)
	save("book", KindAssemble, jobs.StateSucceeded, `{"run":2}`, `{"book":"book.wav"}`)
	if err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if r, b, err := s.Get(ctx, id); err != nil || r.State != core.RenderDone || b.Output == nil || b.Output.Book != "book.wav" {
		t.Fatalf("finished: %s, %+v, %v", r.State, b.Output, err)
	}
}
