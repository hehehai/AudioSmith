package services

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// Stop inside the scheduler's first SaveJob. The graph has not been made
// visible yet: even knowing its IDs here would not suffice to cancel it.
func TestLongformStopDuringSubmit(t *testing.T) {
	for _, tc := range []struct {
		name             string
		resume, audition bool
	}{
		{"Start", false, false}, {"Resume", true, false},
		{"Audition", false, true}, {"ResumeAudition", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newLongformEnv(t, t.TempDir(), false)
			defer e.close()
			// Hold the lane so the scheduler cannot finish the job before Stop.
			_, release, err := e.sched.Hold(ctx, jobs.LaneGPU, jobs.PriorityNormal)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			s := e.svc.Longform
			spec := storySpec()
			if tc.audition {
				spec.Audition, spec.Chapters = true, spec.Chapters[:1]
			}
			var r core.Render
			run := 1
			if tc.resume {
				r, err = s.Start(ctx, spec)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Stop(ctx, r.ID); err != nil {
					t.Fatal(err)
				}
				e.wait(t, r.ID)
				run++
			}
			var stopped atomic.Bool
			save := func(j jobs.Job) {
				if j.State == jobs.StateQueued && runOf(j) == run && stopped.CompareAndSwap(false, true) {
					if err := s.Stop(jobs.WithActor(ctx, "api"), strings.TrimPrefix(j.Owner, OwnerLongform)); err != nil {
						t.Error(err)
					}
				}
			}
			e.beforeSave.Store(&save)
			if tc.resume {
				r, err = s.Resume(ctx, r.ID)
			} else {
				r, err = s.Start(ctx, spec)
			}
			if err != nil || !stopped.Load() {
				t.Fatalf("submit: %v, stopped: %v", err, stopped.Load())
			}
			_, body, err := s.Get(ctx, r.ID)
			if err != nil || body.Runs != run || len(body.Chapters) != len(spec.Chapters) {
				t.Fatalf("run %d: %+v, %v", run, body, err)
			}
			check := func(id string) {
				t.Helper()
				j, err := e.sched.Get(ctx, id)
				// The book is cancelled transitively; only explicit chapter
				// cancellations carry the caller's actor.
				if err != nil || j.State != jobs.StateCancelled || runOf(j) != run || j.Err == nil || (j.Kind == KindChapter && string(j.Err.Data) != `{"by":"api"}`) {
					t.Errorf("job %s: %s, run %d, reason %+v, %v", id, j.State, runOf(j), j.Err, err)
				}
			}
			for _, c := range body.Chapters {
				check(c.Job)
			}
			if !tc.audition {
				check(body.AssembleJob)
			}
			if !t.Failed() {
				r, body = e.wait(t, r.ID)
				if body.Stopping || (!tc.audition && r.State != core.RenderStopped) {
					t.Fatalf("settled: %s, stopping %v", r.State, body.Stopping)
				}
			}
		})
	}
}

// A synchronous scheduler lets job updates overtake SubmitGraph's return
// and run inside Cancel. Neither callback should need a lock the caller holds.
type stopGraph struct {
	jobs.Scheduler
	submit func([]jobs.Node) (map[string]string, error)
	cancel func(context.Context, string) error
}

func (g *stopGraph) SubmitGraph(_ context.Context, nodes []jobs.Node) (map[string]string, error) {
	return g.submit(nodes)
}

func (g *stopGraph) Cancel(ctx context.Context, id string) error {
	return g.cancel(ctx, id)
}

func TestLongformStopDuringSubmitUpdates(t *testing.T) {
	for _, mode := range []string{"partial", "cached", "assembled", "error", "resumed"} {
		t.Run(mode, func(t *testing.T) {
			s := newEnv(t, nil).svc.Longform
			g := &stopGraph{Scheduler: s.sched}
			s.sched = g
			var id string
			var cancelled []string
			cancelErr := errors.New("cannot cancel")
			graph := map[string]jobs.Job{}
			apply := func(key string, state jobs.State) {
				j := graph[key]
				j.State = state
				if state == jobs.StateSucceeded {
					j.Result = []byte(`{"reused":true}`)
				}
				s.apply(j)
			}
			g.submit = func(nodes []jobs.Node) (map[string]string, error) {
				ids := map[string]string{}
				for _, n := range nodes {
					ids[n.Key] = "job-" + n.Key
					graph[n.Key] = jobs.Job{ID: ids[n.Key], Spec: n.Spec}
				}
				id = strings.TrimPrefix(nodes[0].Spec.Owner, OwnerLongform)
				if mode == "partial" {
					apply("c0", jobs.StateRunning)
				}
				if err := s.Stop(ctx, id); err != nil {
					t.Fatal(err)
				}
				switch mode {
				case "partial":
					if !slices.Equal(cancelled, []string{"job-c0"}) {
						t.Errorf("known job not cancelled immediately: %v", cancelled)
					}
					apply("c1", jobs.StateQueued) // ID filled after Stop, before return
				case "cached", "assembled":
					apply("c0", jobs.StateSucceeded)
					apply("c1", jobs.StateSucceeded)
					r, b, _ := s.Get(ctx, id)
					if r.State != core.RenderRunning || !b.Stopping {
						t.Errorf("settled before assembly: %s, stopping %v", r.State, b.Stopping)
					}
					if mode == "assembled" {
						apply("book", jobs.StateSucceeded)
					}
				}
				return ids, nil
			}
			g.cancel = func(cancelCtx context.Context, job string) error {
				cancelled = append(cancelled, job)
				if mode == "error" {
					if job == "job-c0" {
						return jobs.ErrNotFound
					}
					return cancelErr
				}
				apply(strings.TrimPrefix(job, "job-"), jobs.StateCancelled)
				if mode == "resumed" && job == "job-book" {
					g.submit = func([]jobs.Node) (map[string]string, error) {
						return map[string]string{"c0": "new-0", "c1": "new-1", "book": "new-book"}, nil
					}
					if _, err := s.Resume(ctx, id); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			}
			out, err := s.Start(ctx, storySpec())
			r, b, getErr := s.Get(ctx, id)
			want := []string{"job-c0", "job-c1", "job-book"}
			if mode == "resumed" {
				if !errors.Is(err, core.ErrNotFound) || out.ID != "" || getErr != nil || b.Runs != 2 || b.Stopping || !slices.Equal(cancelled, want) {
					t.Fatalf("resumed in Cancel: %s, %v, %v; run %d; cancelled %v", out.ID, err, getErr, b.Runs, cancelled)
				}
				return
			}
			if out.State != r.State {
				t.Errorf("Start returned stale state %q, want %q", out.State, r.State)
			}
			state := core.RenderStopped
			switch mode {
			case "error":
				if !errors.Is(err, cancelErr) || errors.Is(err, jobs.ErrNotFound) {
					t.Errorf("cancel error: %v", err)
				}
				state = core.RenderRunning
			case "cached":
				want = []string{"job-book"}
			case "assembled":
				want, state = nil, core.RenderDone
			}
			if !slices.Equal(cancelled, want) || r.State != state || getErr != nil || (mode != "error" && err != nil) {
				t.Fatalf("cancelled %v, want %v; render %s, want %s; errors %v, %v; chapters %+v", cancelled, want, r.State, state, err, getErr, b.Chapters)
			}
		})
	}
}

func TestLongformResumeKeepsResults(t *testing.T) {
	for _, state := range []core.RenderState{core.RenderDone, core.RenderStopped} {
		t.Run(string(state), func(t *testing.T) {
			s := newEnv(t, nil).svc.Longform
			const id = "prior"
			b := RenderBody{Spec: storySpec(), Runs: 1, Dir: t.TempDir(), Chapters: []RenderChapter{{State: ChapterDone}, {State: ChapterCached}}}
			if state == core.RenderDone {
				b.Output = &AssembleResult{Book: "finished.wav"}
			}
			if err := s.save(ctx, liveRender{rec: core.Render{ID: id, State: state, Kind: b.Spec.Kind}, body: b}); err != nil {
				t.Fatal(err)
			}
			g := &stopGraph{Scheduler: s.sched}
			s.sched = g
			g.submit = func([]jobs.Node) (map[string]string, error) {
				if state == core.RenderDone {
					t.Fatal("resubmitted a finished book")
				}
				if err := s.Stop(ctx, id); err != nil {
					t.Fatal(err)
				}
				return nil, jobs.ErrClosed
			}
			_, err := s.Resume(ctx, id)
			r, after, getErr := s.Get(ctx, id)
			if getErr != nil || after.Done() != 2 || len(chaptersLeft(after)) != 0 || after.Stopping {
				t.Fatalf("prior chapters: %+v, %v", after, getErr)
			}
			if state == core.RenderDone {
				if !errors.Is(err, core.ErrInvalid) || r.State != state || after.Runs != 1 || after.Output == nil || after.Output.Book != b.Output.Book {
					t.Fatalf("finished book: %+v, %v", after, err)
				}
			} else if !errors.Is(err, jobs.ErrClosed) || r.State != core.RenderFailed || after.Runs != 2 {
				t.Fatalf("submission failed: %+v, %v", after, err)
			}
		})
	}
}
