package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
)

func TestPlaybackKeyboardShortcuts(t *testing.T) {
	t.Run("space-and-k-start-latest-take-and-toggle-play-pause", func(t *testing.T) {
		a, tt := newMusicTestApp(t, &fakeMusicRunner{})
		// Add a 20-second music take so seeking has plenty of room.
		addTake(t, a, core.Take{
			ID:           "M1",
			CreatedAt:    time.Now(),
			Text:         "ambient piano",
			Model:        "acestep-1.5-sft",
			Origin:       core.TakeMusic,
			AudioSeconds: 20,
		}, 20)
		a.musicLastID = "M1"
		a.navigate("/music")
		tt.Frame()

		if a.pl.Current() != "" {
			t.Fatalf("expected idle player, got %q", a.pl.Current())
		}

		// Space starts the latest music take when idle.
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		if a.pl.Current() != "M1" || !a.pl.Playing("M1") {
			t.Fatalf("Space from idle: current=%q playing=%v, want M1 playing", a.pl.Current(), a.pl.Playing("M1"))
		}

		// Space pauses it.
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		if a.pl.Playing("M1") {
			t.Fatalf("Space while playing did not pause")
		}

		// K resumes it.
		tt.Key(0, ui.KeyK)
		tt.Frame()
		if !a.pl.Playing("M1") {
			t.Fatalf("K while paused did not resume")
		}

		// K pauses it again.
		tt.Key(0, ui.KeyK)
		tt.Frame()
		if a.pl.Playing("M1") {
			t.Fatalf("K while playing did not pause")
		}
		a.pl.Stop()
	})

	t.Run("seek-arrows-shift-arrows-jl-home-0-and-clamping", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		addTake(t, a, core.Take{
			ID:           "S1",
			CreatedAt:    time.Now(),
			Text:         "Hello studio take",
			Model:        kokoro,
			Voice:        "af_heart",
			Origin:       core.TakeStudio,
			AudioSeconds: 20,
		}, 20)
		a.lastClipID = "S1"
		a.navigate("/studio")
		tt.Frame()

		// Start via Space, then pause so position stays deterministic during seek checks.
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		if a.pl.Current() != "S1" {
			t.Fatalf("expected S1 loaded, got %q", a.pl.Current())
		}
		dur := a.pl.Duration()
		if dur < 19*time.Second {
			t.Fatalf("unexpected duration %v", dur)
		}

		// Reset to 0 cleanly first.
		tt.Key(0, ui.KeyHome)
		tt.Frame()
		if pos := a.pl.Position(); pos > 200*time.Millisecond {
			t.Fatalf("Home position = %v, want ~0", pos)
		}

		// Right arrow: +5s.
		tt.Key(0, ui.KeyRight)
		tt.Frame()
		if pos := a.pl.Position(); pos < 4500*time.Millisecond || pos > 5500*time.Millisecond {
			t.Fatalf("Right (+5s) position = %v, want ~5s", pos)
		}

		// L: +10s -> ~15s.
		tt.Key(0, ui.KeyL)
		tt.Frame()
		if pos := a.pl.Position(); pos < 14500*time.Millisecond || pos > 15500*time.Millisecond {
			t.Fatalf("L (+10s) position = %v, want ~15s", pos)
		}

		// Shift+Right: +15s -> clamped to duration (~20s).
		tt.Key(ui.Shift, ui.KeyRight)
		tt.Frame()
		if pos := a.pl.Position(); pos < dur-500*time.Millisecond || pos > dur+100*time.Millisecond {
			t.Fatalf("Shift+Right clamp position = %v, want ~%v", pos, dur)
		}

		// Shift+Left: -15s -> ~5s.
		tt.Key(ui.Shift, ui.KeyLeft)
		tt.Frame()
		if pos := a.pl.Position(); pos < 4500*time.Millisecond || pos > 5500*time.Millisecond {
			t.Fatalf("Shift+Left (-15s) position = %v, want ~5s", pos)
		}

		// Left: -5s -> clamped to 0.
		tt.Key(0, ui.KeyLeft)
		tt.Frame()
		if pos := a.pl.Position(); pos > 500*time.Millisecond {
			t.Fatalf("Left (-5s) position = %v, want ~0", pos)
		}

		// Left again at 0: stays clamped at 0 (never negative).
		tt.Key(0, ui.KeyLeft)
		tt.Frame()
		if pos := a.pl.Position(); pos < 0 || pos > 500*time.Millisecond {
			t.Fatalf("Left at 0 position = %v, want 0", pos)
		}

		// J: -10s at 0 -> stays clamped at 0.
		tt.Key(0, ui.KeyJ)
		tt.Frame()
		if pos := a.pl.Position(); pos < 0 || pos > 500*time.Millisecond {
			t.Fatalf("J at 0 position = %v, want 0", pos)
		}

		// Seek forward then press 0 -> jumps back to 0:00.
		tt.Key(0, ui.KeyL)
		tt.Frame()
		tt.Key(0, ui.Key0)
		tt.Frame()
		if pos := a.pl.Position(); pos > 200*time.Millisecond {
			t.Fatalf("0 (restart) position = %v, want ~0", pos)
		}
		a.pl.Stop()
	})

	t.Run("ignored-when-textarea-focused", func(t *testing.T) {
		a, tt := newMusicTestApp(t, &fakeMusicRunner{})
		addTake(t, a, core.Take{
			ID:           "M2",
			CreatedAt:    time.Now(),
			Text:         "jazz beat",
			Model:        "acestep-1.5-sft",
			Origin:       core.TakeMusic,
			AudioSeconds: 10,
		}, 10)
		a.musicLastID = "M2"
		a.navigate("/music")
		tt.Frame()

		// Focus the music prompt TextArea directly (below its heading).
		r := musicPromptRect(t, tt)
		tt.ClickAt(ui.Point{X: r.X + 16, Y: r.Y + 18})
		tt.Frame()

		// Pressing Space / K / Left / Right / J / L / 0 must NOT start playback.
		for _, k := range []ui.Key{ui.KeySpace, ui.KeyK, ui.KeyLeft, ui.KeyRight, ui.KeyJ, ui.KeyL, ui.Key0, ui.KeyHome} {
			tt.Key(0, k)
			tt.Frame()
			if a.pl.Current() != "" {
				t.Fatalf("key %v triggered playback while TextArea was focused!", k)
			}
		}

		// Typing characters including space, j, k, l, 0 works normally.
		tt.Type("jkl 0")
		tt.Frame()
		if a.musicPrompt != "jkl 0" {
			t.Fatalf("typing into TextArea got %q, want %q", a.musicPrompt, "jkl 0")
		}
	})

	t.Run("ignored-when-studio-script-editor-focused", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		addTake(t, a, core.Take{
			ID:           "S2",
			CreatedAt:    time.Now(),
			Text:         "test",
			Model:        kokoro,
			Voice:        "af_heart",
			Origin:       core.TakeStudio,
			AudioSeconds: 10,
		}, 10)
		a.lastClipID = "S2"
		a.navigate("/studio")
		tt.Frame()

		if err := tt.Click("Script"); err != nil {
			t.Fatalf("click Script: %v", err)
		}
		tt.Frame()

		tt.Key(0, ui.KeySpace)
		tt.Key(0, ui.KeyK)
		tt.Frame()
		if a.pl.Current() != "" {
			t.Fatalf("playback shortcut fired while Studio script editor was focused!")
		}
	})

	t.Run("ignored-when-modal-open", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		addTake(t, a, core.Take{
			ID:           "S3",
			CreatedAt:    time.Now(),
			Text:         "test",
			Model:        kokoro,
			Voice:        "af_heart",
			Origin:       core.TakeStudio,
			AudioSeconds: 10,
		}, 10)
		a.lastClipID = "S3"
		a.navigate("/studio")
		tt.Frame()

		a.settingsOpen = true
		a.bump()
		tt.Frame()

		tt.Key(0, ui.KeySpace)
		tt.Key(0, ui.KeyK)
		tt.Frame()
		if a.pl.Current() != "" {
			t.Fatalf("playback shortcut fired while Settings modal was open!")
		}
	})

	t.Run("assets-page-space-plays-selected-take", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		addTake(t, a, core.Take{
			ID:           "A1",
			CreatedAt:    time.Now(),
			Text:         "asset take one",
			Model:        kokoro,
			Voice:        "af_heart",
			Origin:       core.TakeStudio,
			AudioSeconds: 10,
		}, 10)
		a.history.selected = "A1"
		a.navigate("/assets")
		tt.Frame()

		tt.Key(0, ui.KeySpace)
		tt.Frame()
		if a.pl.Current() != "A1" || !a.pl.Playing("A1") {
			t.Fatalf("Assets Space: current=%q playing=%v, want A1 playing", a.pl.Current(), a.pl.Playing("A1"))
		}
		a.pl.Stop()
	})
}
