package main

// Behaviour tests of 0.5 F1's structure: the sidebar's places, tools,
// More and foot; the old paths' redirects; the ⌘ numbers; the top bar's
// bell; Voices' tabs and New voice; Home's composer sending to the tools.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// The app opens at Home.
func TestHomeStart(t *testing.T) {
	if p := newShellState().router.Path(); p != "/home" {
		t.Errorf("start page %s", p)
	}
	a, _, tt := newTestApp(t)
	a.navigate("/home")
	tt.Frame()
	for _, s := range []string{"What would you like to create?", "Recent", "Samples", "Nothing made yet"} {
		if !tt.HasText(s) {
			t.Errorf("Home lacks %q: %q", s, tt.Texts())
		}
	}
	// The tiles: one word each, all 9 tools on one row (no More tile).
	for _, s := range []string{"Speech", "Clone", "Design", "Stories", "Audiobook", "Dub", "Transcribe", "Isolate", "Music"} {
		if !tt.HasText(s) {
			t.Errorf("no tile %q", s)
		}
	}
	if err := tt.Click("Transcribe"); err != nil {
		t.Fatal(err)
	}
	if p := a.router.Path(); p != "/transcripts" {
		t.Errorf("tile: %s", p)
	}
	// Samples: coming soon.
	a.navigate("/home")
	a.homeUI.tab = 1
	a.bump()
	tt.Frame()
	if !tt.HasText("A story for two voices") || !tt.HasText("A meeting transcript") {
		t.Errorf("samples: %q", tt.Texts())
	}
}

// Text goes to Text to speech's script; a link and a video to Dub; an
// audio file to Speech to text; a text file to Audiobook.
func TestHomeRouting(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/home")
	tt.Frame()
	a.homeUI.text = "Welcome to the spring sale."
	a.bump()
	tt.Frame()
	if err := tt.Click("Start (↩)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p := a.router.Path(); p != "/studio" || a.text != "Welcome to the spring sale." {
		t.Fatalf("text: %s %q", p, a.text)
	}
	if a.homeUI.text != "" {
		t.Error("the composer kept the text")
	}

	dir := t.TempDir()
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if d := homeFileDest("a/Clip.MOV"); d != homeDub {
		t.Errorf("mov: %q", d)
	}
	if d := homeFileDest("x.pdf"); d != homeNone {
		t.Errorf("pdf: %q", d)
	}

	// A video: a new dub of it.
	video := write("trailer.mp4", "not really a video")
	a.navigate("/home")
	a.homeUI.file = video
	a.bump()
	tt.Frame()
	if !tt.HasText("→ Dub") {
		t.Errorf("file chip: %q", tt.Texts())
	}
	a.homeSubmit()
	tt.Frame()
	if p := a.router.Path(); p != "/dub" || a.dub == nil || a.dub.Source.Path != video {
		t.Fatalf("video: %s %+v", p, a.dub)
	}

	// An audio file: transcribed at once.
	audio := write("meeting.wav", "RIFF")
	a.navigate("/home")
	a.homeUI.file = audio
	a.homeSubmit()
	tt.Frame()
	if p := a.router.Path(); p != "/transcripts" || a.trJob == nil || a.trJob.title != "meeting.wav" {
		t.Fatalf("audio: %s %+v", p, a.trJob)
	}

	// A text file: the audiobook's manuscript.
	book := write("chapter.txt", "Chapter one.\n\nIt was a dark night.")
	a.navigate("/home")
	a.homeUI.file = book
	a.homeSubmit()
	for i := 0; i < 50 && a.lfBook.importing; i++ {
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
	if p := a.router.Path(); p != "/audiobook" || !strings.Contains(a.lfBook.doc.Script, "dark night") {
		t.Fatalf("book: %s %q", p, a.lfBook.doc.Script)
	}

	// A link: a dub of it (or why not, on the Dub page).
	a.navigate("/home")
	a.homeUI.text = "https://example.com/watch?v=1"
	a.homeSubmit()
	if p := a.router.Path(); p != "/dub" || (a.dubErr == "" && a.dub.Source.URL == "") {
		t.Errorf("link: %s %q", p, a.dubErr)
	}

	// The model's answer picks a tool.
	for in, want := range map[string]homeDest{"stories": homeStories, " Audiobook.": homeAudiobook, "studio": homeStudio, "??": homeStudio, "story": homeStories} {
		if got := parseHomeDest(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
	// Without the writing help loaded, no smart routing toggle.
	a.navigate("/home")
	tt.Frame()
	if tt.HasText("Smart routing") {
		t.Error("smart routing shows without the model loaded")
	}
}

// The old paths go where their pages are now, links too.
func TestOldRoutes(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Frame()
	for old, want := range map[string]string{
		"/gallery": "/voices/discover", "/voices": "/voices/mine", "/clone": "/voices/new/clone", "/design": "/voices/new/design",
		"/history": "/assets", "/tools": "/developers/tools",
		"/models": "/settings/models", "/engine": "/settings/engine", "/logs": "/settings/logs", "/integrations": "/developers",
		"/integrations/mcp": "/developers/mcp", "/integrations/twilio": "/integrations/twilio",
	} {
		a.settingsOpen = false
		a.navigate(old)
		tt.Frame()
		if got := a.shownPath(); got != want {
			t.Errorf("%s → %s, want %s", old, got, want)
		}
	}
	a.settingsOpen = false
	a.openURL("audiosmith://gallery")
	if p := a.router.Path(); p != "/voices/discover" {
		t.Errorf("deep link: %s", p)
	}
	a.openURL("audiosmith:///history")
	if p := a.router.Path(); p != "/assets" {
		t.Errorf("deep link: %s", p)
	}
	a.openURL("audiosmith://engine")
	if a.shownPath() != "/settings/engine" {
		t.Errorf("deep link: %s", a.shownPath())
	}
	tt.Frame()
	if !tt.HasText("Processes") || !tt.HasText("Restart engine") {
		t.Errorf("Settings → Engine: %q", tt.Texts())
	}
	a.navigate("/settings/logs")
	tt.Frame()
	if !tt.HasText("Show the logs panel") {
		t.Errorf("Settings → Logs: %q", tt.Texts())
	}
}

// ⌘1… open Home, Text to speech, Voices, Projects, Dub, Speech to text,
// Stories, Audiobook; the sidebar lists the places, the tools, More and
// the foot, and none of Models, Engine, Logs, Integrations.
func TestShortcutOrder(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Frame()
	want := []string{"/home", "/studio", "/voices", "/projects", "/dub", "/transcripts", "/stories", "/audiobook"}
	if !slices.Equal(shortcutPages, want) {
		t.Fatalf("shortcuts %v", shortcutPages)
	}
	for i, p := range want {
		tt.Key(ui.Cmd, ui.Key1+ui.Key(i))
		tt.Frame()
		if got := section(a.router.Path()); got != p {
			t.Errorf("⌘%d: %s, want %s", i+1, got, p)
		}
	}
	for _, s := range []string{"Home", "Voices", "Projects", "History", "Text to speech", "New voice", "Stories", "Audiobook", "Dub",
		"Speech to text", "Voice isolator", "Dictation", "More", "Developers", "Settings"} {
		if !tt.HasText(s) {
			t.Errorf("the window lacks %q", s)
		}
	}
	for _, s := range []string{"Models", "Engine", "Logs", "Integrations", "Workflows", "Batch", "Calls", "History", "Discover voices"} {
		if tt.HasText(s) {
			t.Errorf("the sidebar shows %q", s)
		}
	}
	// The palette has every page; the sidebar's search opens it.
	if err := tt.Click("Search everything"); err != nil {
		t.Fatal(err)
	}
	if !a.paletteOpen {
		t.Error("the search field did not open the palette")
	}
}

// "··· More" folds Workflows, Batch and Calls in the sidebar (user,
// 11-01): a click unfolds them and the item reads Collapse; Collapse
// folds them; a More page opened from elsewhere unfolds it and lights its
// own item. The rail keeps its menu.
func TestMoreFold(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Frame()
	if tt.HasText("Workflows") || tt.HasText("Collapse") {
		t.Fatalf("folded at first: %q", tt.Texts())
	}
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.moreExpanded || !tt.HasText("Workflows") || !tt.HasText("Batch") || !tt.HasText("Calls") || !tt.HasText("Collapse") || tt.HasText("Dub many videos in one go") {
		t.Fatalf("unfolded: %q", tt.Texts())
	}
	if a.router.Path() != "/studio" || a.nav != "/studio" {
		t.Errorf("More navigated: %s %s", a.router.Path(), a.nav)
	}
	if err := tt.Click("Batch"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/batch" || a.nav != "/batch" || !a.moreExpanded {
		t.Errorf("batch: %s %s %v", a.router.Path(), a.nav, a.moreExpanded)
	}
	if err := tt.Click("Collapse"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.moreExpanded || tt.HasText("Collapse") || a.router.Path() != "/batch" {
		t.Errorf("collapsed: %v %s %q", a.moreExpanded, a.router.Path(), tt.Texts())
	}
	// Opened from elsewhere: it unfolds by itself, once.
	a.navigate("/home")
	tt.Frame()
	a.navigate("/calls")
	tt.Frame()
	tt.Frame()
	if !a.moreExpanded || a.nav != "/calls" {
		t.Errorf("calls: %v %s", a.moreExpanded, a.nav)
	}
	// The rail has a menu.
	a.setRail(true)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.railMore || !tt.HasText("Dub many videos in one go") {
		t.Errorf("rail menu: %q", tt.Texts())
	}
}

// The bell counts what goes on and lists it in its popover.
func TestTasksBell(t *testing.T) {
	a, eng, tt := newTestApp(t)
	tt.Frame()
	other, _ := eng.host.sched.Submit(context.Background(), jobs.Spec{Kind: "x.batch", Lane: jobs.LaneCPU, Title: "Batch export", Owner: "project:p1"})
	eng.update(other, func(j *jobs.Job) { j.State = jobs.StateRunning; j.Progress.Fraction = 0.4 })
	tt.Frame()
	if len(a.actCards) != 1 || tt.HasText("Batch export") {
		t.Fatalf("cards %+v, shown before the bell opens: %q", a.actCards, tt.Texts())
	}
	if err := tt.Click("Tasks and notifications"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.noticesOpen || !tt.HasText("Batch export") || !tt.HasText("In progress") {
		t.Fatalf("popover: %q", tt.Texts())
	}
	if err := tt.Click("View all"); err != nil {
		t.Fatal(err)
	}
	if a.router.Path() != "/tasks" || a.noticesOpen {
		t.Errorf("view all: %s", a.router.Path())
	}
	eng.cancelled(other)
	tt.Frame()
	if len(a.actCards) != 0 {
		t.Errorf("after: %+v", a.actCards)
	}
}

// Voices is one page with two tabs; the sidebar's item opens the one
// shown last; New voice offers its two flows.
func TestVoicesTabs(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/voices/discover")
	tt.Frame()
	if !tt.HasText("Discover") || !tt.HasText("Mine") || !tt.HasText("Search Discover voices") {
		t.Fatalf("discover: %q", tt.Texts())
	}
	if slices.Contains(tt.Texts(), "Discover voices") {
		t.Error("the gallery's own title shows")
	}
	if err := tt.Click("Mine"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/voices/mine" || !tt.HasText("Search voices") {
		t.Fatalf("mine: %s %q", a.router.Path(), tt.Texts())
	}
	a.navigate("/voices/discover")
	tt.Frame()
	a.navigate("/studio")
	tt.Frame()
	if err := tt.Click("Voices"); err != nil {
		t.Fatal(err)
	}
	if a.router.Path() != "/voices/discover" {
		t.Errorf("sidebar: %s", a.router.Path())
	}
	if err := tt.Click("New voice"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/voices/new" || !tt.HasText("Quick clone") || !tt.HasText("Design a voice") {
		t.Fatalf("new voice: %q", tt.Texts())
	}
	if err := tt.Click("Clone a voice"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/voices/new/clone" || a.nav != "/voices/new" {
		t.Errorf("clone: %s %s", a.router.Path(), a.nav)
	}
}

// The composer sends on Enter (and ⌘↩); ⇧Enter makes a new line; an input
// method's Enter only chooses its candidate.
func TestHomeEnter(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.SetFocused(true)
	a.navigate("/home")
	tt.Frame()
	if err := tt.Click("What to create"); err != nil { // the box, by its placeholder
		t.Fatal(err)
	}
	tt.Type("Hello")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("world")
	tt.Frame()
	if a.router.Path() != "/home" || a.homeUI.text != "Hello\nworld" {
		t.Fatalf("shift-enter: %s %q", a.router.Path(), a.homeUI.text)
	}
	// Composing (Pinyin): Enter confirms, nothing is sent.
	tt.Compose("ni", 2)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.router.Path() != "/home" {
		t.Fatalf("enter while composing sent: %s %q", a.router.Path(), a.homeUI.text)
	}
	tt.Type("你") // the candidate chosen: committed
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.router.Path() != "/studio" || !strings.HasPrefix(a.text, "Hello\nworld") || !strings.HasSuffix(a.text, "你") {
		t.Fatalf("enter: %s %q", a.router.Path(), a.text)
	}
	// ⌘↩ sends too.
	a.navigate("/home")
	tt.Frame()
	tt.Click("What to create")
	tt.Type("Again")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if a.router.Path() != "/studio" || a.text != "Again" {
		t.Errorf("cmd-enter: %s %q", a.router.Path(), a.text)
	}
}

// Voices opens at Discover without saved voices, at Mine with some, then
// at the tab shown last.
func TestVoicesFirstTab(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Frame()
	a.voices = nil
	if p := a.voicesTabPath(); p != "discover" {
		t.Errorf("no voices: %s", p)
	}
	// ⌘3 follows the same rule as the sidebar (the Mac check, #121: it
	// opened an empty Mine on a fresh install).
	tt.Key(ui.Cmd, ui.Key3)
	tt.Frame()
	if p := a.router.Path(); p != "/voices/discover" {
		t.Errorf("⌘3 without voices: %s", p)
	}
	a.voicesTab = ""
	a.navigate("/studio")
	tt.Frame()
	a.voices = []core.Voice{{ID: "v1", Name: "Ann"}}
	if p := a.voicesTabPath(); p != "mine" {
		t.Errorf("with voices: %s", p)
	}
	a.navigate("/voices/discover")
	tt.Frame()
	if p := a.voicesTabPath(); p != "discover" {
		t.Errorf("last shown: %s", p)
	}
}
