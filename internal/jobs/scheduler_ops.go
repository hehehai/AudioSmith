package jobs

// Operations on jobs: Cancel, Retry, Get, List and Idle.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// Cancel cancels a job and the jobs waiting on it. A running job's context
// is cancelled; it becomes Cancelled when its executor returns.
func (s *Sched) Cancel(ctx context.Context, id string) error {
	s.mu.Lock()
	e, ok := s.jobs[id]
	if !ok {
		st, isDone := s.done[id]
		s.mu.Unlock()
		if isDone && st != StateInterrupted {
			return nil
		}
		j, err := s.load(ctx, id)
		if err != nil {
			return err
		}
		if j.State != StateInterrupted {
			return nil // finished in an earlier run
		}
		// Interrupted, and no longer in memory: it becomes Cancelled.
		s.mu.Lock()
		if e, ok = s.jobs[id]; !ok {
			e = &entry{job: j, base: j.Attempt}
			s.jobs[id] = e
		}
	}
	defer s.mu.Unlock()
	s.cancelLocked(e, ActorOf(ctx))
	return nil
}

func (s *Sched) cancelLocked(e *entry, by string) {
	switch e.job.State {
	case StateRunning:
		if e.cancel != nil {
			e.cancelBy = by
			e.cancel(errUserCancel)
		}
		// Its dependents are cancelled now, not when it returns.
		for _, d := range s.takeDependents(e.job.ID) {
			if de, ok := s.jobs[d]; ok && !de.job.State.Terminal() {
				s.cancelLocked(de, by)
			}
		}
	case StateWaiting, StateQueued, StateInterrupted:
		s.finishLocked(e, StateCancelled, cancelledError(by))
	}
}

// Retry re-queues a failed, cancelled or interrupted job for a new attempt.
func (s *Sched) Retry(ctx context.Context, id string) error {
	s.mu.Lock()
	e := s.jobs[id]
	if e == nil {
		s.mu.Unlock()
		j, err := s.load(ctx, id)
		if err != nil {
			return err
		}
		e = &entry{job: j}
		s.mu.Lock()
	}
	if unknown := s.unknownDeps([]*entry{e}); len(unknown) > 0 {
		s.mu.Unlock()
		if err := s.lookupDone(ctx, unknown); err != nil {
			return err
		}
		s.mu.Lock()
	}
	defer s.mu.Unlock()
	// A concurrent retry may have reloaded the job while we read the store.
	if current := s.jobs[id]; current != nil {
		e = current
	}
	if s.closed {
		return ErrClosed
	}
	switch e.job.State {
	case StateFailed, StateCancelled, StateInterrupted:
	default:
		return fmt.Errorf("%w: job %s is %s", ErrInvalid, id, e.job.State)
	}
	s.jobs[id] = e // only retain a historical job on a valid retry
	delete(s.done, id)
	if i := slices.Index(s.finished, id); i >= 0 {
		s.finished = slices.Delete(s.finished, i, i+1)
	}
	e.base = e.job.Attempt
	e.notBefore = time.Time{}
	e.job.Err, e.job.Result, e.job.Finished = nil, nil, time.Time{}
	e.job.Progress = Progress{Fraction: -1}
	e.job.State = StateQueued
	if len(e.job.After) > 0 {
		e.job.State = StateWaiting
		s.link(e)
	} else {
		s.ready[id] = e
	}
	s.out(e, nil, true)
	s.evaluate(e)
	s.poke()
	return nil
}

// load reads one job from the store (one not in memory): by id when the
// store can (JobLoader), else by reading every job.
func (s *Sched) load(ctx context.Context, id string) (Job, error) {
	if l, ok := s.opts.Store.(JobLoader); ok {
		j, found, err := l.LoadJob(ctx, id)
		if err != nil {
			return Job{}, err
		}
		if !found {
			return Job{}, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return j, nil
	}
	all, err := s.opts.Store.LoadJobs(ctx, Filter{States: []State{
		StateWaiting, StateQueued, StateRunning, StateSucceeded, StateFailed, StateCancelled, StateInterrupted}})
	if err != nil {
		return Job{}, err
	}
	for _, j := range all {
		if j.ID == id {
			return j, nil
		}
	}
	return Job{}, fmt.Errorf("%w: %s", ErrNotFound, id)
}

func (s *Sched) Get(ctx context.Context, id string) (Job, error) {
	s.mu.Lock()
	if e, ok := s.jobs[id]; ok {
		j := cloneJob(e.job)
		s.mu.Unlock()
		return j, nil
	}
	s.mu.Unlock()
	return s.load(ctx, id)
}

// List returns the jobs f selects, oldest first: the store's, overlaid
// with the (newer) states in memory.
func (s *Sched) List(ctx context.Context, f Filter) ([]Job, error) {
	stored, err := s.opts.Store.LoadJobs(ctx, Filter{States: f.States, Lane: f.Lane, Owner: f.Owner, Kind: f.Kind, Since: f.Since})
	if err != nil {
		return nil, err
	}
	// A live entry supersedes the stored one even when it no longer
	// matches. Use the existing index rather than indexing all history.
	out := make([]Job, 0, len(stored))
	s.mu.Lock()
	for _, j := range stored {
		if s.jobs[j.ID] == nil && f.Match(j) {
			out = append(out, j)
		}
	}
	for _, e := range s.jobs {
		if f.Match(e.job) {
			out = append(out, cloneJob(e.job))
		}
	}
	s.mu.Unlock()
	if len(out) == 0 {
		return nil, nil
	}
	sortJobs(out)
	if f.Limit > 0 && len(out) > f.Limit {
		out = slices.Clone(out[:f.Limit]) // do not retain the rest of the history
	}
	return out, nil
}

func (s *Sched) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.holds) > 0 {
		return false
	}
	for _, e := range s.jobs {
		switch e.job.State {
		case StateWaiting, StateQueued, StateRunning:
			return false
		}
	}
	return true
}

// cancelledError is a cancelled job's Err: Data says who cancelled it
// ({"by": "api"}) when the Cancel's context did (WithActor).
func cancelledError(by string) *Error {
	e := &Error{Code: CodeCancelled, Message: "Cancelled"}
	if by != "" {
		e.Data, _ = json.Marshal(map[string]string{"by": by})
	}
	return e
}
