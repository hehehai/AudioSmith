package main

// Global audio playback keyboard shortcuts (when focus is not in a text
// input / textarea / code editor and no modal dialog is open):
//   - Space / K:        Toggle Play / Pause (or start latest take on current page)
//   - Left / Right:     Seek −5 s / +5 s (clamped to [0, duration])
//   - Shift+Left/Right: Seek −15 s / +15 s (clamped to [0, duration])
//   - J / L:            Seek −10 s / +10 s (clamped to [0, duration])
//   - Home / 0:         Jump to start (0:00)

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
)

const (
	playbackSeekSmall  = 5 * time.Second
	playbackSeekMedium = 10 * time.Second
	playbackSeekLarge  = 15 * time.Second
)

// syncTextInputFocus refreshes the reactive textInputFocused signal so
// single-key playback shortcuts (Space, J, K, L, 0) unmount while a text
// field has keyboard focus, ensuring macOS AppKit interpretKeyEvents:
// always receives typing keys and IME compositions untouched.
func (a *app) syncTextInputFocus(c *ui.Context) {
	if a == nil || a.textInputFocused == nil || c == nil {
		return
	}
	want := c.FocusTakesText() || a.scriptFocused()
	if a.textInputFocused.Peek() != want {
		a.textInputFocused.Set(want)
	}
}

// playbackModalOpen reports whether a modal overlay is currently open and
// should keep global playback shortcuts from firing behind it.
func (a *app) playbackModalOpen() bool {
	return a.musicPolish != nil || a.musicWriter.open || a.musicStyles.open ||
		a.settingsOpen || a.paletteOpen || a.sheetOpen || a.switchOpen ||
		a.licenceOpen || a.obOpen || a.exp != nil || a.updates.panelOpen || a.updates.historyOpen
}

// playbackKeysAllowed reports whether global audio playback shortcuts may
// act on the current event.
func (a *app) playbackKeysAllowed(c *ui.Context) bool {
	if a == nil || c == nil {
		return false
	}
	if c.FocusTakesText() || a.scriptFocused() || a.playbackModalOpen() {
		return false
	}
	// Dub has its own transport keyboard handler (dub_transport.go); when
	// no shared-player take is loaded, leave Dub's keys to Dub.
	if a.currentPage() == "dub" && a.dub != nil && a.pl.Current() == "" {
		return false
	}
	return true
}

// playbackShortcuts registers window-scoped audio playback shortcuts.
// Call once from app.view() alongside app.shortcuts().
func (a *app) playbackShortcuts() {
	c := ui.Current()

	// Non-typing navigation keys: text inputs and editors already consume
	// arrows and Home before window shortcuts run.
	ui.Shortcut(0, ui.KeyLeft, func() {
		if a.playbackKeysAllowed(c) {
			a.playbackSeekBy(-playbackSeekSmall)
		}
	})
	ui.Shortcut(0, ui.KeyRight, func() {
		if a.playbackKeysAllowed(c) {
			a.playbackSeekBy(playbackSeekSmall)
		}
	})
	ui.Shortcut(ui.Shift, ui.KeyLeft, func() {
		if a.playbackKeysAllowed(c) {
			a.playbackSeekBy(-playbackSeekLarge)
		}
	})
	ui.Shortcut(ui.Shift, ui.KeyRight, func() {
		if a.playbackKeysAllowed(c) {
			a.playbackSeekBy(playbackSeekLarge)
		}
	})
	ui.Shortcut(0, ui.KeyHome, func() {
		if a.playbackKeysAllowed(c) {
			a.playbackRestart()
		}
	})

	// Typing keys (Space, J, K, L, 0): mount only while no text input has
	// focus so MyGo never marks them handled during text entry / IME.
	ui.Show(func() bool {
		return !a.textInputFocused.Get()
	}, func() {
		ui.Shortcut(0, ui.KeySpace, func() {
			if a.playbackKeysAllowed(c) {
				a.playbackToggle()
			}
		})
		ui.Shortcut(0, ui.KeyK, func() {
			if a.playbackKeysAllowed(c) {
				a.playbackToggle()
			}
		})
		ui.Shortcut(0, ui.KeyJ, func() {
			if a.playbackKeysAllowed(c) {
				a.playbackSeekBy(-playbackSeekMedium)
			}
		})
		ui.Shortcut(0, ui.KeyL, func() {
			if a.playbackKeysAllowed(c) {
				a.playbackSeekBy(playbackSeekMedium)
			}
		})
		ui.Shortcut(0, ui.Key0, func() {
			if a.playbackKeysAllowed(c) {
				a.playbackRestart()
			}
		})
	})
}

// playbackToggle resumes/pauses the currently loaded clip, or starts the
// latest generated take on the active page when nothing is loaded yet.
func (a *app) playbackToggle() bool {
	if a.pl.Current() != "" {
		if a.pl.ToggleCurrent() {
			a.bump()
			return true
		}
		return false
	}
	tk := a.playbackDefaultTake()
	if tk == nil {
		return false
	}
	a.play(tk)
	a.bump()
	return true
}

// playbackSeekBy seeks the currently loaded clip by delta, clamped to
// [0, duration].
func (a *app) playbackSeekBy(delta time.Duration) bool {
	if a.pl.Current() == "" {
		return false
	}
	if !a.pl.SeekBy(delta) {
		return false
	}
	a.bump()
	return true
}

// playbackRestart jumps the currently loaded clip to 0:00.
func (a *app) playbackRestart() bool {
	if a.pl.Current() == "" {
		return false
	}
	if !a.pl.SeekTo(0) {
		return false
	}
	a.bump()
	return true
}

// playbackDefaultTake picks the natural take to play when Space/K is
// pressed with nothing loaded on the current page.
func (a *app) playbackDefaultTake() *core.Take {
	switch a.currentPage() {
	case "music":
		if tk := a.musicLastTake(); tk != nil {
			return tk
		}
		if takes := a.musicTakes(); len(takes) > 0 {
			return takes[0]
		}
		return nil
	case "studio":
		if cl := a.lastClip(); cl != nil {
			return cl
		}
		if takes := a.studioTakes(); len(takes) > 0 {
			return takes[0]
		}
		return nil
	case "assets":
		if a.history.selected != "" {
			if tk := a.findTake(a.history.selected); tk != nil {
				return tk
			}
		}
		if len(a.takes) > 0 {
			return &a.takes[0]
		}
		return nil
	case "home":
		if len(a.takes) > 0 {
			return &a.takes[0]
		}
		return nil
	default:
		return nil
	}
}
