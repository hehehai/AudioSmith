package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

func taskQueue(a *app, n int, separate bool) {
	for i := range n {
		id := fmt.Sprintf("Task %04d", i)
		kind := "batch"
		if separate {
			kind = id
		}
		a.jobList[id] = jobs.Job{ID: id, Kind: kind, Title: id, State: jobs.StateQueued}
	}
}

func TestTasksLargeQueues(t *testing.T) {
	const n = 1200
	for _, separate := range []bool{false, true} {
		t.Run(fmt.Sprintf("separate=%t", separate), func(t *testing.T) {
			a, _, tt := newTestApp(t)
			frames(tt)
			taskQueue(a, n, separate)
			before := tt.Stats().Made
			a.navigate("/tasks")
			a.bump()
			frames(tt)
			enter := tt.Stats().Made - before
			before = tt.Stats().Made
			a.bumpLive()
			frames(tt)
			live := tt.Stats().Made - before
			t.Logf("%d waiting, %d cards: enter=%d live=%d made, texts=%d", n, len(a.actCards), enter, live, len(tt.Texts()))
			if enter > 900 || live != 0 || tt.HasText("Task 1199") {
				t.Fatal("built offscreen tasks")
			}
			if !tt.HasText("Task 0000") || !tt.HasText("Waiting") {
				t.Fatalf("first task missing")
			}
			if !separate {
				for range 3 {
					tt.Scroll(ui.Point{X: 700, Y: 360}, 0, 200000)
					frames(tt)
				}
				if !tt.HasText("Task 1199") || tt.HasText("Task 0000") {
					t.Fatalf("end of list: %q", tt.Texts())
				}
				return
			}
			before = tt.Stats().Made
			if err := tt.Click("Tasks and notifications"); err != nil {
				t.Fatal(err)
			}
			frames(tt)
			made := tt.Stats().Made - before
			t.Logf("bell=%d", made)
			if made > 1000 || !tt.HasText("View all") || tt.HasText("Task 1199") {
				t.Fatal("bell built offscreen cards")
			}
		})
	}
}

func TestTasksBatchIdle(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/batch")
	frames(tt)
	a.batch.jobs = map[string]map[string]jobs.Job{"dub": {"j": {ID: "j", State: jobs.StateQueued}}}
	a.bump()
	frames(tt)
	ticks := liveTicks(a)
	tt.Advance(10 * time.Second)
	if ticks() != 0 {
		t.Errorf("queued batch: %d live updates in 10 s", ticks())
	}
}

func TestTasksFocusCancel(t *testing.T) {
	a, eng, tt := newTestApp(t)
	taskQueue(a, 1200, false)
	// No activity group: the first Cancel button belongs to the first job.
	for id, j := range a.jobList {
		j.Owner = "preview:" + id
		a.jobList[id] = j
	}
	id := "Task 1199"
	eng.jobs[id] = a.jobList[id]
	a.navigate("/tasks")
	frames(tt)
	eng.progress(id, "generating", 0.2, 1)
	frames(tt)
	first, ok := tt.Find(id)
	if !ok || !tt.HasText("Generating… · 20%") {
		t.Fatalf("running row: %q", tt.Texts())
	}
	if err := tt.Focus("Cancel"); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		eng.progress(id, "generating", float64(30+i)/100, 2)
		tt.Frame()
	}
	if !tt.Focused("Cancel") || !tt.HasText("Generating… · 39%") {
		t.Fatalf("lost focus or progress: %q", tt.Texts())
	}
	if r, ok := tt.Find(id); !ok || r.Y != first.Y {
		t.Errorf("first row moved from %+v to %+v", first, r)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if r := eng.last(t); r.Cmd != "cancel" || r.ID != id {
		t.Fatalf("cancelled %+v, want %s", r, id)
	}
	eng.cancelled(id)
	frames(tt)
	if tt.HasText(id) || !tt.HasText("Task 0000") {
		t.Fatalf("after removal: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if r := eng.last(t); r.Cmd != "cancel" || r.ID != "Task 0000" {
		t.Fatalf("cancelled %+v, want first waiting job", r)
	}
}

func TestActivityClockOnlyWhileShown(t *testing.T) {
	a, _, tt := newTestApp(t)
	clk := useTestClock(a, tt)
	a.dict = &dictSession{phase: dictListening, started: clk.now}
	a.bump()
	frames(tt)
	ticks := liveTicks(a)
	idle := func() {
		t.Helper()
		tt.Advance(time.Second) // let navigation and hover effects settle
		before := tt.Stats().Frames
		clk.advance(10 * time.Second)
		if f := tt.Stats().Frames - before; f > 2 || ticks() > 0 {
			t.Fatalf("idle clock: %d frames, %d global ticks", f, ticks())
		}
	}
	idle()
	a.navigate("/tasks")
	frames(tt)
	clk.advance(time.Second)
	if !tt.HasText("0:11") || ticks() != 0 {
		t.Fatalf("mounted clock: %q", tt.Texts())
	}
	tt.SetWindowHidden(true)
	frames(tt)
	idle()
	tt.SetWindowHidden(false)
	frames(tt)
	if !tt.HasText("0:21") {
		t.Fatalf("on show: %q", tt.Texts())
	}
	a.navigate("/studio")
	frames(tt)
	idle()
	if err := tt.Click("Tasks and notifications"); err != nil {
		t.Fatal(err)
	}
	clk.advance(time.Second)
	if !tt.HasText("0:32") {
		t.Fatalf("open bell: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt)
	idle()
}
