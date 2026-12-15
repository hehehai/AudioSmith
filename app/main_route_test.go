package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
)

// The post is delivered while frames are withheld. Counting only rev (or
// checking after a Frame) misses the nodes that Router.Push makes itself.
func TestMainRefreshHiddenTranscript(t *testing.T) {
	for _, action := range []string{"open", "delete", "back", "supersede"} {
		t.Run(action, func(t *testing.T) {
			a, _, tt := newTestApp(t)
			a.navigate("/transcripts")
			tr := sampleTranscript("done", time.Now())
			a.trJob = &trJob{owner: services.TranscriptOwner + tr.ID, trID: tr.ID, title: "meeting.wav", started: time.Now()}
			a.bump()
			frames(tt)
			tt.SetWindowHidden(true)
			builds, before := 0, tt.Stats().Made
			a.onPageBuild = func() { builds++ }
			result, err := json.Marshal(services.TranscribeResult{Transcript: tr})
			if err != nil {
				t.Fatal(err)
			}
			j := jobs.Job{Owner: a.trJob.owner, State: jobs.StateSucceeded, Result: result}
			a.postJob(j, func() { a.transcriptJobUpdated(j) })
			if a.trJob != nil || a.trSel != tr.ID || a.trDetail == nil || len(a.trList) != 1 {
				t.Fatal("transcript result did not land while hidden")
			}
			path, text := "/transcripts/done", "General Kenobi."
			switch action {
			case "delete":
				a.post(func() { a.transcriptChanged(core.TranscriptChanged{Transcript: tr, Deleted: true}) })
				path, text = "/transcripts", "No transcripts yet"
			case "back":
				a.goBack()
				path, text = "/transcripts", "Search transcripts"
			case "supersede":
				for range 32 {
					a.post(func() { a.navigate("/assets") })
					a.post(func() { a.navigate("/tasks?tab=all") })
				}
				path, text = "/tasks", "What AudioSmith is doing"
			}
			if builds != 0 || tt.Stats().Made != before || !tt.HasText("meeting.wav") {
				t.Fatalf("before paint: builds=%d made=%d", builds, tt.Stats().Made-before)
			}
			tt.SetWindowHidden(false)
			if builds != 1 || a.router.Path() != path || !tt.HasText(text) {
				t.Fatalf("first frame: builds=%d path=%s texts=%q", builds, a.router.Path(), tt.Texts())
			}
			frames(tt)
			if builds != 1 {
				t.Fatalf("rebuilt after resume: %d", builds)
			}
			if action == "supersede" && a.router.Query("tab") != "all" {
				t.Fatal("lost route query")
			}
			if action == "open" || action == "supersede" {
				tt.Key(0, ui.KeyBack)
				if a.router.Path() != "/transcripts" || !tt.HasText("Search transcripts") {
					t.Fatalf("back: %s %q", a.router.Path(), tt.Texts())
				}
			}
		})
	}
}

func TestMainRefreshHiddenSettingsRoute(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/settings/general")
	frames(tt)
	a.setMainAway(inTray, true)
	tt.SetWindowHidden(true)
	builds, before := 0, tt.Stats().Made
	a.onPageBuild = func() { builds++ }
	a.post(func() { a.navigate("/settings/studio") })
	a.post(func() { a.navigate("/models") })
	if a.shownPath() != "/settings/models" || !tt.HasText("Language") || tt.Stats().Made != before {
		t.Fatalf("hidden: path=%s made=%d", a.shownPath(), tt.Stats().Made-before)
	}
	tt.SetWindowHidden(false)
	if builds != 0 || tt.HasText("Search models") {
		t.Fatal("revealed Settings while still in tray")
	}
	a.setMainAway(inTray, false)
	if builds != 1 || !tt.HasText("Search models") || a.router.Path() != "/studio" {
		t.Fatalf("shown: builds=%d path=%s texts=%q", builds, a.shownPath(), tt.Texts())
	}
}

func TestMainRefreshRouteFocus(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/projects")
	frames(tt)
	const search = "Search projects"
	if err := tt.Focus(search); err != nil {
		t.Fatal(err)
	}
	tt.Type("abc")
	frames(tt)
	tt.SetWindowHidden(true)
	builds, before := 0, tt.Stats().Made
	a.onPageBuild = func() { builds++ }
	a.post(func() { a.navigate("/studio") })
	a.post(func() { a.navigate("/projects") })
	if !tt.Focused(search) || tt.Stats().Made != before {
		t.Fatal("replaced the retained page while hidden")
	}
	tt.SetWindowHidden(false)
	if builds != 1 || !tt.Focused(search) || a.projects.query != "abc" {
		t.Fatalf("shown: builds=%d focus=%v query=%q", builds, tt.Focused(search), a.projects.query)
	}
	// Revisit one path twice and return through MyGo's own history.
	for _, path := range []string{"/transcripts", "/projects"} {
		builds = 0
		a.navigate(path)
		if builds != 1 {
			t.Fatalf("visible %s: %d builds", path, builds)
		}
	}
	a.router.Replace("/projects")
	for _, path := range []string{"/transcripts", "/projects"} {
		builds = 0
		tt.Key(0, ui.KeyBack)
		if builds != 1 || a.router.Path() != path {
			t.Fatalf("back to %s: %d builds, path=%s", path, builds, a.router.Path())
		}
	}
	if !tt.HasText(search) {
		t.Fatalf("missing retained page: %q", tt.Texts())
	}
}

// A worker post may beat the native hide notice. The queued redraw must
// not let its route through, even after the host runs the posted flush.
func TestMainRefreshRouteBeforeHide(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/tasks")
	a.navigate("/transcripts")
	a.goBack()
	frames(tt)
	before, builds := tt.Stats().Made, 0
	a.onPageBuild = func() { builds++ }
	a.post(func() { a.navigate("/home") })
	a.setMainAway(minimized, true)
	a.goBack() // cancel the pending push, keeping the original Forward
	if tt.Stats().Made != before || builds != 0 {
		t.Fatalf("before paint: builds=%d made=%d", builds, tt.Stats().Made-before)
	}
	tt.Frame()
	if builds != 0 || !tt.HasText("What AudioSmith is doing") {
		t.Fatal("posted flush changed the page while minimized")
	}
	a.setMainAway(minimized, false)
	if builds != 1 || !a.router.CanGoForward() || a.router.Path() != "/tasks" {
		t.Fatalf("shown: builds=%d path=%s", builds, a.router.Path())
	}
	a.goForward()
	if builds != 2 || a.router.Path() != "/transcripts" || !tt.HasText("0 items") {
		t.Fatalf("forward: builds=%d path=%s texts=%q", builds, a.router.Path(), tt.Texts())
	}
}
