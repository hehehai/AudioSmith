package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/store"
)

func writeShortTakeWAV(t *testing.T, path string, dur time.Duration) {
	t.Helper()
	const sr = 16000
	n := max(int(float64(sr)*dur.Seconds()), 1)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	buf := dsp.Buffer{Rate: sr, Channels: 1, Samples: make([]float32, n)}
	if err := wav.WriteFile(path, buf, wav.PCM16, wav.Options{}); err != nil {
		t.Fatal(err)
	}
}

func waitFrameUntil(t *testing.T, tt *ui.Tester, timeout time.Duration, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestPlaybackNaturalEndResetsUIAndHiddenWindowZeroRebuild(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	t.Cleanup(a.pl.Stop)

	tk := core.Take{
		ID:           "tk-short",
		Text:         "Hello short take",
		Origin:       core.TakeStudio,
		File:         "tk-short.wav",
		AudioSeconds: 0.08,
		CreatedAt:    time.Now(),
	}
	writeShortTakeWAV(t, a.takeStore.AudioPath(tk), 80*time.Millisecond)
	if err := a.lib.store.Takes().Put(context.Background(), tk); err != nil {
		t.Fatal(err)
	}
	a.takes = append([]core.Take{tk}, a.takes...)
	a.lastClipID = tk.ID

	a.navigate("/studio")
	tt.Frame()

	// Start playback and verify UI reflects playing state.
	a.play(&tk)
	a.bump()
	tt.Frame()
	if !a.pl.Playing(tk.ID) {
		t.Fatalf("expected Playing(%q)=true", tk.ID)
	}

	// Wait for natural EOF: OnEnd posts to Tester UI thread, resets position
	// and rebuilds the view so the button resets without user interaction.
	waitFrameUntil(t, tt, 3*time.Second, func() bool {
		return !a.pl.Playing(tk.ID) && a.pl.Position() == 0
	}, "natural playback end and UI reset")

	// Replay after natural end must start cleanly with no conflict.
	a.play(&tk)
	a.bump()
	tt.Frame()
	if !a.pl.Playing(tk.ID) {
		t.Fatalf("expected replay Playing(%q)=true after natural end", tk.ID)
	}

	// Hide window while playing: natural end must NOT rebuild while hidden.
	a.setMainAway(inTray, true)
	tt.Frame()
	builds := 0
	a.onPageBuild = func() { builds++ }

	waitFrameUntil(t, tt, 3*time.Second, func() bool {
		return !a.pl.Playing(tk.ID) && a.pl.Position() == 0
	}, "natural playback end while hidden")
	tt.Frame()
	if builds != 0 {
		t.Fatalf("hidden window rebuilt %d times on natural playback end, want 0", builds)
	}

	// Showing the window flushes the deferred refresh once.
	a.setMainAway(inTray, false)
	tt.Frame()
	if builds == 0 {
		t.Fatalf("expected deferred refresh after showing window")
	}
}

func TestProjectsPageMusicSupport(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})

	tk := core.Take{
		ID:           "tk-music-1",
		Text:         "Midnight synthwave drive",
		Origin:       core.TakeMusic,
		Model:        catalog.DefaultMusic,
		File:         "tk-music-1.wav",
		AudioSeconds: 32,
		CreatedAt:    time.Now(),
		Music: &core.TakeMusicMeta{
			ModelID:      catalog.DefaultMusic,
			Prompt:       "Midnight synthwave drive",
			Lyrics:       "Neon rain over empty highway",
			Instrumental: false,
		},
	}
	a.takes = append([]core.Take{tk}, a.takes...)
	a.projects.loaded = true

	// Included in projItems("", "") and projTotal() matches.
	all := a.projItems("", "")
	if got, want := a.projTotal(), len(all); got != want {
		t.Fatalf("projTotal()=%d, len(projItems)=%d", got, want)
	}
	if !slices.ContainsFunc(all, func(it projItem) bool { return it.kind == projMusic && it.id == tk.ID }) {
		t.Fatalf("projItems all missing music item %q", tk.ID)
	}

	// Filter by projMusic and search by lyrics.
	only := a.projItems(projMusic, "")
	if len(only) != 1 || only[0].id != tk.ID {
		t.Fatalf("projItems(projMusic) = %+v, want 1 item %q", only, tk.ID)
	}
	if hits := a.projItems(projMusic, "neon rain"); len(hits) != 1 || hits[0].id != tk.ID {
		t.Fatalf("projItems lyrics search = %+v, want %q", hits, tk.ID)
	}
	if projKindIcon(projMusic) != musicIcon {
		t.Fatalf("projKindIcon(projMusic) != musicIcon")
	}

	// All 4 locales have localized project kind label for Music.
	prev := i18n.Locale()
	t.Cleanup(func() { i18n.SetLocale(prev) })
	for _, loc := range []string{"en", "zh-Hans", "ja", "es"} {
		i18n.SetLocale(loc)
		if lbl := projKindLabel(projMusic); lbl == "" {
			t.Fatalf("locale %q: empty projKindLabel(projMusic)", loc)
		}
	}
	i18n.SetLocale("en")

	// Render /projects and verify music item is shown.
	a.navigate("/projects")
	tt.Frame()
	if !tt.HasText("Midnight synthwave drive") {
		t.Fatalf("/projects missing music project row: %q", tt.Texts())
	}

	// Opening the project row navigates to /music and loads the take.
	a.openProj(only[0])
	tt.Frame()
	if got := a.router.Path(); got != "/music" {
		t.Fatalf("after openProj(music): path=%q, want /music", got)
	}
	if a.musicLastID != tk.ID || a.musicPrompt != "Midnight synthwave drive" {
		t.Fatalf("after openProj(music): lastID=%q prompt=%q", a.musicLastID, a.musicPrompt)
	}

	// openItem for a LibMusic LibraryItem also opens /music.
	a.navigate("/home")
	a.musicLastID = ""
	a.openItem(store.LibraryItem{Source: "take", ID: tk.ID, Category: store.LibMusic})
	if a.router.Path() != "/music" || a.musicLastID != tk.ID {
		t.Fatalf("openItem(LibMusic): path=%q lastID=%q", a.router.Path(), a.musicLastID)
	}
}

func TestSearchInputRadiusUnified(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})

	// Verify helper matches radiusControl for both light and dark themes.
	for _, dark := range []bool{false, true} {
		th := ui.LightTheme()
		if dark {
			th = ui.DarkTheme()
		}
		styleTheme(th)
		if th.Radius != radiusControl {
			t.Fatalf("dark=%v: theme.Radius=%v, want %v", dark, th.Radius, radiusControl)
		}
	}

	// Render sidebar search on /home and header search on /projects without errors.
	a.navigate("/home")
	tt.Frame()
	a.navigate("/projects")
	tt.Frame()
}

func TestHomeTilesGrid7Plus3AndResponsive(t *testing.T) {
	// Desktop width fits 7 columns; narrow widths shrink without overflow.
	if got := homeTileCols(720, 64, 12); got != 7 {
		t.Fatalf("homeTileCols(720) = %d, want 7", got)
	}
	if got := homeTileCols(400, 64, 12); got != 5 {
		t.Fatalf("homeTileCols(400) = %d, want 5", got)
	}
	if got := homeTileCols(260, 64, 12); got != 3 {
		t.Fatalf("homeTileCols(260) = %d, want 3", got)
	}

	// Desktop Tester: verify 7 tiles on row 1 (same Y) and 3 tiles on row 2
	// (same Y below row 1, left-aligned with row 1's first tile).
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/home")
	tt.Frame()

	findHomeTile := func(label string, minX float32) (ui.Rect, bool) {
		for _, n := range tt.Access().Nodes {
			if n.Label == label && float32(n.Bounds.X) >= minX {
				return ui.Rect{X: float32(n.Bounds.X), Y: float32(n.Bounds.Y), W: float32(n.Bounds.W), H: float32(n.Bounds.H)}, true
			}
		}
		return ui.Rect{}, false
	}

	row1 := []string{"Speech", "Clone", "Design", "Stories", "Audiobook", "Dub", "Transcribe"}
	row2 := []string{"Isolate", "Music", "More"}

	r1First, ok := findHomeTile(row1[0], 200)
	if !ok {
		t.Fatalf("missing tile %q", row1[0])
	}
	for _, name := range row1[1:] {
		r, ok := findHomeTile(name, 200)
		if !ok {
			t.Fatalf("missing row-1 tile %q", name)
		}
		if r.Y != r1First.Y {
			t.Fatalf("row-1 tile %q Y=%v, want %v", name, r.Y, r1First.Y)
		}
	}
	r2First, ok := findHomeTile(row2[0], 200)
	if !ok {
		t.Fatalf("missing row-2 tile %q", row2[0])
	}
	if r2First.Y <= r1First.Y {
		t.Fatalf("row-2 Y=%v should be below row-1 Y=%v", r2First.Y, r1First.Y)
	}
	if r2First.X != r1First.X {
		t.Fatalf("row-2 first tile X=%v should align with row-1 first tile X=%v", r2First.X, r1First.X)
	}
	for _, name := range row2[1:] {
		r, ok := findHomeTile(name, 200)
		if !ok {
			t.Fatalf("missing row-2 tile %q", name)
		}
		if r.Y != r2First.Y {
			t.Fatalf("row-2 tile %q Y=%v, want %v", name, r.Y, r2First.Y)
		}
	}

	// Narrow window: verify no tile overflows the viewport width.
	tt.Resize(560, 760)
	tt.Frame()
	for _, name := range append(row1, row2...) {
		r, ok := findHomeTile(name, 48)
		if !ok {
			t.Fatalf("narrow: missing tile %q", name)
		}
		if r.X < 0 || r.X+r.W > 560 {
			t.Fatalf("narrow: tile %q overflows viewport [0,560]: bounds=%+v", name, r)
		}
	}
}
