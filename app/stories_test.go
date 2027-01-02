package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

const screenplay = "# The Ferry\n\nThe fog rolled in over the harbour.\n\nINES: Is this the boat to Harrow Point?\n\nTOMAS: It is the only boat.\n\nThe lights went out one by one."

func TestStoriesAutoCastRenderAndOutputs(t *testing.T) {
	a, eng, tt := newTestApp(t)
	synth := useLfSynth(a)
	a.navigate("/stories")
	tt.Frame()
	if !tt.HasText("New story") {
		t.Fatalf("empty state: %q", tt.Texts())
	}
	p := a.lfStories
	p.doc.ImportText = screenplay
	a.bump()
	tt.Frame()
	if err := tt.Click("Auto-cast"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(p.doc.Cast) != 2 || p.doc.Cast[0].Name != "Ines" || p.doc.Cast[1].Name != "Tomas" {
		t.Fatalf("cast %+v", p.doc.Cast)
	}
	if p.doc.Cast[0].Voice == "" || p.doc.Cast[0].Voice == p.doc.Cast[1].Voice || p.doc.Voice == "" {
		t.Errorf("voices round-robin: %+v, default %q", p.doc.Cast, p.doc.Voice)
	}
	if len(p.doc.Lines) != 5 || !p.doc.Lines[0].Chapter || p.doc.Lines[2].Character != p.doc.Cast[0].ID || p.doc.ImportText != "" {
		t.Fatalf("lines %+v", p.doc.Lines)
	}
	if !tt.HasText("Ines") || !tt.HasText("Line 4") {
		t.Errorf("the line list: %q", tt.Texts())
	}

	// Generate: a chapter job, then the book.
	if err := tt.Click("Generate"); err != nil {
		t.Fatalf("%v: %q", err, a.lfBlocker(p))
	}
	tt.Frame()
	jl := lfJobs(eng)
	if len(jl) != 2 || jl[0].Spec.Kind != services.KindChapter || jl[1].Spec.Kind != services.KindAssemble || jl[0].Spec.Lane != "gpu" || jl[1].Spec.Lane != "cpu" {
		t.Fatalf("jobs %+v", jl)
	}
	cp := chapterParams(t, jl[0])
	if cp.Title != "The Ferry" || len(cp.Lines) != 4 || len(cp.Voices) != 3 {
		t.Fatalf("chapter %+v", cp)
	}
	if !tt.HasText("Stop") || a.lfBlocker(a.lfBook) == "" {
		t.Errorf("rendering: %q; the audiobook page waits: %q", tt.Texts(), a.lfBlocker(a.lfBook))
	}
	playLongform(t, a, eng)
	tt.Frame()
	r := a.lfRenders[p.render]
	if r == nil || r.rec.State != core.RenderDone || r.body.Output == nil {
		t.Fatalf("render %+v", r)
	}
	if len(synth.texts) != 4 {
		t.Errorf("synthesized %q", synth.texts)
	}
	if !tt.HasText("Story ready") {
		t.Errorf("outputs: %q", tt.Texts())
	}
	tt.Resize(2400, 1000) // the outputs in view, clear of the toasts
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if m := strings.Join(tt.Menu(), "|"); !strings.Contains(m, "Whole book") || !strings.Contains(m, "Chapter times (.txt)") {
		t.Errorf("the Save menu: %q", m)
	}
	tt.CloseMenu()
	tt.Resize(1100, 720)
	// Save the cue sheet and the chapters (as the dialogs would).
	dir := t.TempDir()
	a.writeOutput(a.lib.svc.Library, r.rec, "cues", r.body.Output.Cues, filepath.Join(dir, "cues.txt"), "txt", 0)
	a.writeChapters(a.lib.svc.Library, r.rec, r.body.Output.Chapters, dir, nil)
	cues, err := os.ReadFile(filepath.Join(dir, "cues.txt"))
	if err != nil || !strings.HasPrefix(string(cues), "00:00:00\tThe Ferry") {
		t.Errorf("cues %q %v", cues, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "01 The Ferry.wav")); err != nil {
		t.Errorf("chapter: %v", err)
	}
	if n, _ := a.lib.svc.Library.Counts(t.Context(), ""); n["export"] != 2 {
		t.Errorf("exports recorded: %v", n)
	}

	// The same story again: every chunk from the cache.
	synth.texts = nil
	a.startLf(p, "")
	playLongform(t, a, eng)
	tt.Frame()
	if len(synth.texts) != 0 || !tt.HasText("Reused 1 already-rendered chapter.") {
		t.Errorf("again: %q %q", synth.texts, tt.Texts())
	}
}

func TestStoryLines(t *testing.T) {
	a, eng, tt := newTestApp(t)
	useLfSynth(a)
	tt.Resize(1100, 1800) // every line in view
	a.navigate("/stories")
	p := a.lfStories
	tt.Frame()
	if err := tt.Click("Load sample"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	n := len(p.doc.Lines)
	if n < 8 || len(p.doc.Cast) != 2 || p.doc.Title == "" {
		t.Fatalf("sample %d lines, cast %+v", n, p.doc.Cast)
	}
	// Options of line 2: a tone, a speed, a pause after.
	p.sel = 2
	a.bump()
	tt.Frame()
	tt.Click("Insert")
	if err := tt.ChooseMenuItem("Laughter"); err != nil {
		t.Fatalf("%v %q", err, tt.Menu())
	}
	if !strings.HasSuffix(p.doc.Lines[2].Text, "[laughter]") {
		t.Errorf("tone: %q", p.doc.Lines[2].Text)
	}
	tt.Click("Insert")
	if err := tt.ChooseMenuItem("Insert pause"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.doc.Lines[2].Text, "[pause 500ms]") {
		t.Errorf("pause: %q", p.doc.Lines[2].Text)
	}
	// Move it up, delete it, add a line after the selection.
	id := p.doc.Lines[2].ID
	a.moveLine(p, 2, -1)
	if p.doc.Lines[1].ID != id || p.sel != 1 {
		t.Errorf("moved: sel %d", p.sel)
	}
	a.deleteLine(p, 1)
	if len(p.doc.Lines) != n-1 || p.sel != -1 {
		t.Errorf("deleted: %d lines, sel %d", len(p.doc.Lines), p.sel)
	}
	p.sel = 0
	a.addLine(p, false)
	if len(p.doc.Lines) != n || p.sel != 1 || p.doc.Lines[1].Text != "" {
		t.Errorf("added: sel %d", p.sel)
	}
	a.deleteLine(p, 1)
	tt.Frame()

	// Preview a line: an audition of that line only.
	line := p.doc.Lines[2]
	a.startLf(p, "line:"+line.ID)
	tt.Frame()
	jl := lfJobs(eng)
	if len(jl) != 1 || jl[0].Spec.Priority <= 0 {
		t.Fatalf("audition jobs %+v", jl)
	}
	if cp := chapterParams(t, jl[0]); len(cp.Lines) != 1 || cp.Lines[0].ID != line.ID || cp.Loudness != "" {
		t.Fatalf("audition %+v", cp)
	}
	playLongform(t, a, eng)
	tt.Frame()
	if st, r := a.auditionState(p, "line:"+line.ID); st != "done" || a.pl.Current() != "audition:"+r.rec.ID {
		t.Errorf("audition %s, playing %q", st, a.pl.Current())
	}

	// Removing a character gives its lines to the narrator.
	ines := p.doc.Cast[0].ID
	a.removeCast(p, ines)
	for _, l := range p.doc.Lines {
		if l.Character == ines {
			t.Fatal("a line kept a removed character")
		}
	}
	// A line without any voice blocks Generate, and says which.
	p.doc.Voice = ""
	p.doc.Cast = nil
	for i := range p.doc.Lines {
		p.doc.Lines[i].Character = ""
	}
	a.bump()
	tt.Frame()
	if msg := a.lfBlocker(p); !strings.Contains(msg, "has no voice") {
		t.Errorf("blocker %q", msg)
	}
}

func TestStorySplitAndImport(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/stories")
	p := a.lfStories
	p.doc.ImportText = "# One\n\nFirst sentence. Second sentence.\n\nA paragraph."
	p.doc.SplitBy = "sentences"
	a.bump()
	tt.Frame()
	if err := tt.Click("Split into lines"); err != nil {
		t.Fatal(err)
	}
	if len(p.doc.Lines) != 4 || !p.doc.Lines[0].Chapter || p.doc.Lines[0].Text != "One" || p.doc.Lines[1].Text != "First sentence." {
		t.Fatalf("lines %+v", p.doc.Lines)
	}
	// An SRT file comes in without its timings.
	f := filepath.Join(t.TempDir(), "subs.srt")
	os.WriteFile(f, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello there.\n\n2\n00:00:03,000 --> 00:00:04,000\nGeneral Kenobi.\n"), 0o644)
	a.importStoryFrom(p, f)
	if !strings.Contains(p.doc.ImportText, "Hello there.") || strings.Contains(p.doc.ImportText, "-->") {
		t.Errorf("imported %q", p.doc.ImportText)
	}
}

// The render bar's Clear empties the lines at once (the cast stays), and
// Undo brings them back.
func TestStoriesClearWithUndo(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/stories")
	tt.Frame()
	p := a.lfStories
	p.doc.ImportText = screenplay
	a.bump()
	tt.Frame()
	if err := tt.Click("Auto-cast"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	lines, cast := len(p.doc.Lines), len(p.doc.Cast)
	if lines == 0 {
		t.Fatal("no lines")
	}
	if err := tt.Click("Clear"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if len(p.doc.Lines) != 0 || len(p.doc.Cast) != cast {
		t.Fatalf("after Clear: %d lines, %d cast", len(p.doc.Lines), len(p.doc.Cast))
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if len(p.doc.Lines) != lines {
		t.Fatalf("after Undo: %d lines, want %d", len(p.doc.Lines), lines)
	}
}

func TestStoryLineRerollButton(t *testing.T) {
	a, eng, tt := newTestApp(t)
	synth := useLfSynth(a)
	tt.Resize(1200, 1800)
	a.navigate("/stories")
	p := a.lfStories
	p.doc.ImportText = "# Chapter One\n\nINES: Good morning.\n\nTOMAS: Morning!\n\n# Chapter Two\n\nINES: Ready to go?\n\nTOMAS: Always ready."
	a.bump()
	tt.Frame()
	if err := tt.Click("Auto-cast"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Line layout: [0] Chapter One, [1] Ines, [2] Tomas, [3] Chapter Two, [4] Ines, [5] Tomas.
	if len(p.doc.Lines) != 6 || !p.doc.Lines[0].Chapter || !p.doc.Lines[3].Chapter {
		t.Fatalf("unexpected lines: %+v", p.doc.Lines)
	}

	rerollButtons := func() []ui.AccessInfo {
		var out []ui.AccessInfo
		for _, info := range tt.AccessAll() {
			if info.Name == "Try another take" {
				out = append(out, info)
			}
		}
		return out
	}

	// Before any render, the reroll button stays hidden.
	if btns := rerollButtons(); len(btns) != 0 {
		t.Fatalf("before render: got %d reroll buttons, want 0", len(btns))
	}

	// Render the full 2-chapter story.
	if err := tt.Click("Generate"); err != nil {
		t.Fatalf("Generate: %v (blocker: %q)", err, a.lfBlocker(p))
	}
	tt.Frame()
	playLongform(t, a, eng)
	tt.Frame()
	if len(synth.texts) != 4 {
		t.Fatalf("initial synth = %d, want 4", len(synth.texts))
	}

	// After render, all 4 spoken lines show an enabled reroll button.
	btns := rerollButtons()
	if len(btns) != 4 {
		t.Fatalf("after render: got %d reroll buttons, want 4", len(btns))
	}
	for i, b := range btns {
		if b.Disabled {
			t.Errorf("reroll button %d unexpectedly disabled", i)
		}
	}

	// Click the reroll button for line 5 (last spoken line, in Chapter Two).
	// Because a full render already exists, this refreshes p.render (not an audition)
	// so the main player and exports pick up the new take while unchanged lines hit cache.
	oldRender := p.render
	p.auditions["chapter:1"] = "stale-audition"
	synth.texts = nil
	target := btns[3].Bounds
	tt.ClickAt(ui.Point{X: target.X + target.W/2, Y: target.Y + target.H/2})
	tt.Frame()
	if p.doc.Lines[5].Reroll != 1 {
		t.Fatalf("line 5 Reroll = %d, want 1", p.doc.Lines[5].Reroll)
	}
	if p.render == "" || p.render == oldRender {
		t.Fatalf("p.render = %q, want a new full render (old %q)", p.render, oldRender)
	}
	if _, ok := p.auditions["chapter:1"]; ok {
		t.Fatalf("stale chapter:1 audition was not cleared: %+v", p.auditions)
	}
	jl := lfJobs(eng)
	if len(jl) != 3 || jl[0].Spec.Kind != services.KindChapter || jl[1].Spec.Kind != services.KindChapter || jl[2].Spec.Kind != services.KindAssemble {
		t.Fatalf("reroll full render jobs = %+v, want 2 chapters + assemble", jl)
	}
	cp := chapterParams(t, jl[1])
	if cp.Index != 1 || len(cp.Lines) != 2 || cp.Lines[0].Reroll != 0 || cp.Lines[1].Reroll != 1 {
		t.Fatalf("chapter 1 params = %+v", cp)
	}
	// While the full render is running (locked), all reroll buttons are disabled.
	btns = rerollButtons()
	if len(btns) != 4 || !btns[3].Disabled {
		t.Errorf("expected reroll button disabled while full render runs: %+v", btns)
	}

	// Finish the full render: only line 5 re-synthesises; chapters 0 and line 4 hit cache.
	playLongform(t, a, eng)
	tt.Frame()
	if len(synth.texts) != 1 || !strings.Contains(synth.texts[0], "Always ready") {
		t.Fatalf("reroll synth = %q, want only line 5", synth.texts)
	}
	if r := a.lfRenders[p.render]; r == nil || r.rec.State != core.RenderDone || r.body.Output == nil {
		t.Fatalf("updated full render = %+v", r)
	}

	// Tooltip reflects the take number after reroll and button is enabled again.
	btns = rerollButtons()
	if len(btns) != 4 || btns[3].Disabled {
		t.Fatalf("after reroll done: btns = %+v", btns)
	}
	if !strings.Contains(btns[3].Description, "take 2") {
		t.Errorf("reroll tooltip = %q, want take 2", btns[3].Description)
	}

	// When locked (importing), all reroll buttons are disabled and clicks are ignored.
	p.importing = true
	a.bump()
	tt.Frame()
	btns = rerollButtons()
	if len(btns) != 4 || !btns[3].Disabled {
		t.Fatalf("when locked: btns = %+v, want disabled", btns)
	}
	tt.ClickAt(ui.Point{X: btns[3].Bounds.X + btns[3].Bounds.W/2, Y: btns[3].Bounds.Y + btns[3].Bounds.H/2})
	tt.Frame()
	if p.doc.Lines[5].Reroll != 1 {
		t.Fatalf("locked click incremented Reroll to %d", p.doc.Lines[5].Reroll)
	}
	p.importing = false
	a.bump()
	tt.Frame()

	// Without a full render (only a chapter audition exists), reroll triggers
	// a single-chapter audition preserving ChapterSpec.Index.
	p.render = ""
	a.startLf(p, "chapter:1")
	tt.Frame()
	playLongform(t, a, eng)
	tt.Frame()
	synth.texts = nil
	btns = rerollButtons()
	if len(btns) != 2 {
		t.Fatalf("audition-only reroll buttons = %d, want 2 (Chapter Two lines)", len(btns))
	}
	tt.ClickAt(ui.Point{X: btns[1].Bounds.X + btns[1].Bounds.W/2, Y: btns[1].Bounds.Y + btns[1].Bounds.H/2})
	tt.Frame()
	if p.doc.Lines[5].Reroll != 2 {
		t.Fatalf("audition reroll = %d, want 2", p.doc.Lines[5].Reroll)
	}
	jl = lfJobs(eng)
	if len(jl) != 1 || jl[0].Spec.Kind != services.KindChapter {
		t.Fatalf("audition reroll jobs = %+v, want single KindChapter", jl)
	}
	if cp := chapterParams(t, jl[0]); cp.Index != 1 || cp.Lines[1].Reroll != 2 {
		t.Fatalf("audition chapter params = %+v", cp)
	}
	playLongform(t, a, eng)
	tt.Frame()
	if len(synth.texts) != 1 || !strings.Contains(synth.texts[0], "Always ready") {
		t.Fatalf("audition reroll synth = %q, want only line 5", synth.texts)
	}
}
