package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

// Keep the main window mounted. Pending work must be constant even if
// events are delivered one by one, without relying on a frame to drain it.
func TestMainRefreshHiddenBurst(t *testing.T) {
	a, _, tt := newTestApp(t)
	useTestClock(a, tt)
	a.trJob = &trJob{owner: "x", title: "meeting.m4a", started: a.now()}
	a.navigate("/transcripts")
	frames(tt)
	builds := 0
	a.onPageBuild = func() { builds++ }
	stage := readPtr(a, &a.trJob.stage)
	for round := range 4 {
		tt.SetWindowHidden(true)
		builds = 0
		prev := stage.Peek()
		rev, live, toast := a.rev.Peek(), a.live.Peek(), a.toastRev.Peek()
		for i := range 128 {
			a.post(func() {
				a.trJob.stage = fmt.Sprintf("part %d-%d", round, i)
				a.toast(a.trJob.stage)
				if i == 1 {
					a.bumpLater()
					return
				}
				a.markLive()
			})
		}
		frames(tt)
		want := fmt.Sprintf("part %d-127", round)
		if a.trJob.stage != want || len(a.toasts) != 1 || a.toasts[0] != want || a.bumpQueued {
			t.Fatalf("hidden: stage %q, %d toasts, queued %v", a.trJob.stage, len(a.toasts), a.bumpQueued)
		}
		if builds != 0 || stage.Peek() != prev || a.rev.Peek() != rev || a.live.Peek() != live || a.toastRev.Peek() != toast {
			t.Fatalf("hidden: %d builds, stage %q, rev/live/toast +%d/%d/%d", builds, stage.Peek(), a.rev.Peek()-rev, a.live.Peek()-live, a.toastRev.Peek()-toast)
		}
		tt.SetWindowHidden(false)
		if !tt.HasText(want+" · "+formatDuration(0)) || !tt.HasText(want) || stage.Peek() != want {
			t.Fatalf("first visible frame: stage %q, texts %q", stage.Peek(), tt.Texts())
		}
		frames(tt)
		if builds != 1 || a.rev.Peek() != rev+1 || a.live.Peek() != live || a.toastRev.Peek() != toast+1 {
			t.Fatalf("shown: %d builds, rev/live/toast +%d/%d/%d", builds, a.rev.Peek()-rev, a.live.Peek()-live, a.toastRev.Peek()-toast)
		}
	}
}

func TestMainRefreshLiveFocus(t *testing.T) {
	a, eng, tt := newTestApp(t)
	clk := useTestClock(a, tt)
	id := runningTake(t, a, eng, tt)
	clk.now = a.job.started // align the virtual clock with the job clock
	a.navigate("/models")
	frames(tt)
	search := i18n.T("Search models")
	if err := tt.Focus(search); err != nil {
		t.Fatal(err)
	}
	tt.Compose("hui", 3)
	frames(tt)
	before, ticks := a.rev.Peek(), liveTicks(a)
	tt.SetWindowHidden(true)
	progressFor(eng, clk, id, 4)
	if ticks() != 0 || a.rev.Peek() != before {
		t.Fatal("job progress reached hidden view")
	}
	tt.SetWindowHidden(false)
	frames(tt)
	if ticks() != 1 || a.rev.Peek() != before || !tt.Focused(search) {
		t.Fatalf("resume: %d live, %d full, focus %v", ticks(), a.rev.Peek()-before, tt.Focused(search))
	}
	tt.Type("会")
	frames(tt)
	if a.modelsFind != "会" {
		t.Fatalf("committed %q", a.modelsFind)
	}
}

func TestMainRefreshWaitsForAllReasons(t *testing.T) {
	a, _, tt := newTestApp(t)
	frames(tt)
	before := a.rev.Peek()
	a.setMainAway(inTray, true)
	a.bump()
	a.setMainAway(minimized, true)
	tt.SetWindowHidden(true)
	a.setMainAway(inTray, false)
	a.bump()
	tt.SetWindowHidden(false)
	a.bump()
	tt.Advance(time.Second)
	if a.rev.Peek() != before {
		t.Fatal("updated while still minimized")
	}
	a.setMainAway(minimized, false)
	frames(tt)
	if a.rev.Peek() != before+1 {
		t.Fatalf("after restore: %d bumps", a.rev.Peek()-before)
	}
	a.setMainAway(inTray, true)
	tt.SetWindowHidden(true)
	a.bump()
	a.setMainAway(inTray, false)
	if a.rev.Peek() != before+1 {
		t.Fatal("updated while still covered")
	}
	tt.SetWindowHidden(false)
	if a.rev.Peek() != before+2 {
		t.Fatal("did not update on uncover")
	}
}

func TestMainRefreshHiddenActionToast(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.SetWindowHidden(true)
	closed, clicked := 0, 0
	for i := range 40 {
		a.toastAction(ui.Toast{ID: fmt.Sprint(i), Title: fmt.Sprintf("undo %d", i), Action: "Try undo", OnClose: func() { closed++ }, OnAction: func() { clicked = i }})
	}
	if closed != 39 || len(a.actionToasts) != 1 {
		t.Fatalf("closed %d, pending %d", closed, len(a.actionToasts))
	}
	tt.SetWindowHidden(false)
	if err := tt.Click("Try undo"); err != nil {
		t.Fatal(err)
	}
	if clicked != 39 || closed != 40 {
		t.Fatalf("clicked %d, closed %d", clicked, closed)
	}
}

// Several worker callbacks may run before AppKit paints again, even
// before the first occlusion notification. Don't let them rebuild a
// retained page per event. The last callback must not demote a full update.
func TestMainRefreshWaitsForFrame(t *testing.T) {
	a, _, tt := newTestApp(t)
	frames(tt)
	builds, callbacks := 0, 0
	a.onPageBuild = func() { builds++ }
	before := tt.Stats().Made
	for i := range 512 {
		a.post(func() {
			callbacks++
			if i == 0 {
				a.bump()
			}
			a.markLive()
		})
	}
	if callbacks != 512 || builds != 0 || tt.Stats().Made != before {
		t.Fatalf("before paint: callbacks=%d builds=%d made=%d", callbacks, builds, tt.Stats().Made-before)
	}
	tt.Frame()
	if builds != 1 || a.refresh.frame.Running() {
		t.Fatalf("after one frame: builds=%d, still running=%t", builds, a.refresh.frame.Running())
	}
}
