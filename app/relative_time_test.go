package main

import (
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

// No workers, toasts or progress timers to incidentally rebuild the page.
func TestRelativeTimeOnShow(t *testing.T) {
	for _, tc := range []struct{ path, label string }{
		{"/transcripts", i18n.T("Created")}, {"/assets", i18n.T("Date")},
	} {
		t.Run(tc.path[1:], func(t *testing.T) {
			a, _, tt := newTestApp(t)
			clk := useTestClock(a, tt)
			at := clk.now
			a.trList = []core.Transcript{{ID: "tr1", Title: "Interview", Source: core.SourceFile, CreatedAt: at, UpdatedAt: at}}
			a.takes = []core.Take{{ID: "tk1", Text: "Reading", File: "take.wav", CreatedAt: at}}
			a.navigate(tc.path)
			frames(tt)
			if !tt.HasExactText(i18n.T("Just now")) {
				t.Fatalf("initial: %q", tt.Texts())
			}
			builds := 0
			a.onPageBuild = func() { builds++ }
			rev, live, made := a.rev.Peek(), a.live.Peek(), tt.Stats().Made
			tt.SetWindowHidden(true)
			clk.advance(time.Minute)
			tt.SetWindowHidden(false)
			minute := i18n.T("%d min ago", 1)
			if !tt.HasExactText(minute) || tt.HasExactText(i18n.T("Just now")) {
				t.Fatalf("first visible frame: %q", tt.Texts())
			}
			a.setMainAway(minimized, true)
			clk.advance(59 * time.Minute)
			a.setMainAway(minimized, false)
			frames(tt)
			hour := i18n.T("%d h ago", 1)
			if !tt.HasExactText(hour) || tt.HasExactText(minute) {
				t.Fatalf("after restore: %q", tt.Texts())
			}
			if builds != 0 || a.rev.Peek() != rev || a.live.Peek() != live || tt.Stats().Made != made {
				t.Fatalf("rebuilt: pages=%d rev/live +%d/%d made=%d", builds, a.rev.Peek()-rev, a.live.Peek()-live, tt.Stats().Made-made)
			}
			if err := tt.Hover(hour); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if !tt.HasExactText(i18n.T("%s: %s", tc.label, hour)) {
				t.Fatalf("tooltip: %q", tt.Texts())
			}
		})
	}
}

func TestRelativeTimeCachedPalette(t *testing.T) {
	a, _, tt := newTestApp(t)
	clk := useTestClock(a, tt)
	tk := core.Take{ID: "tk1", Text: "zebra crossing", Model: "m", File: "take.wav", CreatedAt: clk.now}
	a.takes = []core.Take{tk}
	a.openPaletteWith("zebra")
	frames(tt)
	results := a.palMemo.takes
	prefix := modelName(tk.Model) + " · "
	if len(results) != 1 || !tt.HasExactText(prefix+i18n.T("Just now")) {
		t.Fatalf("initial: %q", tt.Texts())
	}
	tt.SetWindowHidden(true)
	clk.advance(24 * time.Hour)
	tt.SetWindowHidden(false)
	if !tt.HasExactText(prefix+i18n.DateTime(tk.CreatedAt)) || len(a.palMemo.takes) != 1 || &a.palMemo.takes[0] != &results[0] {
		t.Fatalf("cached subtitle: %q", tt.Texts())
	}
}

// A music page requested in the background must use the same deferred
// navigation and local age bindings as the other library pages.
func TestMusicHistoryOnRestore(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	clock := useTestClock(a, tt)
	a.takes = []core.Take{{ID: "song", Origin: core.TakeMusic, Text: "Night sky", File: "song.wav", CreatedAt: clock.now, Credit: "Artist"}}
	a.musicPanelTab = musicTabHistory
	a.musicPanelOpen, a.musicPanelSet = true, true
	frames(tt)
	tt.SetWindowHidden(true)
	builds, made := 0, tt.Stats().Made
	a.onPageBuild = func() { builds++ }
	a.post(func() { a.navigate("/music") })
	if builds != 0 || tt.Stats().Made != made {
		t.Fatal("music page built while hidden")
	}
	tt.SetWindowHidden(false)
	frames(tt)
	if !tt.HasText("Just now · Artist") {
		t.Fatalf("missing recent song: %q", tt.Texts())
	}
	builds = 0
	tt.SetWindowHidden(true)
	clock.advance(time.Minute)
	tt.SetWindowHidden(false)
	if builds != 0 || !tt.HasText("1 min ago · Artist") {
		t.Fatalf("restore: builds=%d labels=%q", builds, tt.Texts())
	}
}
