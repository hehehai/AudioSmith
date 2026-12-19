package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
)

// musicPromptRect returns the screen rect of the Music prompt TextArea
// (located directly below the "Style and prompt" heading).
func musicPromptRect(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	h, ok := tt.Find("Style and prompt")
	if !ok {
		t.Fatalf("cannot find Style and prompt heading")
	}
	return ui.Rect{X: h.X, Y: h.Y + h.H + 4, W: 360, H: 72}
}

func TestCaretPreservedOnClickAndBump(t *testing.T) {
	t.Run("music-prompt-click-middle", func(t *testing.T) {
		a, tt := newMusicTestApp(t, &fakeMusicRunner{})
		a.navigate("/music")
		tt.Frame()

		r := musicPromptRect(t, tt)
		tt.ClickAt(ui.Point{X: r.X + 16, Y: r.Y + 18})
		tt.Frame()
		tt.Type("hello world")
		tt.Frame()
		if a.musicPrompt != "hello world" {
			t.Fatalf("after type: musicPrompt=%q", a.musicPrompt)
		}

		// Click near the middle of "hello world" (not at the end).
		tt.ClickAt(ui.Point{X: r.X + 35, Y: r.Y + 18})
		tt.Frame()
		tt.Type("X")
		tt.Frame()
		if a.musicPrompt == "hello worldX" || a.musicPrompt == "hello world" {
			t.Errorf("caret jumped to end or did not insert in middle: got %q", a.musicPrompt)
		}
	})

	t.Run("music-prompt-preserves-caret-across-bump", func(t *testing.T) {
		a, tt := newMusicTestApp(t, &fakeMusicRunner{})
		a.navigate("/music")
		tt.Frame()

		r := musicPromptRect(t, tt)
		tt.ClickAt(ui.Point{X: r.X + 16, Y: r.Y + 18})
		tt.Frame()
		tt.Type("hello world")
		tt.Frame()
		if a.musicPrompt != "hello world" {
			t.Fatalf("after type: musicPrompt=%q", a.musicPrompt)
		}

		// Click in the middle of "hello world".
		tt.ClickAt(ui.Point{X: r.X + 35, Y: r.Y + 18})
		tt.Frame()
		// Trigger a full Dynamic page rebuild while caret is in the middle.
		a.bump()
		tt.Frame()
		tt.Type("X")
		tt.Frame()
		if a.musicPrompt == "hello worldX" || a.musicPrompt == "hello world" {
			t.Errorf("caret jumped to end after a.bump(): got %q", a.musicPrompt)
		}
	})

	t.Run("home-composer-preserves-caret-across-bump", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.navigate("/home")
		tt.Frame()

		r, ok := tt.Find("What to create")
		if !ok {
			t.Fatalf("cannot find What to create")
		}
		tt.ClickAt(ui.Point{X: r.X + 16, Y: r.Y + 18})
		tt.Frame()
		tt.Type("hello world")
		tt.Frame()
		if a.homeUI.text != "hello world" {
			t.Fatalf("after type: homeUI.text=%q", a.homeUI.text)
		}

		tt.ClickAt(ui.Point{X: r.X + 35, Y: r.Y + 18})
		tt.Frame()
		// Simulate the 4-second placeholder timer calling a.bump().
		a.bump()
		tt.Frame()
		tt.Type("X")
		tt.Frame()
		if a.homeUI.text == "hello worldX" || a.homeUI.text == "hello world" {
			t.Errorf("home composer caret jumped to end after a.bump(): got %q", a.homeUI.text)
		}
	})

	t.Run("studio-script-preserves-caret-across-bump", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.navigate("/studio")
		tt.Frame()
		a.text = "hello world"
		a.bump()
		tt.Frame()

		r, ok := tt.Find("Script")
		if !ok {
			t.Fatalf("cannot find Script")
		}
		tt.ClickAt(ui.Point{X: r.X + 35, Y: r.Y + 18})
		tt.Frame()
		a.bump()
		tt.Frame()
		tt.Type("X")
		tt.Frame()
		if a.text == "hello worldX" || a.text == "hello world" {
			t.Errorf("studio script caret jumped to end after a.bump(): got %q", a.text)
		}
	})
}

func TestTabsFirstClickWorksImmediately(t *testing.T) {
	t.Run("studio-settings-history-first-click", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.navigate("/studio")
		tt.Frame()
		panel, ok := tt.Find("Text to speech panel")
		if !ok {
			t.Fatalf("cannot find Text to speech panel")
		}
		tt.ClickAt(ui.Point{X: panel.X + 115, Y: panel.Y + 30})
		tt.Frame()
		if a.ttsUI.tab != studioTabHistory {
			t.Errorf("studio tab after 1st click = %d, want %d", a.ttsUI.tab, studioTabHistory)
		}
		// Click the "Settings" segment in studio-tabs.
		tt.ClickAt(ui.Point{X: panel.X + 45, Y: panel.Y + 30})
		tt.Frame()
		if a.ttsUI.tab != studioTabSettings {
			t.Errorf("studio tab after clicking Settings segment = %d, want %d", a.ttsUI.tab, studioTabSettings)
		}
	})

	t.Run("music-tabs-and-mode-first-click", func(t *testing.T) {
		a, tt := newMusicTestApp(t, &fakeMusicRunner{})
		a.testMotion = true
		a.navigate("/music")
		tt.Frame()

		panel, ok := tt.Find("Music panel")
		if !ok {
			t.Fatalf("cannot find Music panel")
		}
		tt.ClickAt(ui.Point{X: panel.X + 115, Y: panel.Y + 30})
		tt.Frame()
		if a.musicPanelTab != musicTabHistory {
			t.Errorf("musicPanelTab after 1st click = %d, want %d", a.musicPanelTab, musicTabHistory)
		}

		if err := tt.Click("Instrumental"); err != nil {
			t.Fatalf("click Instrumental: %v", err)
		}
		tt.Frame()
		if a.musicMode != musicModeInstrumental {
			t.Errorf("musicMode after 1st click = %d, want %d", a.musicMode, musicModeInstrumental)
		}
	})

	t.Run("home-underline-tabs-first-click", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.navigate("/home")
		tt.Frame()
		if err := tt.Click("Samples"); err != nil {
			t.Fatalf("click Samples: %v", err)
		}
		tt.Frame()
		if a.homeUI.tab != 1 {
			t.Errorf("homeUI.tab after 1st click = %d, want 1", a.homeUI.tab)
		}
	})

	t.Run("voices-tabs-first-click", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.navigate("/voices")
		tt.Frame()
		if err := tt.Click("Mine"); err != nil {
			t.Fatalf("click Mine: %v", err)
		}
		tt.Frame()
		if a.voicesTab != "mine" {
			t.Errorf("voicesTab after 1st click = %q, want mine", a.voicesTab)
		}
	})

	t.Run("tab-first-click-while-sidebar-search-focused", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		a.navigate("/studio")
		tt.Frame()
		// Focus sidebar search input via Cmd+F (a.focusSearch), then click History tab.
		a.focusSearch()
		tt.Frame()
		panel, ok := tt.Find("Text to speech panel")
		if !ok {
			t.Fatalf("cannot find Text to speech panel")
		}
		tt.ClickAt(ui.Point{X: panel.X + 115, Y: panel.Y + 30})
		tt.Frame()
		if a.ttsUI.tab != studioTabHistory {
			t.Errorf("first click on History while sidebar search focused was swallowed: tab=%d, want %d", a.ttsUI.tab, studioTabHistory)
		}
	})

	t.Run("export-dialog-format-segmented-refreshes-on-first-click", func(t *testing.T) {
		a, _, tt := newTestApp(t)
		tk := &core.Take{
			ID:           "E1",
			CreatedAt:    time.Now(),
			Text:         "export test",
			Model:        kokoro,
			Voice:        "af_heart",
			Origin:       core.TakeStudio,
			AudioSeconds: 2,
		}
		addTake(t, a, *tk, 2)
		a.openExport(tk)
		// Enable FLAC in availOK so clicking it is allowed in headless Linux without ffmpeg.
		for i, ef := range exportFormats {
			if ef.id == "flac" {
				a.exp.availOK[ef.id] = true
				_ = i
			}
		}
		a.bump()
		tt.Frame()
		if !tt.HasText(".wav") {
			t.Fatalf("expected initial .wav extension, texts=%v", tt.Texts())
		}
		if err := tt.Click("FLAC"); err != nil {
			t.Fatalf("click FLAC: %v", err)
		}
		tt.Frame()
		if !tt.HasText(".flac") {
			t.Errorf("export dialog did not refresh to .flac on first click! format=%d", a.exp.format)
		}
	})
}
