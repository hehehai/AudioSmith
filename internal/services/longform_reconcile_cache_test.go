package services

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
)

// A crash after SubmitGraph but before the render's second Put leaves
// the chapter in SQLite without its ID in the render. At restart the
// scheduler can dispatch it before the first update reaches Longform.
func TestLongformReconcileProtectsRestartedChapter(t *testing.T) {
	dir := t.TempDir()
	st, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := core.Render{ID: "preview", Kind: core.ProjectStory, Audition: true, State: core.RenderRunning,
		Body: []byte(`{"runs":1,"chapters":[{"state":"pending"}]}`)}
	if err := st.Renders().Put(ctx, r); err != nil {
		t.Fatal(err)
	}
	j := jobs.Job{ID: "chapter", State: jobs.StateQueued, Spec: jobs.Spec{
		Owner: OwnerLongform + r.ID, Kind: KindChapter, Lane: jobs.LaneGPU, Idempotent: true,
		Params: json.RawMessage(`{"render":"preview","run":1,"index":0}`)}}
	if err := st.Jobs().SaveJob(ctx, j); err != nil {
		t.Fatal(err)
	}

	bus := core.NewBus()
	release := make(chan struct{})
	sched := jobs.New(jobs.Options{Store: st.Jobs(), Publish: func(u jobs.Updated) {
		<-release
		bus.Publish(u)
	}})
	svc := New(Config{Store: st, Bus: bus, Scheduler: sched, CacheDir: filepath.Join(dir, "cache")})
	defer svc.Close(ctx)
	defer sched.Close()
	defer close(release)
	started := make(chan struct{})
	sched.Register(KindChapter, jobs.ExecutorFunc(func(ctx context.Context, _ jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}))
	if err := sched.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("chapter did not restart")
	}

	s := svc.Longform
	chunk := filepath.Join(s.ChunkDir(), "shared.wav")
	if err := os.WriteFile(chunk, []byte("chunk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if rec, _, err := s.Get(ctx, r.ID); err != nil || rec.State != core.RenderRunning {
		t.Errorf("reconciled active chapter: %s, %v", rec.State, err)
	}
	if n, err := s.ClearChunks(ctx); n != 0 || !errors.Is(err, core.ErrBusy) {
		t.Errorf("clear during restarted chapter: freed %d bytes, %v", n, err)
	}
	if _, err := os.Stat(chunk); err != nil {
		t.Errorf("chapter lost its chunk: %v", err)
	}
}

type rejectPreviewStore struct {
	store.Renders
	err error
}

func (s rejectPreviewStore) Put(ctx context.Context, r core.Render) error {
	if r.Audition {
		return s.err
	}
	return s.Renders.Put(ctx, r)
}

// A failed write for the newest preview must not leave an older book
// marked running: there will be no more updates for its terminal jobs.
func TestLongformReconcileContinuesAfterWriteError(t *testing.T) {
	e := newLongformEnv(t, t.TempDir(), false)
	defer e.close()
	s := e.svc.Longform
	for _, r := range []core.Render{
		{ID: "preview", Kind: core.ProjectStory, State: core.RenderRunning, Audition: true, CreatedAt: time.Now(),
			Body: []byte(`{"runs":1,"chapters":[{"state":"pending"}]}`)},
		{ID: "book", Kind: core.ProjectStory, State: core.RenderRunning,
			Body: []byte(`{"runs":1,"chapters":[{"state":"rendering","job":"chapter"}],"assembleJob":"assembly"}`)},
	} {
		if err := s.renders.Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, j := range []jobs.Job{
		{ID: "chapter", Spec: jobs.Spec{Kind: KindChapter, Lane: jobs.LaneGPU}},
		{ID: "assembly", Spec: jobs.Spec{Kind: KindAssemble, Lane: jobs.LaneCPU}},
	} {
		j.State, j.Owner, j.Params = jobs.StateFailed, OwnerLongform+"book", json.RawMessage(`{"run":1}`)
		if err := e.st.Jobs().SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	fail := errors.New("cannot save preview")
	s.renders = rejectPreviewStore{s.renders, fail}
	if err := s.Reconcile(ctx); !errors.Is(err, fail) {
		t.Errorf("preview write: %v", err)
	}
	if r, err := e.st.Renders().Get(ctx, "book"); err != nil || r.State != core.RenderFailed {
		t.Errorf("book after reconciliation: %s, %v", r.State, err)
	}
}
