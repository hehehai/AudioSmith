package main

import (
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/dub"
)

// TestModelPicker: the Studio's picker lists the recommended models for
// the interface's language first, by friendly name with their one line,
// tags and hints; the
// others come with "Show all models"; picking one applies it; removed
// models are never offered.
func TestModelPicker(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Frame()
	a.pickerOpen = map[string]bool{"model": true}
	a.bump()
	tt.Frame()
	texts := strings.Join(tt.Texts(), "|")
	for _, want := range []string{"Recommended", "Fast English voices", "The fastest, most natural built-in English voices; light on memory.", "Built-in voices", "Speed ●●● · Quality ●●●", "English clone", "Show all models (7)"} {
		if !strings.Contains(texts, want) {
			t.Errorf("picker lacks %q: %s", want, texts)
		}
	}
	if strings.Contains(texts, "Marvis TTS 250M") {
		t.Error("the others show before Show all models")
	}
	tt.Click("Show all models (7)")
	tt.Frame()
	texts = strings.Join(tt.Texts(), "|")
	for _, l := range []string{"Standard voices", "Multilingual all-rounder", "Non-commercial", "Custom Hugging Face repo"} {
		if !strings.Contains(texts, l) {
			t.Errorf("all models lack %q", l)
		}
	}
	for _, r := range catalog.Builtin().Removed {
		if strings.Contains(texts, "|"+r.Label+"|") {
			t.Errorf("removed %s offered", r.ID)
		}
	}
	if err := tt.Click("High-fidelity clone"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.preset().ID != "qwen3-tts-1.7b-base-8bit" || a.pickerOpen["model"] {
		t.Errorf("picked %s, open %v", a.preset().ID, a.pickerOpen["model"])
	}
}

// TestModelPickerDub: the dub's picker greys out the models that can't
// clone, with the reason.
func TestModelPickerDub(t *testing.T) {
	d := newDubTest(t, 3)
	a, tt := d.a, d.tt
	a.dubSourceFile(d.src)
	a.dubStep = dubStepGenerate
	a.dubSide.set, a.dubSide.open = true, true
	a.pickerOpen = map[string]bool{"gen-model": true}
	a.pickerAll = map[string]bool{"gen-model": true}
	// Tall enough for the whole list (Irodori and the VOICEVOX connector
	// lengthened it): MyGo 0.10's Click needs the row on screen.
	tt.Resize(1100, 1600)
	tt.Frame()
	tt.Frame()
	texts := strings.Join(tt.Texts(), "|")
	if !strings.Contains(texts, "Can't clone: the dub won't sound like the speakers") || !strings.Contains(texts, "Speaks in a saved or cloned voice at about real time: long narration and dubbing.") {
		t.Errorf("dub picker: %s", texts)
	}
	if err := tt.Click("Fast English voices"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.dub.Settings.Model == entry(t, "kokoro-82m-bf16").Repo {
		t.Error("a model that can't clone was picked")
	}
	_ = dub.TimingSmart
}

func BenchmarkModelPickerOptions(b *testing.B) {
	c := catalog.Builtin()
	for b.Loop() {
		recs := c.RecommendedFor(catalog.WorkflowDub, "zh-Hans", []string{"ja", "vi"})
		pickerOthers(catalog.WorkflowDub, recs, pickerOpts{})
	}
}

func TestModelPickerOnlyOrder(t *testing.T) {
	design := []catalog.Capability{catalog.CapDesign}
	only := []catalog.Entry{{ID: "a"}, {ID: "b", Capabilities: design}, {ID: "rec"}, {ID: "c"}, {ID: "d", Capabilities: design}}
	got := pickerOthers(catalog.WorkflowDesign, only[2:3], pickerOpts{Only: only})
	ids := func(es []catalog.Entry) string {
		var ids []string
		for i := range es {
			ids = append(ids, es[i].ID)
		}
		return strings.Join(ids, ",")
	}
	if ids(got) != "b,d,a,c" || ids(only) != "a,b,rec,c,d" {
		t.Fatalf("got %s, source %s", ids(got), ids(only))
	}
	if len(pickerOthers(catalog.WorkflowDesign, nil, pickerOpts{Only: []catalog.Entry{}})) != 0 {
		t.Error("ignored explicit empty list")
	}
}
