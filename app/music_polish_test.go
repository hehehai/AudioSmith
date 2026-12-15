package main

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/services"
)

func TestMusicPolishDialog(t *testing.T) {
	runner := &fakeMusicRunner{}
	a, tt := newMusicTestApp(t, runner)
	a.navigate("/music")
	a.musicPrompt = "Plucked strings"
	a.musicLyrics = "[Verse]\nOne, two"
	a.bump()
	tt.Frame()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("click %s: %v %q", name, err, tt.Texts())
		}
		tt.Frame()
		tt.Frame()
	}
	click("Generate")
	original := a.musicLastID
	if original == "" || a.musicPolish != nil {
		t.Fatal("unexpected processing")
	}
	click("Enhance sound")
	d := a.musicPolish
	if d == nil || d.preview == nil || !tt.HasText("Original audio check") || !tt.HasText("Check lyrics locally") || d.lyrics != nil || !a.playbackModalOpen() {
		t.Fatalf("dialog: %+v %q", d, tt.Texts())
	}
	path := d.preview.Path(false)
	click("Vocal boost")
	if d.opt.Preset != services.MusicVocals || d.preview == nil {
		t.Fatalf("preset: %+v", d)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("retained old preview")
	}
	click("Fine-tune")
	if !tt.HasText("De-essing") {
		t.Fatal(tt.Texts())
	}
	click("Save a copy")
	if a.musicPolish != nil || a.musicLastID == original || len(a.musicTakes()) != 2 || len(runner.reqs) != 1 {
		t.Fatalf("after save: %+v %q", a.musicPolish, tt.Texts())
	}
	click("Enhance sound")
	click("Back to original")
	if a.musicLastID != original || a.musicPolish != nil {
		t.Fatal("source not restored")
	}
	click("Enhance sound")
	path = a.musicPolish.preview.Path(true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.musicPolish != nil || a.playbackModalOpen() {
		t.Fatal("Escape did not close")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("leaked preview on Escape")
	}
}
