package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

func TestVoiceIndexEdits(t *testing.T) {
	a := &app{}
	a.lib = openTestLibrary(t)
	p := newLfPage(core.ProjectStory, modelRepo("qwen3-tts-1.7b-base-8bit"))
	v := core.Voice{ID: "甲", Name: "林A", Kind: core.VoiceCloned, RefAudio: "first.wav"}
	w := v
	w.ID = "乙"
	w.RefAudio = "second.wav"
	// Deliberately the same timestamp. The event, not a formatted timestamp,
	// must invalidate the compiler even when just the audio changed.
	update := func(v core.Voice, deleted bool) {
		t.Helper()
		before := a.lfFingerprint(p)
		a.voiceChanged(core.VoiceChanged{Voice: v, Deleted: deleted})
		if after := a.lfFingerprint(p); after == before || after != a.lfFingerprint(p) {
			t.Fatal("missed or unstable fingerprint")
		}
		if !slices.IsSortedFunc(a.voices, compareVoices) {
			t.Fatal("library order changed")
		}
		for i := range a.voices {
			if a.findVoice(a.voices[i].ID) != &a.voices[i] {
				t.Fatal("old snapshot pointer")
			}
		}
	}
	check := func(resolve services.VoiceResolver, ref string, want core.Voice) {
		t.Helper()
		id, tk, ok := resolve(ref)
		if !ok || id != want.ID || tk.RefAudio != a.voicePath(&want, want.RefAudio) {
			t.Fatalf("%q: got %q %q", ref, id, tk.RefAudio)
		}
	}
	update(v, false)
	update(w, false)
	// Both first-match names and exact IDs must resolve as before.
	first := a.voices[0]
	old := a.lfResolver(&p.doc)
	check(old, "林a", first)
	check(old, v.ID, v)
	check(old, w.ID, w)
	menu := a.lfVoiceMenu(entryFor(p.doc.Model), "旁白")
	if len(menu.opts) < 3 || menu.opts[0].label != "旁白" || menu.opts[1].label != "林A" || menu.opts[2].label != "林A (2)" || menu.opts[1].preview.path != a.voicePath(&first, first.RefAudio) {
		t.Fatalf("options %+v", menu.opts)
	}
	renamed := v
	renamed.Name = "乙"
	renamed.RefAudio = "new.wav"
	update(renamed, false)
	next := a.lfResolver(&p.doc)
	check(next, "林a", w)
	check(next, "乙", w)
	check(next, "甲", renamed)
	update(renamed, true)
	if a.findVoice(v.ID) != nil {
		t.Fatal("deleted voice still found")
	}
	if _, _, ok := a.lfResolver(&p.doc)(v.ID); ok {
		t.Fatal("deleted ID resolved")
	}
	update(renamed, false)
	check(a.lfResolver(&p.doc), v.ID, renamed)
	check(old, "林a", first)
	check(old, v.ID, v)
	if menu.opts[menu.row[v.ID]].voice.Name != v.Name {
		t.Fatal("mounted menu saw later rename")
	}
}

func TestCastMenuIndependentChoices(t *testing.T) {
	a := &app{}
	a.initUI()
	a.voices = []core.Voice{{ID: "one", Name: "晓", Kind: core.VoiceBuiltin}, {ID: "two", Name: "月", Kind: core.VoiceBuiltin}}
	refs := []string{"gone", "one"}
	tt := ui.NewTester(func() {
		ui.Dynamic(func() {
			_ = a.rev.Get()
			menu := a.lfVoiceMenu(entryFor("custom"), "旁白")
			ui.Column().Children(func() {
				for i, key := range []string{"first", "second"} {
					a.lfVoicePicker(key, refs[i], menu, false, func(ref string) { refs[i] = ref })
				}
			})
		})
	}, 500, 600)
	defer tt.Close()
	settle(tt)
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasSuffix(s, " ⚠") }) || !tt.HasText("晓") {
		t.Fatalf("triggers: %v", tt.Texts())
	}
	// End in the second menu must select its own last voice, not the missing
	// reference appended for the other cast member.
	for _, key := range []ui.Key{ui.KeyTab, ui.KeyTab, ui.KeyDown, ui.KeyEnd, ui.KeyEnter} {
		tt.Key(0, key)
		settle(tt)
	}
	if refs[0] != "gone" || refs[1] != "two" {
		t.Fatalf("choices: %q, %v", refs, tt.Texts())
	}
}

func TestAssetExportSources(t *testing.T) {
	a := &app{}
	a.lib = openTestLibrary(t)
	a.history.exports = []core.Export{{ID: "e1", Kind: "take", SourceID: "t1"}, {ID: "e2", Kind: "take", SourceID: "t2"}, {ID: "e3", Kind: "take", SourceID: "t1"}, {ID: "missing", Kind: "take", SourceID: "t0"}, {ID: "skip", Kind: "voice", SourceID: "t3"}}
	check := func() {
		t.Helper()
		sources := a.exportSources()
		if len(sources) != 3 {
			t.Fatalf("keys: %v", sources)
		}
		rows := a.otherAssets()
		if len(rows) != 4 {
			t.Fatalf("rows: %d", len(rows))
		}
		for i, row := range rows {
			e := a.history.exports[i]
			tk := a.findTake(e.SourceID)
			text := ""
			if tk != nil {
				text = tk.Text
			}
			if row.key != "export:"+e.ID || row.text != text || sources[e.SourceID] != tk {
				t.Fatalf("row %s: %q, want %q", row.key, row.text, text)
			}
		}
	}
	check()
	a.putTake(core.Take{ID: "t1", Text: "第一段"})
	a.putTake(core.Take{ID: "t2", Text: "第二段", CreatedAt: time.Unix(2, 0)})
	check()
	tk := *a.findTake("t1")
	tk.Text = "编辑后"
	a.putTake(tk)
	check()
	a.takeDeleted("t2")
	check()
	a.takeDeleted("t1")
	check()
}
