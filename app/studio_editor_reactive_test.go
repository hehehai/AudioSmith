package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

func TestStudioEditorReactiveSyncWithoutPageRebuild(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	a, _, tt := newTestApp(t)
	a.selectModel(entry(t, "neutts-mini-1"))
	a.text = ""
	a.bump()
	tt.Frame()
	tt.Frame()

	if !tt.HasText("Get started with") {
		t.Fatalf("expected empty-state chips initially, texts=%q", tt.Texts())
	}
	if !tt.HasText("0 characters") {
		t.Fatalf("expected 0 characters initially, texts=%q", tt.Texts())
	}
	if a.canGenerate() {
		t.Fatal("expected Generate disabled while script is empty")
	}

	pageBuilds := 0
	a.onPageBuild = func() { pageBuilds++ }

	sample := strings.Join([]string{
		"A winter fishing festival opened at Lianhuan Lake in northeast China on December 27.",
		"Fish can live in cold lakes under the ice. At the lake, fishermen pull large nets out of the water.",
		"Visitors can watch the fishermen, taste local food and enjoy winter sports.",
	}, "\n")

	// 1. Simulate macOS Cmd+V Edit-menu paste via editor.Command (which in MyGo
	// omits afterInput and relies on st.OnInput(InputCommand) -> Relayout + sync).
	a.uiCtx.WriteClipboard(sample)
	if r, ok := tt.Find("Script"); ok {
		tt.ClickAt(ui.Point{X: r.X + 20, Y: r.Y + 20})
		tt.Frame()
	}
	// Trigger paste through Buffer.Edit (external edit) and through OnInput Command.
	a.script.st.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: sample})
	tt.Frame()
	tt.Frame()

	if a.text != sample {
		t.Fatalf("a.text not synced from editor edit: got %q", a.text)
	}
	if pageBuilds != 0 {
		t.Fatalf("expected 0 full studioPage rebuilds on editor paste, got %d", pageBuilds)
	}
	if tt.HasText("Get started with") {
		t.Fatal("empty-state chips stayed visible after pasting text into editor")
	}
	if !tt.HasText("260 characters") {
		t.Fatalf("character count did not update to 260 after pasting text, texts=%q", tt.Texts())
	}
	if !a.canGenerate() {
		t.Fatal("expected Generate enabled after pasting text into editor")
	}

	// 2. Simulate macOS Edit-menu Command("paste") path via OnInput + direct Insert
	// (mirrors ed.Command calling offer(InputCommand) then ed.paste without afterInput).
	if a.script.st.OnInput == nil {
		t.Fatal("expected st.OnInput hook to be installed for macOS InputCommand paste")
	}
	_ = a.script.st.OnInput(editor.InputEvent{Kind: editor.InputCommand, Text: "paste"})
	a.script.st.Insert(" Wow!")
	tt.Frame()
	tt.Frame()

	if a.text != sample+" Wow!" {
		t.Fatalf("InputCommand paste not synced: got %q", a.text)
	}
	if pageBuilds != 0 {
		t.Fatalf("expected 0 full studioPage rebuilds on InputCommand paste, got %d", pageBuilds)
	}

	// 3. Simulate incremental keyboard typing without calling a.bump().
	for _, ch := range []string{" ", "O", "K"} {
		a.insertScript(ch)
		tt.Frame()
	}
	if a.text != sample+" Wow! OK" {
		t.Fatalf("incremental insert not synced: got %q", a.text)
	}
	if pageBuilds != 0 {
		t.Fatalf("expected 0 full studioPage rebuilds during typing, got %d", pageBuilds)
	}

	// 4. Simulate clearing the buffer (Cmd+A + Backspace) without a.bump().
	a.script.st.Buffer.Edit(editor.Edit{Start: 0, End: a.script.st.Buffer.Len(), Text: ""})
	tt.Frame()
	tt.Frame()

	if a.text != "" {
		t.Fatalf("expected empty a.text after clearing buffer, got %q", a.text)
	}
	if !tt.HasText("Get started with") {
		t.Fatal("expected empty-state chips to reappear after clearing editor")
	}
	if !tt.HasText("0 characters") {
		t.Fatalf("expected 0 characters after clearing editor, texts=%q", tt.Texts())
	}
	if a.canGenerate() {
		t.Fatal("expected Generate disabled after clearing editor")
	}
	if pageBuilds != 0 {
		t.Fatalf("expected 0 full studioPage rebuilds after clearing editor, got %d", pageBuilds)
	}
}

func TestAudiobookEditorInputCommandSync(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	a, _, tt := newTestApp(t)
	a.navigate("/audiobook")
	p := a.lfBook
	a.setManuscript(p, "# Chapter One\n\nOpening line.")
	a.bump()
	tt.Frame()
	tt.Frame()

	if p.ed.OnInput == nil {
		t.Fatal("expected Audiobook manuscript editor OnInput hook to be installed")
	}

	// Simulate macOS Edit-menu Command("paste") path via OnInput(InputCommand)
	// followed by a buffer insert that bypasses editor.afterInput.
	_ = p.ed.OnInput(editor.InputEvent{Kind: editor.InputCommand, Text: "paste"})
	p.ed.Insert(" Pasted paragraph.")
	tt.Frame()
	tt.Frame()

	if !strings.Contains(p.doc.Script, "Pasted paragraph.") {
		t.Fatalf("Audiobook manuscript not synced after InputCommand paste: %q", p.doc.Script)
	}
	if p.edVersion != p.ed.Buffer.Version() {
		t.Fatalf("p.edVersion = %d, want %d", p.edVersion, p.ed.Buffer.Version())
	}

	// Navigate away and back, then trigger InputCommand again to ensure no stale ui.Element is held.
	a.navigate("/studio")
	tt.Frame()
	a.navigate("/audiobook")
	tt.Frame()
	_ = p.ed.OnInput(editor.InputEvent{Kind: editor.InputCommand, Text: "paste"})
	p.ed.Insert(" Second paste.")
	tt.Frame()
	tt.Frame()

	if !strings.Contains(p.doc.Script, "Second paste.") {
		t.Fatalf("Audiobook manuscript not synced after returning to page: %q", p.doc.Script)
	}
}

func TestStudioEditorLargeScriptStatsDebounce(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	studioDeferAlways = true
	t.Cleanup(func() { studioDeferAlways = false })

	a, _, tt := newTestApp(t)
	q := make(chan func(), 64)
	a.postQueue = func(fn func()) { q <- fn }
	drain := func() {
		for {
			select {
			case fn := <-q:
				fn()
			default:
				return
			}
		}
	}

	a.selectModel(entry(t, "neutts-mini-1"))
	a.text = ""
	a.bump()
	tt.Frame()
	tt.Frame()
	drain()
	tt.Frame()

	pageBuilds := 0
	a.onPageBuild = func() { pageBuilds++ }

	large := strings.Repeat("Hello world from AudioSmith. ", 900) // >25 KB
	a.script.st.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: large})
	tt.Frame()

	// Empty-state signal updates immediately even though stats are debounced.
	if a.scriptEmptySig().Peek() {
		t.Fatal("expected empty-state signal to become false immediately for >20KB paste")
	}
	if a.script.statsTimer == nil {
		t.Fatal("expected debounced statsTimer for >20KB Studio script")
	}
	if a.script.statsFor == large {
		t.Fatal("expected scriptStats to be debounced rather than computed immediately")
	}

	time.Sleep(studioStatsDelay + 50*time.Millisecond)
	drain()
	tt.Frame()

	if a.script.statsFor != large {
		t.Fatalf("expected scriptStats to recompute after debounce delay")
	}
	if pageBuilds != 0 {
		t.Fatalf("expected 0 studioPage rebuilds during debounced stats update, got %d", pageBuilds)
	}
}
