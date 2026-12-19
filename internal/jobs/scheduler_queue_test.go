package jobs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

func TestDispatchMissingExecutorDoesNotTakeSlot(t *testing.T) {
	s, g, rec := newTestSched(t, nil)
	ctx := t.Context()
	ids, err := s.SubmitGraph(ctx, []Node{
		{Key: "late", Spec: Spec{Kind: "missing", Lane: LaneGPU, Priority: PriorityBackground}},
		{Key: "a", Spec: spec("a", LaneGPU, 0)},
		{Key: "b", Spec: spec("b", LaneGPU, 0)},
		{Key: "early", Spec: Spec{Kind: "missing", Lane: LaneGPU, Priority: PriorityInteractive}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	// The normal jobs have equal creation times. The lower ID wins.
	for _, want := range []string{min(ids["a"], ids["b"]), max(ids["a"], ids["b"])} {
		if got := g.next(t); got.ID != want {
			t.Fatalf("ran %q, want %q", got.ID, want)
		}
		for key, st := range map[string]State{"early": StateFailed, "late": StateQueued} {
			if j, err := s.Get(ctx, ids[key]); err != nil || j.State != st {
				t.Fatalf("%s: %v %v, want %v", key, j.State, err, st)
			}
		}
		g.end(want, "", nil)
	}
	rec.waitState(t, ids["late"], StateFailed)
}

func TestRetryGraphRelinksWaitingJobs(t *testing.T) {
	s, g, rec := newTestSched(t, nil)
	ctx := t.Context()
	ids, err := s.SubmitGraph(ctx, []Node{
		{Key: "root", Spec: spec("root", LaneGPU, 0)},
		{Key: "a", Spec: Spec{Kind: "work", Lane: LaneGPU, After: []string{"root"}}},
		{Key: "b", Spec: Spec{Kind: "work", Lane: LaneGPU, After: []string{"root"}}},
		{Key: "join", Spec: Spec{Kind: "work", Lane: LaneGPU, After: []string{"a", "b"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, ids["root"]); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"root", "a", "b", "join"} {
		if err := s.Retry(ctx, ids[k]); err != nil {
			t.Fatal(k, err)
		}
	}
	if err := s.Cancel(ctx, ids["join"]); err != nil {
		t.Fatal(err)
	}
	if len(s.dependents) != 1 || !slices.Equal(s.dependents[ids["root"]], []string{ids["a"], ids["b"]}) {
		t.Fatalf("stale or missing dependencies: %v", s.dependents)
	}
	if err := s.Retry(ctx, ids["join"]); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		g.end(g.next(t).ID, "", nil)
	}
	rec.waitState(t, ids["join"], StateSucceeded)
	s.mu.Lock()
	if len(s.ready) != 0 {
		t.Errorf("ready queue not empty after completion: %d", len(s.ready))
	}
	s.mu.Unlock()
}

func TestReadyQueueTracksOnlyQueuedJobs(t *testing.T) {
	s, g, rec := newTestSched(t, nil)
	ctx := t.Context()
	nodes := []Node{{Key: "root", Spec: spec("root", LaneGPU, 0)}}
	for i := range 50 {
		nodes = append(nodes, Node{
			Key:  fmt.Sprintf("wait-%02d", i),
			Spec: Spec{Kind: "work", Lane: LaneCPU, After: []string{"root"}},
		})
	}
	ids, err := s.SubmitGraph(ctx, nodes)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	if len(s.jobs) != 51 || len(s.ready) != 1 || s.ready[ids["root"]] == nil {
		s.mu.Unlock()
		t.Fatalf("before start: jobs=%d ready=%d", len(s.jobs), len(s.ready))
	}
	s.mu.Unlock()
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	got := g.next(t)
	if got.ID != ids["root"] {
		t.Fatalf("ran %q, want root", got.ID)
	}
	s.mu.Lock()
	if len(s.ready) != 0 {
		s.mu.Unlock()
		t.Fatalf("while root runs, ready=%d want 0", len(s.ready))
	}
	s.mu.Unlock()
	if err := s.Cancel(ctx, ids["root"]); err != nil {
		t.Fatal(err)
	}
	g.end(got.ID, "", context.Canceled)
	rec.waitState(t, ids["wait-49"], StateCancelled)
	s.mu.Lock()
	if len(s.ready) != 0 || len(s.dependents) != 0 {
		s.mu.Unlock()
		t.Fatalf("after cancel: ready=%d dependents=%d", len(s.ready), len(s.dependents))
	}
	s.mu.Unlock()
}

type historyLookup struct {
	*MemStore
	calls            int
	started, release chan struct{}
}

func (l *historyLookup) LoadJob(ctx context.Context, id string) (Job, bool, error) {
	l.calls++
	if l.calls == 1 {
		close(l.started)
		<-l.release
	}
	return l.MemStore.LoadJob(ctx, id)
}

func TestSharedDependencyAtStart(t *testing.T) {
	for _, closing := range []bool{false, true} {
		ctx := t.Context()
		store := &historyLookup{MemStore: NewMemStore(), started: make(chan struct{}), release: make(chan struct{})}
		store.SaveJob(ctx, Job{ID: "past", State: StateSucceeded})
		for _, id := range []string{"a", "b"} {
			store.SaveJob(ctx, Job{ID: id, State: StateWaiting, Spec: Spec{Lane: LaneGPU, Kind: "work", After: []string{"past"}}})
		}
		s := New(Options{Store: store, Slots: map[Lane]int{LaneGPU: 0}})
		t.Cleanup(func() { s.Close() })
		started := make(chan error, 1)
		go func() { started <- s.Start(ctx) }()
		<-store.started
		var want error
		if closing {
			want = ErrClosed
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
		close(store.release)
		if got := <-started; !errors.Is(got, want) || store.calls != 1 {
			t.Fatalf("Start: %v (want %v), reads %d (want 1)", got, want, store.calls)
		}
		if !closing {
			if err := s.Retry(ctx, "past"); !errors.Is(err, ErrInvalid) {
				t.Fatalf("retry succeeded job: %v", err)
			}
			s.mu.Lock()
			if s.jobs["past"] != nil || s.jobs["a"].job.State != StateQueued || s.jobs["b"].job.State != StateQueued || len(s.ready) != 2 {
				t.Error("invalid retry retained history, or dependents not ready")
			}
			s.mu.Unlock()
		}
	}
}

func TestHistoryOverlayBeforeLimit(t *testing.T) {
	rows := []Job{{ID: "a", State: StateSucceeded}, {ID: "c", State: StateSucceeded}}
	s := New(Options{Store: history{rows: rows}})
	defer s.Close()
	s.jobs["a"] = &entry{job: Job{ID: "a", State: StateQueued}}
	s.jobs["b"] = &entry{job: Job{ID: "b", State: StateSucceeded, Result: []byte(`{}`)}}
	js, err := s.List(t.Context(), Filter{States: []State{StateSucceeded}, Limit: 1})
	if err != nil || len(js) != 1 || js[0].ID != "b" {
		t.Fatalf("history: %v %v", js, err)
	}
	js[0].Result[0] = 'x'
	if j, _ := s.Get(t.Context(), "b"); string(j.Result) != "{}" {
		t.Fatal("List returned live job data")
	}
}
