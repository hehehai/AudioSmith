package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
)

// findPopupBounds walks the accessibility tree and returns the bounding
// rect of the RolePopup node matching label.
func findPopupBounds(tt *ui.Tester, label string) (ui.Rect, bool) {
	tree := tt.Access()
	if tree == nil {
		return ui.Rect{}, false
	}
	for _, n := range tree.Nodes {
		if n.Label == label && n.Role == ui.RolePopup {
			return ui.Rect{
				X: float32(n.Bounds.X),
				Y: float32(n.Bounds.Y),
				W: float32(n.Bounds.W),
				H: float32(n.Bounds.H),
			}, true
		}
	}
	return ui.Rect{}, false
}

// startFakeRunningStoryRender seeds an active running longform story
// render (matching recording 2's state) and returns its render ID,
// chapter job ID, and helper to push progress updates.
func startFakeRunningStoryRender(t *testing.T, a *app, eng *fakeEngine, title string) (renderID, jobID string, pushProgress func(step int)) {
	t.Helper()
	renderID = "R-STORY-LIVE"
	owner := services.OwnerLongform + renderID
	jid, err := eng.host.sched.Submit(context.Background(), jobs.Spec{
		Kind:  services.KindChapter,
		Lane:  jobs.LaneGPU,
		Title: title,
		Owner: owner,
	})
	if err != nil {
		t.Fatalf("submit story chapter job: %v", err)
	}
	jobID = jid
	started := time.Now().Add(-5 * time.Second)
	makeRender := func(frac float64, secs float64) core.Render {
		body := services.RenderBody{
			Spec: services.LongformSpec{
				Kind:  core.ProjectStory,
				Title: title,
			},
			Started: started,
			Chapters: []services.RenderChapter{
				{
					Title:        "Chapter 1",
					Chars:        1200,
					Job:          jobID,
					State:        services.ChapterRendering,
					Fraction:     frac,
					AudioSeconds: secs,
					Started:      started,
				},
			},
		}
		raw, _ := json.Marshal(body)
		return core.Render{
			ID:        renderID,
			Kind:      core.ProjectStory,
			Title:     title,
			State:     core.RenderRunning,
			Body:      raw,
			CreatedAt: started,
			UpdatedAt: time.Now(),
		}
	}

	eng.update(jobID, func(j *jobs.Job) {
		j.State = jobs.StateRunning
		j.Progress = jobs.Progress{Stage: "generating", Fraction: 0.05, AudioSeconds: 0.4, Message: "chunk 1/12"}
	})
	a.lib.bus.Publish(core.RenderChanged{Render: makeRender(0.05, 0.4)})

	pushProgress = func(step int) {
		frac := min(0.05+float64(step)*0.07, 0.95)
		secs := 0.4 + float64(step)*1.2
		eng.update(jobID, func(j *jobs.Job) {
			j.State = jobs.StateRunning
			j.Progress = jobs.Progress{
				Stage:        "generating",
				Fraction:     frac,
				AudioSeconds: secs,
				Message:      fmt.Sprintf("chunk %d/12", step+1),
			}
		})
		a.lib.bus.Publish(core.RenderChanged{Render: makeRender(frac, secs)})
		a.logs.Append(core.LogEntry{
			Source:  "engine:gpu",
			Message: fmt.Sprintf("longform chunk %d/12 rendered (%.1fs)", step+1, secs),
		})
	}
	return renderID, jobID, pushProgress
}

// TestBellPopoverViewportBoundsOpaqueAndPersistent verifies Bug 1:
//   - Opening the tasks/notifications bell popover in both standard
//     (1100x800) and short (1100x600) windows with running tasks and many
//     notifications keeps the entire popup bounds strictly inside [0,W]x[0,H]
//     (never clipped below the window bottom).
//   - The popup surface is fully opaque (distinguished from the page canvas
//     in dark mode and blocking pointer pass-through over blank areas).
//   - Repeated a.bumpLive(), longform progress updates, background logs, and
//     even explicit a.bump() calls never tear down PopoverBase, never lose
//     its content, and never replay its opacity-0 enter animation.
func TestBellPopoverViewportBoundsOpaqueAndPersistent(t *testing.T) {
	cases := []struct {
		name string
		w, h float32
		dark bool
		rail bool
	}{
		{"standard-light-1100x800", 1100, 800, false, false},
		{"short-light-1100x600", 1100, 600, false, false},
		{"short-dark-1100x600", 1100, 600, true, false},
		{"min-dark-rail-820x520", 820, 520, true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, eng, tt := newTestApp(t)
			tt.Resize(tc.w, tc.h)
			if tc.dark {
				a.prefs.Appearance.Theme = "dark"
			} else {
				a.prefs.Appearance.Theme = "light"
			}
			if tc.rail {
				a.setRail(true)
			}
			// Enable real motion so any teardown/remount of PopoverBase would
			// visibly replay the Opacity(0) enter animation.
			setMotionMode(a, tt, true)

			// Put history items on the underlying page to mirror recording 1.
			at := time.Now()
			for i := range 6 {
				addTake(t, a, core.Take{
					ID:           fmt.Sprintf("T-%d", i),
					CreatedAt:    at.Add(-time.Duration(i) * time.Minute),
					Text:         fmt.Sprintf("History row %d with plenty of text underneath the popover.", i),
					Model:        kokoro,
					Voice:        "af_heart",
					AudioSeconds: 2.5,
				}, 0.3)
			}
			a.navigate("/assets")
			settleMotion(tt)

			// Seed active background tasks (longform story + batch job) and many
			// multi-line notifications so the popover would overflow without clamping.
			_, _, pushProgress := startFakeRunningStoryRender(t, a, eng, "一天能改变人生吗？先看清你真正想要什么")
			batchID, err := eng.host.sched.Submit(context.Background(), jobs.Spec{
				Kind:  "x.batch",
				Lane:  jobs.LaneCPU,
				Title: "Batch export",
				Owner: "project:p-bell",
			})
			if err != nil {
				t.Fatal(err)
			}
			eng.update(batchID, func(j *jobs.Job) {
				j.State = jobs.StateRunning
				j.Progress.Fraction = 0.35
			})
			for i := range 8 {
				a.notify(core.SeverityInfo,
					fmt.Sprintf("Notification %d", i+1),
					"Long notification body line to force vertical scrolling inside the popover.",
					"")
			}
			a.bump()
			settleMotion(tt)

			// Open the tasks bell popover.
			if err := tt.Click(i18n.T("Tasks and notifications")); err != nil {
				t.Fatalf("click tasks bell: %v", err)
			}
			settleMotion(tt)
			if !a.noticesOpen {
				t.Fatal("tasks popover did not open")
			}
			if !tt.HasText("In progress") || !tt.HasText("Batch export") || !tt.HasText("Notifications") {
				t.Fatalf("popover missing expected content: %q", tt.Texts())
			}

			// 1. Assert full popup bounds lie strictly inside [0, W] x [0, H].
			pop, ok := findPopupBounds(tt, i18n.T("Tasks and notifications"))
			if !ok {
				t.Fatal("tasks popover RolePopup node not found in accessibility tree")
			}
			if pop.W < 200 || pop.H < 120 {
				t.Fatalf("unexpected tiny popover bounds: %+v", pop)
			}
			if pop.X < 0 || pop.Y < 0 || pop.X+pop.W > tc.w || pop.Y+pop.H > tc.h {
				t.Fatalf("popover bounds %+v exceed window %.0fx%.0f", pop, tc.w, tc.h)
			}
			// Key controls inside the popover must also stay within the window.
			for _, label := range []string{i18n.T("In progress"), i18n.T("View all"), i18n.T("Notifications"), i18n.T("Clear")} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("popover label %q not found", label)
				}
				if r.Y < 0 || r.Y+r.H > tc.h {
					t.Fatalf("popover child %q (%+v) clipped outside window height %.0f", label, r, tc.h)
				}
			}

			// 2. Assert opaque surface & pointer barrier: hovering/clicking blank
			// area of the popover must keep a non-pointer cursor and not dismiss it.
			blankPt := ui.Point{X: pop.X + pop.W - 14, Y: pop.Y + 6}
			tt.MoveTo(blankPt)
			tt.Advance(time.Second)
			if cur := tt.Cursor(); cur == style.CursorPointer {
				t.Fatalf("cursor over popover blank area = %v, want non-pointer", cur)
			}

			// Sample a background pixel inside the popover's top-right padding area
			// after motion has settled, and verify it is opaque and matches the
			// elevated surface color (distinct from page canvas in dark mode).
			imgBefore := tt.Image()
			sx, sy := int(pop.X+pop.W-10), int(pop.Y+6)
			pxBefore := imgBefore.RGBAAt(sx, sy)
			if pxBefore.A != 255 {
				t.Fatalf("popover pixel alpha = %d, want 255", pxBefore.A)
			}
			if tc.dark {
				// Page canvas in dark mode is #151515 (21,21,21); elevated popover
				// surface is k.G[2] (#232323 = 35,35,35).
				if pxBefore.R <= 24 && pxBefore.G <= 24 && pxBefore.B <= 24 {
					t.Fatalf("dark popover background pixel %+v blends with dark canvas (#151515)", pxBefore)
				}
			}

			// 3. Repeated bumpLive(), progress ticks, background logs, and explicit
			// a.bump() calls must keep the popover open, preserve its content, keep
			// bounds inside viewport, and NEVER replay the opacity-0 enter animation.
			for step := 1; step <= 4; step++ {
				pushProgress(step)
				a.bumpLive()
				tt.Frame()
				a.bump()
				tt.Frame()
				// Check immediately on the frame after a.bump() (without settling):
				// if PopoverBase had been torn down and remounted, popoverMotion()
				// would have reset the panel opacity back to ~0 here.
				if !a.noticesOpen {
					t.Fatalf("step %d: popover closed unexpectedly", step)
				}
				if !tt.HasText("In progress") || !tt.HasText("Batch export") || !tt.HasText("Notifications") {
					t.Fatalf("step %d: popover lost content: %q", step, tt.Texts())
				}
				curPop, ok := findPopupBounds(tt, i18n.T("Tasks and notifications"))
				if !ok {
					t.Fatalf("step %d: popover disappeared from accessibility tree", step)
				}
				if curPop.Y < 0 || curPop.Y+curPop.H > tc.h || curPop.X < 0 || curPop.X+curPop.W > tc.w {
					t.Fatalf("step %d: popover bounds %+v left window %.0fx%.0f", step, curPop, tc.w, tc.h)
				}
				pxAfter := tt.Image().RGBAAt(sx, sy)
				diff := absDiffU8(pxAfter.R, pxBefore.R) + absDiffU8(pxAfter.G, pxBefore.G) + absDiffU8(pxAfter.B, pxBefore.B)
				if diff > 6 {
					t.Fatalf("step %d: popover background shifted from %+v to %+v after bump (replayed fade-in animation!)", step, pxBefore, pxAfter)
				}
			}
		})
	}
}

func absDiffU8(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// TestLongformRenderSidebarSwitchStoriesAudiobookStress verifies Bug 2:
// While a longform story render is actively running and continuously pushing
// progress updates, chunk messages, logs, and 1-second timer ticks:
//  1. Progress/log updates do not trigger full a.rev rebuilds.
//  2. Starting on /stories (showing another open story with "Another book is
//     rendering"), pressing the sidebar "Audiobook" item, pumping progress +
//     1s tick + explicit a.bump() + tt.Frame() mid-click, and then releasing
//     switches cleanly to /audiobook (never swallowed, never bouncing back).
//  3. Repeated rapid Stories <-> Audiobook switches under continuous progress
//     traffic all succeed 100%.
func TestLongformRenderSidebarSwitchStoriesAudiobookStress(t *testing.T) {
	a, eng, tt := newTestApp(t)
	clk := useTestClock(a, tt)
	tt.Resize(1100, 800)
	frames(tt)

	// Seed a running longform story render (different from the story open in editor).
	const runningTitle = "一天能改变人生吗？先看清你真正想要什么"
	_, _, pushProgress := startFakeRunningStoryRender(t, a, eng, runningTitle)

	// Open a different story ("The Night Ferry") on /stories so the page displays
	// "Another book is rendering: …" and the sidebar shows "0/1" next to Stories.
	a.lfStories.doc.Title = "The Night Ferry"
	a.lfStories.doc.Lines = []services.StoryLine{
		{ID: "L1", Text: "The harbour lights dimmed behind the ferry."},
	}
	a.lfStories.opened = true
	a.navigate("/stories")
	frames(tt)

	if a.router.Path() != "/stories" {
		t.Fatalf("initial route = %q, want /stories", a.router.Path())
	}
	if !tt.HasText("0/1") {
		t.Fatalf("expected 0/1 badge next to Stories in sidebar: %q", tt.Texts())
	}
	if !tt.HasText(runningTitle) {
		t.Fatalf("expected blocker mentioning %q on Stories page: %q", runningTitle, tt.Texts())
	}

	// 1. Continuous progress updates + logs + 1s ticks must NOT bump a.rev.
	revBefore := a.rev.Peek()
	for step := 1; step <= 6; step++ {
		pushProgress(step)
		clk.advance(time.Second)
		frames(tt)
	}
	if d := a.rev.Peek() - revBefore; d != 0 {
		t.Fatalf("longform progress/logs/ticks bumped a.rev %d times, want 0", d)
	}

	// Helper to press a sidebar item, pump progress + tick + explicit a.bump() +
	// Frame() between press and release, then release and verify route switch.
	pressPumpRelease := func(label, wantPath string, step int) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("sidebar item %q not found", label)
		}
		pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
		tt.MoveTo(pt)
		tt.PressButton(pt, 0, 1)

		// Mid-click storm: progress updates, logs, 1s clock tick, and even an
		// explicit a.bump() + Frame() before PointerRelease.
		pushProgress(step)
		clk.advance(time.Second)
		a.bumpLive()
		tt.Frame()
		a.bump()
		tt.Frame()

		tt.ReleaseButton(pt, 0)
		frames(tt)

		if got := a.router.Path(); got != wantPath {
			t.Fatalf("step %d: clicked %q under progress storm, route = %q (nav=%q), want %q", step, label, got, a.nav, wantPath)
		}
		if a.nav != wantPath {
			t.Fatalf("step %d: a.nav = %q, want %q", step, a.nav, wantPath)
		}
		// Pump more progress after switching to ensure it never bounces back.
		pushProgress(step + 1)
		clk.advance(time.Second)
		frames(tt)
		if got := a.router.Path(); got != wantPath {
			t.Fatalf("step %d: route bounced from %q to %q after progress tick", step, wantPath, got)
		}
	}

	// 2. Switch /stories -> /audiobook -> /stories repeatedly under mid-click stress.
	for round := range 5 {
		pressPumpRelease(i18n.T("Audiobook"), "/audiobook", round*2+1)
		pressPumpRelease(i18n.T("Stories"), "/stories", round*2+2)
	}

	// 3. Also verify that when the Stories page is showing the actively
	// rendering story itself, chapter progress updates live without bumping a.rev.
	a.lfStories.render = "R-STORY-LIVE"
	a.bump()
	frames(tt)
	revLive := a.rev.Peek()
	pushProgress(8) // fraction = 0.05 + 8*0.07 = 0.61 -> 61%
	frames(tt)
	if d := a.rev.Peek() - revLive; d != 0 {
		t.Fatalf("active chapter progress bumped a.rev %d times, want 0", d)
	}
	if !tt.HasText("61%") {
		t.Fatalf("chapter tracker did not update live to 61%%: %q", tt.Texts())
	}
}

// TestSidebarFooterButtonsMatchSize verifies that the sidebar footer icon
// buttons (Settings, Developers, and Tasks bell when idle or showing an unread
// dot) share identical width and height in both full sidebar and collapsed rail.
func TestSidebarFooterButtonsMatchSize(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	a, _, tt := newTestApp(t)
	a.notices = []core.Notification{{ID: "n1", Title: "Done", Read: false}}
	a.bump()

	check := func(mode string, rail bool, wantW, wantH float32) {
		t.Helper()
		a.setRail(rail)
		a.bump()
		tt.Resize(1200, 800)
		tt.Frame()
		tt.Frame()
		rSet, ok1 := tt.Find(i18n.T("Settings"))
		rDev, ok2 := tt.Find(i18n.T("Developers"))
		rBell, ok3 := tt.Find(i18n.T("Tasks and notifications"))
		if !ok1 || !ok2 || !ok3 {
			t.Fatalf("%s: missing footer button (set=%v dev=%v bell=%v)", mode, ok1, ok2, ok3)
		}
		if rSet.W != wantW || rSet.H != wantH || rDev.W != wantW || rDev.H != wantH || rBell.W != wantW || rBell.H != wantH {
			t.Fatalf("%s: footer button sizes mismatch (want %vx%v): settings=%+v developers=%+v bell=%+v", mode, wantW, wantH, rSet, rDev, rBell)
		}
	}
	check("full", false, footBtnW, footBtnH)
	check("rail", true, railBtnW, railBtnH)
}
