package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/services"
)

// BenchmarkEditorLibrary measures work on the UI thread, with the library
// loaded. No model, audio or store reads are included in the measurements.
func BenchmarkEditorLibrary(b *testing.B) {
	lib, err := openLibrary(b.TempDir(), b.TempDir(), libraryOptions{Async: inline})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(lib.close)
	a := &app{}
	a.lib = lib
	a.initUI()
	perfLibrary{voices: 2000}.fill(a)
	for i := range a.voices {
		a.voices[i].RefAudio = "reference.wav"
	}
	model := modelRepo("qwen3-tts-1.7b-base-8bit")
	p := newLfPage(core.ProjectStory, model)
	for i := range 12 {
		id := strconv.Itoa(i)
		p.doc.Cast = append(p.doc.Cast, services.CastMember{ID: id, Name: "角色" + id, Voice: a.voices[i*157].ID})
	}
	for i := range 2000 {
		p.doc.Lines = append(p.doc.Lines, services.StoryLine{ID: strconv.Itoa(i), Text: perfLines[i%len(perfLines)], Character: p.doc.Cast[i%len(p.doc.Cast)].ID})
	}
	a.dub = &dub.Project{Settings: dub.Settings{Model: model}}
	if len(a.dubVoiceChoices()) < len(a.voices) {
		b.Fatal("model cannot use the saved voices")
	}
	b.Run("Edit", func(b *testing.B) {
		a.lfFingerprint(p)
		l := &p.doc.Lines[1000]
		for b.Loop() {
			l.Turn = !l.Turn
			a.lfFingerprint(p)
		}
	})
	b.Run("Resolve", func(b *testing.B) {
		for b.Loop() {
			resolve := a.lfResolver(&p.doc)
			for i := range p.doc.Lines {
				if _, _, ok := resolve(p.doc.Cast[i%len(p.doc.Cast)].Voice); !ok {
					b.Fatal("missing voice")
				}
			}
		}
	})
	b.Run("CastPanel", func(b *testing.B) {
		rev := ui.NewSignal(0)
		tt := ui.NewTester(func() { ui.Dynamic(func() { _ = rev.Get(); a.storyCast(p, false) }) }, 480, 720)
		defer tt.Close()
		tt.Frame()
		for b.Loop() {
			rev.Set(rev.Peek() + 1)
			tt.Frame()
		}
	})
	b.Run("DubOptions", func(b *testing.B) {
		for b.Loop() {
			a.dubVoiceOptions(a.dubVoiceChoices())
		}
	})
	a.takeStore = benchTakes{}
	for i := range 10000 {
		id := "t" + strconv.Itoa(i)
		a.takes = append(a.takes, core.Take{ID: id, Text: perfLines[i%len(perfLines)], Model: model, CreatedAt: time.Unix(int64(10000-i), 0)})
		if i%10 == 0 {
			a.history.exports = append(a.history.exports, core.Export{ID: "e" + id, Kind: "take", SourceID: id, Path: "/exports/" + id + ".wav"})
		}
	}
	a.history.exLoaded = true
	b.Run("Assets", func(b *testing.B) {
		a.assets()
		for b.Loop() {
			a.assets()
		}
	})
}
