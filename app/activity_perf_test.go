package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// One running item feeding the activity bell while an export queue waits.
func BenchmarkActivityUpdate(b *testing.B) {
	for _, n := range []int{0, 1, 200} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			a := &app{}
			a.models = make(map[string]*modelState)
			for _, e := range catalog.Builtin().Entries {
				a.model(e)
			}
			a.jobList = make(map[string]jobs.Job)
			for i := range n {
				j := jobs.Job{ID: strconv.Itoa(i), Spec: jobs.Spec{Kind: "media.encode"}, State: jobs.StateQueued, Created: time.Unix(int64(i), 0)}
				if i == 0 {
					j.State = jobs.StateRunning
				}
				a.jobsChanged(j)
			}
			a.buildActivity()
			j := a.jobList["0"]
			b.ReportAllocs()
			for b.Loop() {
				if n > 0 {
					j.Progress.Fraction = 1 - j.Progress.Fraction
					a.jobsChanged(j)
				}
				a.buildActivity()
			}
		})
	}
}

func TestActivityOrderFollowsUpdates(t *testing.T) {
	a := &app{}
	a.jobList = make(map[string]jobs.Job)
	at := time.Unix(100, 0)
	first := jobs.Job{ID: "a", State: jobs.StateQueued, Created: at}
	second := jobs.Job{ID: "b", State: jobs.StateQueued, Created: at}
	a.jobsChanged(second)
	a.jobsChanged(first)
	if list := a.activeJobs(); len(list) != 2 || list[0].ID != "a" {
		t.Fatal("equal times should sort by ID")
	}
	second.State = jobs.StateRunning
	a.jobsChanged(second)
	if a.activeJobs()[0].ID != "b" {
		t.Fatal("running job did not move first")
	}
	second.Progress.Fraction = .72
	a.jobsChanged(second)
	if a.activeJobs()[0].Progress.Fraction != .72 {
		t.Fatal("stale progress")
	}
	second.State = jobs.StateInterrupted
	a.jobsChanged(second)
	third := jobs.Job{ID: "c", State: jobs.StateQueued, Created: at.Add(-time.Second)}
	a.jobsChanged(third)
	if list := a.activeJobs(); len(list) != 2 || list[0].ID != "c" || list[1].ID != "a" {
		t.Fatal("same-size replacement did not invalidate the list")
	}
}
