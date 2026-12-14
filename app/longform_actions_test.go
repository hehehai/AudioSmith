package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/services"
)

// Exercise the actual retained controls: calling moveLine/deleteLine
// directly doesn't catch actions that only update a build-local variable.
func TestLongformRowActions(t *testing.T) {
	a, _, _ := newTestApp(t)
	p := &lfPage{sel: -1}
	p.doc.Lines = []services.StoryLine{{ID: "one", Text: "First"}, {ID: "two", Text: "Second", Character: "cast"}}
	p.doc.Cast = []services.CastMember{{ID: "cast", Name: "Sam"}}
	p.doc.Lexicon = []services.LexiconEntry{{Word: "read", Say: "red"}}
	tt := ui.NewTester(func() {
		ui.Dynamic(func() {
			_ = a.rev.Get()
			ui.Column().Children(func() {
				a.storyLines(p, false)
				a.storyCast(p, false)
				a.lexiconCard(p, false)
			})
		})
	}, 1100, 900)
	defer tt.Close()
	settle(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		settle(tt)
	}
	click("Move down")
	if p.doc.Lines[0].ID != "two" {
		t.Error("line was not moved")
	}
	click("Remove character")
	if len(p.doc.Cast) != 0 || p.doc.Lines[0].Character != "" {
		t.Error("character was not removed")
	}
	p.narrow = true
	a.bump()
	settle(tt)
	click("More line actions")
	if err := tt.ChooseMenuItem("Remove line"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if len(p.doc.Lines) != 1 || p.doc.Lines[0].ID != "one" {
		t.Error("line was not removed")
	}
	click("Remove")
	if len(p.doc.Lexicon) != 0 {
		t.Error("pronunciation was not removed")
	}
}

func TestBookCastPickerWritesMap(t *testing.T) {
	a, _, _ := newTestApp(t)
	p := &lfPage{}
	p.doc.Script = "[voice:Sam]Hello.[voice:default]"
	p.doc.VoiceCast = map[string]string{"Sam": "old"}
	tt := ui.NewTester(func() { a.bookCastCard(p, false) }, 500, 450)
	defer tt.Close()
	settle(tt)
	for _, key := range []ui.Key{ui.KeyTab, ui.KeyDown, ui.KeyHome, ui.KeyEnter} {
		tt.Key(0, key)
		tt.Frame()
	}
	if p.doc.VoiceCast["Sam"] != "" {
		t.Fatalf("cast: %v", p.doc.VoiceCast)
	}
}
