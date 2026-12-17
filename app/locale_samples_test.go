package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

func setAppLocale(a *app, tag string) {
	a.prefs.General.Language = tag
	a.applyLocale()
}

func TestLocaleSamplesStudio(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	a, _, _ := newTestApp(t)
	setAppLocale(a, "zh-Hans")

	// Untouched welcome line follows zh-Hans -> ja -> es -> en.
	a.text = i18n.T("Welcome to AudioSmith. This voice was made on your Mac, and nothing left it.")
	a.script.set(a.text)
	for _, tag := range []string{"ja", "es", "en", "zh-Hans"} {
		setAppLocale(a, tag)
		want := i18n.TIn(tag, "Welcome to AudioSmith. This voice was made on your Mac, and nothing left it.")
		if a.text != want {
			t.Fatalf("locale %s: welcome a.text = %q, want %q", tag, a.text, want)
		}
		if got := a.script.st.Buffer.String(); got != want {
			t.Fatalf("locale %s: editor buffer = %q, want %q", tag, got, want)
		}
	}

	// Untouched example chip text and exampleLang follow locale when voice was not customised.
	a.studioVoice, a.refAudio = "", ""
	setAppLocale(a, "zh-Hans")
	ex := studioExamples()[0]
	a.fillExample(ex)
	a.syncScript()
	if a.text != ex.text["zh"] {
		t.Fatalf("zh example = %q, want %q", a.text, ex.text["zh"])
	}
	for _, tc := range []struct {
		tag  string
		lang string
	}{
		{"ja", "ja"},
		{"es", "es"},
		{"en", "en"},
	} {
		setAppLocale(a, tc.tag)
		if a.text != ex.text[tc.lang] {
			t.Fatalf("locale %s: example text = %q, want %q", tc.tag, a.text, ex.text[tc.lang])
		}
		if got := a.script.st.Buffer.String(); got != ex.text[tc.lang] {
			t.Fatalf("locale %s: example buffer = %q, want %q", tc.tag, got, ex.text[tc.lang])
		}
		if got := a.exampleLang(); got != tc.lang {
			t.Fatalf("locale %s: exampleLang = %q, want %q", tc.tag, got, tc.lang)
		}
	}

	// User-edited text is never overwritten.
	custom := "这是我自己写的台词，不要覆盖。"
	a.text = custom
	a.script.set(custom)
	setAppLocale(a, "ja")
	if a.text != custom || a.script.st.Buffer.String() != custom {
		t.Fatalf("user-edited studio text overwritten: a.text=%q buf=%q", a.text, a.script.st.Buffer.String())
	}
}

func TestLocaleSamplesStoriesAndAudiobook(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	a, _, _ := newTestApp(t)
	setAppLocale(a, "zh-Hans")

	// Load built-in Stories and Audiobook samples in zh-Hans.
	a.loadSampleStory(a.lfStories)
	a.loadSample(a.lfBook)
	if a.lfStories.doc.Title != "夜航渡轮" {
		t.Fatalf("initial story title = %q", a.lfStories.doc.Title)
	}
	if a.lfBook.doc.Title != "夜航渡轮" || !strings.Contains(a.lfBook.doc.Script, "最后一班渡轮十一点离港") {
		t.Fatalf("initial book = %q %q", a.lfBook.doc.Title, a.lfBook.doc.Script)
	}

	wantTitles := map[string]string{
		"ja": "夜の渡し船",
		"es": "El ferri nocturno",
		"en": "The Night Ferry",
	}
	for _, tag := range []string{"ja", "es", "en"} {
		setAppLocale(a, tag)
		wantTitle, wantLines := sampleStoryTexts(tag)
		if a.lfStories.doc.Title != wantTitles[tag] || a.lfStories.doc.Title != wantTitle {
			t.Fatalf("locale %s: story title = %q, want %q", tag, a.lfStories.doc.Title, wantTitles[tag])
		}
		for i, want := range wantLines {
			if a.lfStories.doc.Lines[i].Text != want.text {
				t.Fatalf("locale %s: story line %d = %q, want %q", tag, i, a.lfStories.doc.Lines[i].Text, want.text)
			}
		}
		wantScript := sampleManuscriptIn(tag)
		if a.lfBook.doc.Title != wantTitles[tag] {
			t.Fatalf("locale %s: book title = %q, want %q", tag, a.lfBook.doc.Title, wantTitles[tag])
		}
		if a.lfBook.doc.Script != wantScript || a.lfBook.ed.Buffer.String() != wantScript {
			t.Fatalf("locale %s: book script mismatch", tag)
		}
	}

	// Opening a saved untouched zh-Hans sample under ja converts it and stays clean.
	setAppLocale(a, "zh-Hans")
	if !a.lfCreate(a.lfStories, func() { a.loadSampleStory(a.lfStories) }) {
		t.Fatal("lfCreate failed")
	}
	projID := a.lfStories.project
	if projID == "" {
		t.Fatal("expected saved story project id")
	}
	a.lfClose(a.lfStories)
	setAppLocale(a, "ja")
	a.openLfProject(projID)
	if a.lfStories.doc.Title != "夜の渡し船" {
		t.Fatalf("reopened saved sample title = %q, want 夜の渡し船", a.lfStories.doc.Title)
	}
	if a.lfStories.unsaved() {
		t.Fatal("reopened untouched sample should not be marked unsaved")
	}

	// Editing a single character prevents overwriting on locale switch.
	setAppLocale(a, "zh-Hans")
	a.loadSampleStory(a.lfStories)
	a.lfStories.doc.Lines[1].Text += "。"
	editedStoryLine := a.lfStories.doc.Lines[1].Text
	a.loadSample(a.lfBook)
	a.setManuscript(a.lfBook, a.lfBook.doc.Script+"\n尾声")
	editedBook := a.lfBook.doc.Script

	setAppLocale(a, "ja")
	if a.lfStories.doc.Title != "夜航渡轮" || a.lfStories.doc.Lines[1].Text != editedStoryLine {
		t.Fatalf("edited story was overwritten: title=%q line=%q", a.lfStories.doc.Title, a.lfStories.doc.Lines[1].Text)
	}
	if a.lfBook.doc.Script != editedBook {
		t.Fatalf("edited audiobook was overwritten")
	}
}

func TestLocaleSamplesDesignMusicCallsTools(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	a, _, _ := newTestApp(t)
	setAppLocale(a, "zh-Hans")

	// Design default script.
	a.design.reset()
	// Music example prompt + lyrics.
	pop := musicExamples()[1]
	a.musicLang = ""
	a.musicPrompt = pop.prompt["zh"]
	a.musicLyrics = pop.lyrics["zh"]
	// Calls default disclosure, example brief, and minutes label.
	a.callForm.disclose = true
	a.callForm.edited = false
	a.callForm.disclosure, _ = a.formDisclosure()
	a.callForm.brief = callExamples()[0].brief
	a.callForm.minutes = minutesLabel(5)
	// Tools A/B default sentence.
	a.ab.text = i18n.T("The quick brown fox jumps over the lazy dog.")

	for _, tc := range []struct {
		tag  string
		lang string
	}{
		{"ja", "ja"},
		{"es", "es"},
		{"en", "en"},
	} {
		setAppLocale(a, tc.tag)

		wantDesign := i18n.TIn(tc.tag, "Hello! This is the voice you designed. How does it sound?")
		if a.design.script != wantDesign {
			t.Fatalf("locale %s: design.script = %q, want %q", tc.tag, a.design.script, wantDesign)
		}
		if a.musicPrompt != pop.prompt[tc.lang] || a.musicLyrics != pop.lyrics[tc.lang] {
			t.Fatalf("locale %s: music prompt/lyrics did not sync", tc.tag)
		}
		wantDisc, _ := a.formDisclosure()
		if a.callForm.disclosure != wantDisc {
			t.Fatalf("locale %s: call disclosure = %q, want %q", tc.tag, a.callForm.disclosure, wantDisc)
		}
		if !strings.Contains(a.callForm.disclosure, strings.Split(i18n.TIn(tc.tag, "Hi, this is an AI assistant calling on behalf of {name}."), "{name}")[0]) {
			t.Fatalf("locale %s: call disclosure %q not localized", tc.tag, a.callForm.disclosure)
		}
		if a.callForm.brief != callExamples()[0].brief {
			t.Fatalf("locale %s: call brief = %q, want %q", tc.tag, a.callForm.brief, callExamples()[0].brief)
		}
		if a.callForm.minutes != minutesLabel(5) {
			t.Fatalf("locale %s: call minutes = %q, want %q", tc.tag, a.callForm.minutes, minutesLabel(5))
		}
		wantAB := i18n.TIn(tc.tag, "The quick brown fox jumps over the lazy dog.")
		if a.ab.text != wantAB {
			t.Fatalf("locale %s: ab.text = %q, want %q", tc.tag, a.ab.text, wantAB)
		}
	}

	// Single-language design model (Irodori-TTS) keeps its Japanese preview line.
	if e, ok := catalog.Builtin().ByID("irodori-tts-500m-bf16"); ok {
		a.design.reset()
		a.design.useModel(e)
		jaLine := a.design.script
		setAppLocale(a, "en")
		if a.design.script != jaLine {
			t.Fatalf("single-language design model line changed: %q -> %q", jaLine, a.design.script)
		}
		a.design.model = ""
	}

	// User-edited values stay untouched across locale switches.
	a.design.script = "My custom audition line."
	a.musicPrompt = "Custom ambient synth"
	a.callForm.edited = true
	a.callForm.disclosure = "Custom disclosure."
	a.callForm.brief = "Custom brief."
	a.ab.text = "Custom AB text."
	setAppLocale(a, "ja")
	if a.design.script != "My custom audition line." ||
		a.musicPrompt != "Custom ambient synth" ||
		a.callForm.disclosure != "Custom disclosure." ||
		a.callForm.brief != "Custom brief." ||
		a.ab.text != "Custom AB text." {
		t.Fatalf("user-edited fields were overwritten on locale switch")
	}
}

func TestLocaleSamplesStorageReport(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	a, _, _ := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 2000)

	// Scan storage under zh-Hans.
	setAppLocale(a, "zh-Hans")
	a.tokenLoaded, a.tokenSrc = true, hub.TokenNone
	a.proxyLoaded, a.proxyDesc = true, ""
	a.navigate("/settings/storage")
	tt.Frame()
	tt.Frame()
	if a.stReport == nil {
		t.Fatal("expected storage report")
	}
	reportPtr := a.stReport
	if !tt.HasText("生成结果") || !tt.HasText("音色库") {
		t.Fatalf("expected zh-Hans storage categories, got %q", tt.Texts())
	}

	// Switch to ja, es, en without rescanning and verify cached report renders translated labels.
	for _, tc := range []struct {
		tag   string
		takes string
		voice string
		tools string
	}{
		{"ja", i18n.TIn("ja", "Takes"), i18n.TIn("ja", "Voices"), i18n.TIn("ja", "Tools (ffmpeg, yt-dlp)")},
		{"es", i18n.TIn("es", "Takes"), i18n.TIn("es", "Voices"), i18n.TIn("es", "Tools (ffmpeg, yt-dlp)")},
		{"en", "Takes", "Voices", "Tools (ffmpeg, yt-dlp)"},
	} {
		setAppLocale(a, tc.tag)
		a.bump()
		tt.Frame()
		if a.stReport != reportPtr {
			t.Fatalf("locale %s: expected same cached storageReport", tc.tag)
		}
		if tt.HasText("生成结果") || tt.HasText("音色库") {
			t.Fatalf("locale %s: stale zh-Hans storage labels still shown: %q", tc.tag, tt.Texts())
		}
		if !tt.HasText(tc.takes) || !tt.HasText(tc.voice) || !tt.HasText(tc.tools) {
			t.Fatalf("locale %s: missing translated storage labels (%q, %q, %q) in %q", tc.tag, tc.takes, tc.voice, tc.tools, tt.Texts())
		}
		if got, want := a.currentTokenInfo(), i18n.TIn(tc.tag, "No token: gated models cannot download."); got != want {
			t.Fatalf("locale %s: currentTokenInfo = %q, want %q", tc.tag, got, want)
		}
		if got, want := a.currentProxyInfo(), i18n.TIn(tc.tag, "Downloads connect directly."); got != want {
			t.Fatalf("locale %s: currentProxyInfo = %q, want %q", tc.tag, got, want)
		}
	}
}
