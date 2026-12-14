package main

import (
	"strconv"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

func BenchmarkEditor(b *testing.B) {
	a := &app{studioState: newStudioState(settings.Settings{})}
	script := strings.Repeat("明天出发 [pause 300ms] [slow]A new day[/slow].\n", 100)
	a.text = script
	a.syncScript()
	a.scriptStats()
	b.Run("StudioCached", func(b *testing.B) {
		for b.Loop() {
			a.scriptStats()
		}
	})
	b.Run("StudioRefresh", func(b *testing.B) {
		for b.Loop() {
			a.script.statsFor = ""
			a.scriptStats()
		}
	})
	p := newLfPage(core.ProjectStory, "model")
	for i := range 2000 {
		p.doc.Lines = append(p.doc.Lines, services.StoryLine{ID: strconv.Itoa(i), Text: "明天出发。A new day.", Character: "A"})
	}
	b.Run("StoryUnchanged", func(b *testing.B) {
		for b.Loop() {
			a.lfFingerprint(p)
		}
	})
	b.Run("StoryEdit", func(b *testing.B) {
		l := &p.doc.Lines[1000]
		for b.Loop() {
			l.Turn = !l.Turn
			a.lfFingerprint(p)
		}
	})
	b.Run("StoryCopy", func(b *testing.B) {
		for b.Loop() {
			lfDocCopy(&p.doc)
		}
	})
	b.Run("DialogueChoice", func(b *testing.B) {
		for b.Loop() {
			dialogueChoice(32, &p.doc)
		}
	})
}

func BenchmarkDubTimelineQC(b *testing.B) {
	a := &app{}
	track := dub.Track{Lines: map[string]dub.Render{}, QC: &dub.QCReport{Keys: dub.QCKeys{}}}
	a.dubLang = "zh"
	a.dub = &dub.Project{}
	for i := range 1000 {
		id := strconv.Itoa(i)
		a.dub.Segments = append(a.dub.Segments, dub.Segment{ID: id, Start: float64(i), End: float64(i) + 1.1})
		track.Lines[id] = dub.Render{Key: id}
		track.QC.Keys[id] = id
		track.QC.Lines = append(track.QC.Lines, dub.QCLine{ID: id, Flagged: i%25 == 0})
	}
	a.dub.PutTrack(dub.Track{Lang: a.dubLang, Lines: track.Lines, QC: track.QC})
	for b.Loop() {
		a.dubTLModel()
	}
}

func TestDubTimelineVerifiedOverlap(t *testing.T) {
	a := &app{}
	a.dubLang = "zh"
	a.dub = &dub.Project{Segments: []dub.Segment{{ID: "a", End: 1.2}, {ID: "b", Start: 1, End: 2}, {ID: "c", Start: 2}}}
	track := dub.Track{Lang: "zh", Lines: map[string]dub.Render{"a": {Key: "1"}}, QC: &dub.QCReport{Keys: dub.QCKeys{"a": "1"}, Lines: []dub.QCLine{{ID: "a", Flagged: true}}}}
	a.dub.PutTrack(track)
	bs := a.dubTLModel().Blocks
	if !bs[0].Overlap || !bs[1].Overlap || bs[2].Overlap || !bs[0].Flag || bs[1].Flag {
		t.Fatalf("blocks: %+v", bs)
	}
	track.Lines["a"] = dub.Render{Key: "2"}
	if a.dubTLModel().Blocks[0].Flag {
		t.Fatal("stale QC flag")
	}
}

func TestStoryCompileCopy(t *testing.T) {
	a := &app{}
	p := newLfPage(core.ProjectStory, "model")
	d := &p.doc
	d.Lines = []services.StoryLine{{Text: "甲"}}
	d.Cast = []services.CastMember{{Name: "A"}}
	d.Lexicon = []services.LexiconEntry{{Word: "A"}}
	d.VoiceCast = map[string]string{"A": "1"}
	copy := lfDocCopy(d)
	old := a.lfFingerprint(p)
	d.Lines[0].Text = "乙"
	if next := a.lfFingerprint(p); old == next || next != a.lfFingerprint(p) {
		t.Fatal("in-place edit must change fingerprint exactly once")
	}
	d.Cast[0].Name = "B"
	d.Lexicon[0].Word = "B"
	d.VoiceCast["A"] = "2"
	if copy.Lines[0].Text != "甲" || copy.Cast[0].Name != "A" || copy.Lexicon[0].Word != "A" || copy.VoiceCast["A"] != "1" {
		t.Fatal("compiler saw subsequent edits")
	}
}
