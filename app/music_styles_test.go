package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/music"
)

func musicClick(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	if err := tt.Click(s); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	tt.Frame()
}
func TestMusicStylesNarrow(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	tt.Resize(610, 570)
	a.navigate("/music")
	a.musicModel = "ace-step-1.5-sft-gguf"
	a.musicSteps = 32
	a.musicSeed = "78"
	a.musicLang = "ja"
	a.musicLyrics = "[Chorus]\n雨が降る  \n"
	a.musicPrompt = "my prompt"
	original := a.composition()
	a.bump()
	tt.Frame()
	click := func(s string) { musicClick(t, tt, s) }
	click("Style library")
	if !a.musicStyles.open || tt.HasText("Play my track") {
		t.Fatalf("style book: %q", tt.Texts())
	}
	click("Favorite Lo-fi guitar BGM")
	if !slices.Contains(a.settings.Get().Music.StyleStars, "lofi") {
		t.Fatal("favorite not persisted")
	}
	click("Favorites")
	if tt.HasText("Midnight jazz trio") {
		t.Fatal("stars filter")
	}
	click("Apply Lo-fi guitar BGM")
	if a.musicMode != musicModeInstrumental || a.musicLyrics != original.lyrics || a.musicLang != "ja" || a.musicModel != "ace-step-1.5-sft-gguf" || a.musicSteps != 32 || a.musicSeed != "78" {
		t.Fatalf("lost settings: %+v", a.composition())
	}
	click("Undo suggestion")
	if a.composition() != original {
		t.Fatalf("undo: %+v", a.composition())
	}
	click("Style library")
	click("Scene")
	if err := tt.ChooseMenuItem("Evening"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click("Genre")
	if err := tt.ChooseMenuItem("Pop"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Midnight jazz trio") || tt.HasText("Cinematic orchestral") {
		t.Fatal("filters not combined")
	}
	click("Apply Acoustic pop vocal")
	if a.musicMode != musicModeVocal || a.musicLyrics != original.lyrics || a.musicLang != "ja" || a.musicPrompt == original.Prompt {
		t.Fatalf("vocal apply: %+v", a.composition())
	}
}

func TestMusicSaveRecipe(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/music")
	a.musicLyrics = "verse"
	a.musicKey = "F major"
	a.musicTimeSig = "3"
	a.bump()
	tt.Frame()
	click := func(s string) { musicClick(t, tt, s) }
	r, _ := tt.Find("Style and prompt")
	pt := r.Center()
	pt.Y += 55
	tt.ClickAt(pt)
	tt.Frame()
	tt.Type("Fine piano")
	if a.musicPrompt != "Fine piano" {
		t.Fatalf("typing: %q", a.musicPrompt)
	}
	tt.Frame()
	click("Style library")
	click("Recipe name")
	tt.Type("My tune")
	tt.Frame()
	click("Save recipe")
	if len(a.settings.Get().Music.Recipes) != 1 {
		t.Fatal("save failed")
	}
	click("Apply Lo-fi guitar BGM")
	click("Style library")
	click("Apply My tune")
	if a.musicKey != "F major" || a.musicTimeSig != "3" || a.musicPrompt != "Fine piano" || a.musicLyrics != "verse" || a.musicMode != musicModeVocal {
		t.Fatalf("recipe: %+v", a.composition())
	}
	click("Style library")
	click("Delete recipe")
	click("Delete")
	if len(a.settings.Get().Music.Recipes) != 0 {
		t.Fatal("delete failed")
	}
}

func TestMusicStyleTracks(t *testing.T) {
	r := musicExamples()[0].recipe("en")
	a := &app{}
	tk := core.Take{Origin: core.TakeMusic, ID: "mine", Music: &core.TakeMusicMeta{Prompt: r.Prompt, Instrumental: true}, AudioSeconds: 5, File: "mine.wav"}
	a.takes = []core.Take{tk}
	if a.musicStyleTake(r) == nil {
		t.Fatal("did not match own track")
	}
	a.takes[0].Music.Instrumental = false
	if a.musicStyleTake(r) != nil {
		t.Fatal("wrong mode")
	}
	a.takes[0].Music.Instrumental = true
	a.takes[0].File = ""
	if a.musicStyleTake(r) != nil {
		t.Fatal("missing audio")
	}
}

func TestMusicPromptFirstGenerate(t *testing.T) {
	runner := &fakeMusicRunner{}
	a, tt := newMusicTestApp(t, runner)
	a.navigate("/music")
	tt.Frame()
	r, _ := tt.Find("Style and prompt")
	p := r.Center()
	p.Y += 55
	tt.ClickAt(p)
	tt.Type("Flute")
	tt.Frame()
	if tt.HasText("Get started with") {
		t.Fatal("starter buttons remained after typing")
	}
	musicClick(t, tt, "Generate")
	if len(runner.reqs) != 1 || runner.reqs[0].Prompt != "Flute" {
		t.Fatalf("failed on first click: %+v", runner.reqs)
	}
}

func TestMusicStyleDuration(t *testing.T) {
	a := &app{}
	a.musicModel = music.FlashModelID
	r := musicExamples()[2].recipe("en")
	a.applyMusicStyle(r, "")
	if a.musicDuration != 30 {
		t.Fatalf("flash duration %v", a.musicDuration)
	}
	a.musicModel = "ace-step-1.5-turbo-gguf"
	r.Duration = 7
	a.applyMusicStyle(r, "")
	if a.musicDuration != 15 {
		t.Fatalf("standard duration %v", a.musicDuration)
	}
}
