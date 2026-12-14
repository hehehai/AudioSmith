package services

import (
	"context"
	"errors"
	"time"

	"github.com/hehehai/AudioSmith/internal/jobs"
)

// Interrupted jobs need an explicit retry: they do not block deletion.
var activeStates = []jobs.State{jobs.StateWaiting, jobs.StateQueued, jobs.StateRunning}

func activeJobs(ctx context.Context, s jobs.Scheduler, owner string) ([]jobs.Job, error) {
	if s == nil {
		return nil, nil
	}
	return s.List(ctx, jobs.Filter{Owner: owner, States: activeStates})
}

// cancelJobs includes interrupted jobs. A List failure (second error)
// leaves the saved run alone; individual cancellation failures (first
// error) are reported after the run has been marked cancelled.
func cancelJobs(ctx context.Context, s jobs.Scheduler, owner string) (cancelErr, listErr error) {
	if s == nil {
		return nil, nil
	}
	all, err := s.List(ctx, jobs.Filter{Owner: owner})
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, j := range all {
		if err := s.Cancel(ctx, j.ID); err != nil && !errors.Is(err, jobs.ErrNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...), nil
}

// awaitStopped keeps a cancelled job's files until its worker stops writing.
func awaitStopped(ctx context.Context, s jobs.Scheduler, owner string, limit time.Duration, busy func(title string) error) error {
	if limit == 0 {
		limit = 15 * time.Second
	}
	deadline := time.Now().Add(limit)
	var timer *time.Timer
	for {
		active, err := activeJobs(ctx, s, owner)
		if err != nil || len(active) == 0 {
			return err
		}
		if time.Now().After(deadline) {
			return busy(active[0].Title)
		}
		wait := min(time.Until(deadline), 50*time.Millisecond)
		if timer == nil {
			timer = time.NewTimer(wait)
			defer timer.Stop()
		} else {
			timer.Reset(wait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
}
