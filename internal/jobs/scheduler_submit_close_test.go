package jobs

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

// Block after the last record reaches storage, before SubmitGraph can
// publish the graph. A rejected graph must not run at the next startup.
type pendingGraphStore struct {
	*MemStore
	release chan struct{}
	held    bool
}

func (m *pendingGraphStore) SaveJob(ctx context.Context, j Job) error {
	if err := m.MemStore.SaveJob(ctx, j); err != nil {
		return err
	}
	if j.State == StateWaiting && j.Kind == "book" {
		m.held = true
		<-m.release
	}
	return nil
}

func TestCloseDuringGraphCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &pendingGraphStore{MemStore: NewMemStore(), release: make(chan struct{})}
		s := New(Options{Store: store})
		submitted, closed := make(chan error, 1), make(chan error, 1)
		ctx := context.Background()
		go func() {
			_, err := s.SubmitGraph(ctx, []Node{
				{Key: "chapter", Spec: Spec{Kind: "chapter", Lane: LaneGPU}},
				{Key: "book", Spec: Spec{Kind: "book", Lane: LaneCPU, After: []string{"chapter"}}},
			})
			submitted <- err
		}()
		synctest.Wait()
		if !store.held {
			t.Fatal("did not reach graph commit")
		}
		go func() { closed <- s.Close() }()
		synctest.Wait()
		if len(closed) != 0 {
			t.Error("Close returned before submission cleanup")
		}
		close(store.release)
		if err := <-submitted; !errors.Is(err, ErrClosed) {
			t.Fatalf("submit: %v", err)
		}
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
		if jobs, err := store.LoadJobs(ctx, Filter{}); err != nil || len(jobs) != 0 {
			t.Fatalf("%d rejected jobs would restart: %v", len(jobs), err)
		}
	})
}
