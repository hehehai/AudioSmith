package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// While a job runs, its progress, the clocks and the activity cards'
// times make only the live parts again (live.go), not the pages: an open
// menu stays open, a word being composed stays, and the scroll and the
// focus stay where they were (thread #205, round 2).

// testClock is the jobs' clock (a.clock) on the Tester's time.
type testClock struct {
	now time.Time
	tt  *ui.Tester
}

func useTestClock(a *app, tt *ui.Tester) *testClock {
	c := &testClock{now: time.Now(), tt: tt}
	a.clock = func() time.Time { return c.now }
	return c
}

func (c *testClock) advance(d time.Duration) {
	c.now = c.now.Add(d)
	c.tt.Advance(d)
}

// runningTake starts a take in the Studio and reports its first progress.
func runningTake(t *testing.T, a *app, eng *fakeEngine, tt *ui.Tester) string {
	t.Helper()
	a.text = "Hello from AudioSmith. This voice was generated on your Mac with MLX."
	a.bump()
	frames(tt)
	a.generate()
	if a.job == nil || a.job.id == "" {
		t.Fatal("no job")
	}
	id := a.job.id
	eng.progress(id, "generating", 0.1, 0.5)
	frames(tt)
	return id
}

// progressFor reports progress of id and lets the clocks run, n times.
func progressFor(eng *fakeEngine, clk *testClock, id string, n int) {
	for i := range n {
		eng.progress(id, "generating", 0.1+0.8*float64(i+1)/float64(n), float64(i+1))
		clk.advance(time.Second)
		frames(clk.tt)
	}
}

func TestLiveProgressKeepsAMenuOpen(t *testing.T) {
	a, eng, tt := newTestApp(t)
	clk := useTestClock(a, tt)
	id := runningTake(t, a, eng, tt)
	if err := tt.Click(i18n.T("Insert")); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if !a.composer.insertOpen || !tt.HasText(i18n.T("One second")) {
		t.Fatalf("the Insert menu did not open: %q", tt.Texts())
	}
	revs := a.rev.Peek()
	progressFor(eng, clk, id, 6)
	if d := a.rev.Peek() - revs; d != 0 {
		t.Errorf("the take's progress and clock bumped the window %d times", d)
	}
	if !tt.HasText(i18n.T("One second")) {
		t.Errorf("the Insert menu closed: %q", tt.Texts())
	}
	// The live parts did follow: the audio made so far and the clock.
	if !tt.HasText(i18n.T("%.1f s of audio · ", 6.0) + i18n.T("%.0f s", a.since(a.job.started).Seconds())) {
		t.Errorf("the job's status did not follow: %q", tt.Texts())
	}
	// A change of state still builds the Studio again.
	eng.succeed(id, nil)
	frames(tt)
	if a.rev.Peek() == revs {
		t.Error("the job's end did not build the window again")
	}
}

func TestLiveProgressKeepsComposing(t *testing.T) {
	a, eng, tt := newTestApp(t)
	clk := useTestClock(a, tt)
	id := runningTake(t, a, eng, tt)
	a.navigate("/models")
	frames(tt)
	if err := tt.Focus(i18n.T("Search models")); err != nil {
		t.Fatal(err)
	}
	tt.Compose("hui", 3)
	frames(tt)
	progressFor(eng, clk, id, 4)
	if !tt.Focused(i18n.T("Search models")) {
		t.Fatal("the search lost the keyboard")
	}
	tt.Type("会")
	frames(tt)
	if a.modelsFind != "会" {
		t.Errorf("composed %q into the search, want 会", a.modelsFind)
	}
}

func TestLiveProgressKeepsScrollAndFocus(t *testing.T) {
	a, eng, tt := newTestApp(t)
	clk := useTestClock(a, tt)
	id := runningTake(t, a, eng, tt)
	a.navigate("/tasks") // its cards and rows show the progress
	frames(tt)
	a.navigate("/models")
	frames(tt)
	tt.Scroll(ui.Point{X: 700, Y: 400}, 0, 400)
	frames(tt)
	mark := "Standard voices" // a model card, under the fold's top
	before, ok := tt.Find(mark)
	if !ok {
		t.Fatalf("no model card to follow: %q", tt.Texts())
	}
	if err := tt.Focus(i18n.T("Search models")); err != nil {
		t.Fatal(err)
	}
	progressFor(eng, clk, id, 4)
	after, _ := tt.Find(mark)
	if after.Y != before.Y {
		t.Errorf("the page scrolled from %.0f to %.0f as the job went on", before.Y, after.Y)
	}
	if !tt.Focused(i18n.T("Search models")) {
		t.Error("the search lost the keyboard")
	}
}

// The Tasks page's card follows the job's progress without building the
// page again.
func TestLiveTasksFollow(t *testing.T) {
	a, eng, tt := newTestApp(t)
	useTestClock(a, tt)
	id := runningTake(t, a, eng, tt)
	a.navigate("/tasks")
	frames(tt)
	revs := a.rev.Peek()
	eng.progress(id, "generating", 0.42, 2)
	frames(tt)
	if a.rev.Peek() != revs {
		t.Errorf("progress bumped the window %d times", a.rev.Peek()-revs)
	}
	if !tt.HasText("42%") && !tt.HasText(i18n.T("Generating")+" · 42%") {
		t.Errorf("the task did not follow: %q", tt.Texts())
	}
}

func TestProgressOnly(t *testing.T) {
	run := jobs.Job{ID: "j", State: jobs.StateRunning, Progress: jobs.Progress{Stage: "generating", Fraction: 0.1}}
	more := run
	more.Progress.Fraction, more.Progress.AudioSeconds = 0.5, 2
	if !progressOnly(run, more) {
		t.Error("the fraction and the audio: not progress only")
	}
	stage := more
	stage.Progress.Stage = "writing"
	if progressOnly(more, stage) {
		t.Error("a new stage: progress only")
	}
	done := more
	done.State = jobs.StateSucceeded
	if progressOnly(more, done) {
		t.Error("the end: progress only")
	}
	if !progressOnly(done, done) {
		t.Error("the same update seen twice: not live")
	}
}
