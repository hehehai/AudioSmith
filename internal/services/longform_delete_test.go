package services

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store"
)

// Hold the terminal write before SQLite sees it. Put is an upsert: if a
// delete can overtake it, releasing it brings the render back.
type heldStopStore struct {
	store.Renders
	release chan struct{}
	writing core.RenderState
	fail    error
}

func (s *heldStopStore) Put(ctx context.Context, r core.Render) error {
	s.writing = r.State
	<-s.release
	if s.fail != nil {
		return s.fail
	}
	return s.Renders.Put(ctx, r)
}

func TestLongformDeleteDuringStop(t *testing.T) {
	for _, op := range []string{"DropProject", "Projects.Delete", "Delete", "DeleteCancelled", "DropProjectOnPutError"} {
		t.Run(op, func(t *testing.T) {
			e := newLongformEnv(t, t.TempDir(), false)
			defer e.close()
			p, err := e.svc.Projects.Save(ctx, core.Project{Kind: core.ProjectStory, Title: "Lighthouse"})
			if err != nil {
				t.Fatal(err)
			}
			// Replay just the last chapter's cancellation. The scheduler and
			// SQLite are real, but no other job can race the final update.
			s := e.svc.Longform
			const id = "stopping"
			dir := filepath.Join(e.dir, "renders", id)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(RenderBody{Dir: dir, Stopping: true, Chapters: []RenderChapter{{Job: "last", State: ChapterRendering}}})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.renders.Put(ctx, core.Render{ID: id, ProjectID: p.ID, Kind: p.Kind, Title: p.Title, State: core.RenderRunning, Body: body}); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				checkDeleteDuringStop(t, e, op, id, p.ID, dir)
			})
		})
	}
}

func checkDeleteDuringStop(t *testing.T, e *lfEnv, op, id, project, dir string) {
	s := e.svc.Longform
	gate := &heldStopStore{Renders: s.renders, release: make(chan struct{})}
	if op == "DropProjectOnPutError" {
		gate.fail = errors.New("cannot write terminal state")
	}
	s.renders = gate
	go s.apply(jobs.Job{Owner: OwnerLongform + id, ID: "last", Kind: KindChapter, State: jobs.StateCancelled})
	synctest.Wait()
	if gate.writing != core.RenderStopped {
		close(gate.release)
		t.Fatalf("terminal write not reached: %q", gate.writing)
	}
	if r, _, err := s.Get(ctx, id); err != nil || r.State != core.RenderRunning {
		t.Errorf("before terminal Put: Get returned %s, %v", r.State, err)
	}

	deleteCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var deleteErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		switch op {
		case "DropProject", "DropProjectOnPutError":
			var n int
			n, deleteErr = s.DropProject(deleteCtx, project)
			if n != 1 {
				t.Errorf("dropped %d, want 1", n)
			}
		case "Projects.Delete":
			deleteErr = e.svc.Projects.Delete(deleteCtx, project)
		default:
			deleteErr = s.Delete(deleteCtx, id)
		}
	}()
	synctest.Wait() // the deletion has either waited for Put or completed
	select {
	case <-done:
		t.Errorf("delete overtook terminal Put: %v", deleteErr)
	default:
	}
	if op == "DeleteCancelled" {
		cancel()
		synctest.Wait()
		if !errors.Is(deleteErr, context.Canceled) {
			t.Errorf("cancelled delete: %v", deleteErr)
		}
		if _, err := e.st.Renders().Get(ctx, id); err != nil {
			t.Errorf("cancelled delete lost the record: %v", err)
		}
	}
	close(gate.release)
	<-done
	synctest.Wait()
	if op == "DeleteCancelled" {
		deleteErr = s.Delete(ctx, id) // retry after the write
	}
	if deleteErr != nil {
		t.Error(deleteErr)
	}

	if r, err := e.st.Renders().Get(ctx, id); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("stored render after delete: %s, %v", r.State, err)
	}
	if r, _, err := s.Get(ctx, id); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("live render after delete: %s, %v", r.State, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("render directory after delete: %v", err)
	}
}
