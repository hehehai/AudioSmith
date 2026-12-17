package main

// Keeping built-in welcome lines and untouched sample texts in step with
// the active UI language when applyLocale switches it, or when a saved
// draft or sample project opens under a different locale. Any text the
// user edited is left untouched.

import (
	"maps"
	"slices"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/services"
)

// sampleStoryLineSpec is one line of the built-in Stories sample.
type sampleStoryLineSpec struct {
	chapter bool
	text    string
}

// sampleStoryTexts returns the built-in Stories sample title and lines in tag.
func sampleStoryTexts(tag string) (string, []sampleStoryLineSpec) {
	return i18n.TIn(tag, "The Night Ferry"), []sampleStoryLineSpec{
		{chapter: true, text: i18n.TIn(tag, "The Night Ferry")},
		{text: i18n.TIn(tag, "The last ferry left the harbour at eleven. [pause 500ms] Fog had settled on the water like wool.")},
		{text: i18n.TIn(tag, "Is this the boat to Harrow Point?")},
		{text: "[slow]" + i18n.TIn(tag, "It is the only boat,") + "[/slow] " + i18n.TIn(tag, "the ferryman said. [laughter] Sit anywhere you like.")},
		{text: i18n.TIn(tag, "She chose the bench by the lantern, and watched the lights of the town go out one by one.")},
		{chapter: true, text: i18n.TIn(tag, "Harrow Point")},
		{text: i18n.TIn(tag, "By morning the fog had lifted. [pause 1s] The island was smaller than the map promised.")},
		{text: "[fast]" + i18n.TIn(tag, "We're here already?") + "[/fast] [sigh] " + i18n.TIn(tag, "I slept the whole way.")},
		{text: i18n.TIn(tag, "Everyone does. The crossing is [emphasis]longer[/emphasis] than it looks. Mind the sign: it says [spell]NO[/spell] swimming.")},
	}
}

// sampleManuscriptIn returns the built-in Audiobook sample manuscript in tag.
func sampleManuscriptIn(tag string) string {
	return i18n.TIn(tag, "# The Night Ferry") + "\n\n" +
		i18n.TIn(tag, "The last ferry left the harbour at eleven. [pause 500ms] Fog had settled on the water like wool.") + "\n\n" +
		"[voice:Ines]" + i18n.TIn(tag, "Is this the boat to Harrow Point?") + "\n\n" +
		"[voice:Tomas][slow]" + i18n.TIn(tag, "It is the only boat,") + "[/slow] " + i18n.TIn(tag, "the ferryman said. [laughter] Sit anywhere you like.") + "\n\n" +
		"[voice:default]" + i18n.TIn(tag, "She chose the bench by the lantern, and watched the lights of the town go out one by one.") + "\n\n" +
		i18n.TIn(tag, "# Harrow Point") + "\n\n" +
		i18n.TIn(tag, "By morning the fog had lifted. [pause 1s] The island was smaller than the map promised.") + "\n\n" +
		"[voice:Ines][fast]" + i18n.TIn(tag, "We're here already?") + "[/fast] [sigh] " + i18n.TIn(tag, "I slept the whole way.") + "\n\n" +
		"[voice:Tomas]" + i18n.TIn(tag, "Everyone does. The crossing is [emphasis]longer[/emphasis] than it looks. Mind the sign: it says [spell]NO[/spell] swimming.")
}

func matchesAnyLocale(s string, in func(tag string) string) bool {
	if s == "" {
		return false
	}
	for _, tag := range i18n.Supported() {
		if s == in(tag) {
			return true
		}
	}
	return false
}

func localeBaseLang(tag string) string {
	switch l := catalog.BaseLanguage(tag); l {
	case "zh", "ja", "es", "en":
		return l
	default:
		return "en"
	}
}

// syncLocaleSamples updates untouched built-in welcome lines and sample
// texts across pages after a UI language switch.
func (a *app) syncLocaleSamples() {
	a.syncStudioSampleLocale()
	a.syncLongformSampleLocale(a.lfStories)
	a.syncLongformSampleLocale(a.lfBook)
	a.syncDesignSampleLocale()
	a.syncMusicSampleLocale()
	a.syncCallsSampleLocale()
	a.syncToolsSampleLocale()
	a.projects.dirty = true
}

// defaultStudioVoiceFor returns the model's default built-in voice for tag.
func defaultStudioVoiceFor(e catalog.Entry, tag string) string {
	pr, _ := catalog.PresetFor(e.ID)
	ids := e.VoiceIDsIn(tag)
	if v := pr.VoiceFor(tag); v != "" && slices.Contains(ids, v) {
		return v
	}
	if len(ids) > 0 {
		return ids[0]
	}
	return ""
}

// syncStudioSampleLocale updates Studio's default built-in voice (if
// untouched) and any untouched welcome line or example chip text.
func (a *app) syncStudioSampleLocale() {
	if a.script.st != nil {
		a.syncScript()
	}
	if a.studioAuto {
		a.autoStudioModel()
	}
	if a.studioVoice == "" && a.refAudio == "" {
		e := a.preset()
		if next := defaultStudioVoiceFor(e, i18n.Locale()); next != "" && a.voice != next {
			if a.voice == "" || slices.ContainsFunc(i18n.Supported(), func(tag string) bool {
				return defaultStudioVoiceFor(e, tag) == a.voice
			}) {
				a.voice = next
			}
		}
	}
	if matchesAnyLocale(a.text, func(tag string) string {
		return i18n.TIn(tag, "Welcome to AudioSmith. This voice was made on your Mac, and nothing left it.")
	}) {
		if next := i18n.T("Welcome to AudioSmith. This voice was made on your Mac, and nothing left it."); a.text != next {
			a.text = next
			if a.script.st != nil {
				a.script.set(a.text)
			}
		}
		return
	}
	if a.text == "" {
		return
	}
	target := localeBaseLang(i18n.Locale())
	for _, ex := range studioExamples() {
		matched := false
		for _, txt := range ex.text {
			if a.text == txt {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		next := ex.text[target]
		if next == "" {
			next = ex.text["en"]
		}
		if next != "" && a.text != next {
			a.text = next
			if a.script.st != nil {
				a.script.set(a.text)
			}
		}
		return
	}
}

func storyMatchesSample(d *services.LongformDoc, tag string) bool {
	title, lines := sampleStoryTexts(tag)
	if d.Title != title || len(d.Lines) != len(lines) {
		return false
	}
	for i, want := range lines {
		if d.Lines[i].Chapter != want.chapter || d.Lines[i].Text != want.text {
			return false
		}
	}
	return true
}

// syncLongformSampleLocale switches an untouched Stories or Audiobook
// built-in sample document to the active UI language.
func (a *app) syncLongformSampleLocale(p *lfPage) {
	if p == nil || a.lfLocked(p) {
		return
	}
	curTag := i18n.Locale()
	switch p.kind {
	case core.ProjectStory:
		matchedTag := ""
		for _, tag := range i18n.Supported() {
			if storyMatchesSample(&p.doc, tag) {
				matchedTag = tag
				break
			}
		}
		if matchedTag == "" || matchedTag == curTag {
			return
		}
		wasClean := p.project != "" && !p.unsaved()
		title, lines := sampleStoryTexts(curTag)
		p.doc.Title = title
		for i, want := range lines {
			p.doc.Lines[i].Text = want.text
		}
		p.fp = ""
		p.lfc.compiled, p.lfc.deferring = false, false
		if wasClean {
			p.saveName = p.doc.Title
			p.savedJSON = docJSON(&p.doc)
		}
	case core.ProjectAudiobook:
		if p.ed != nil {
			a.syncManuscript(p)
		}
		matchedTag := ""
		for _, tag := range i18n.Supported() {
			if p.doc.Script == sampleManuscriptIn(tag) &&
				(p.doc.Title == "" || p.doc.Title == i18n.TIn(tag, "The Night Ferry")) {
				matchedTag = tag
				break
			}
		}
		if matchedTag == "" || matchedTag == curTag {
			return
		}
		wasClean := p.project != "" && !p.unsaved()
		p.doc.Script = sampleManuscriptIn(curTag)
		if p.doc.Title != "" {
			p.doc.Title = i18n.TIn(curTag, "The Night Ferry")
		}
		if p.ed != nil {
			p.ed.Buffer.Reset(p.doc.Script)
			p.edSynced, p.edVersion = p.doc.Script, p.ed.Buffer.Version()
		}
		p.scriptRev++
		p.fp = ""
		p.lfc.compiled, p.lfc.deferring = false, false
		if wasClean {
			p.saveName = p.doc.Title
			p.savedJSON = docJSON(&p.doc)
		}
	}
}

// syncDesignSampleLocale updates Voice Design's default preview script
// unless the user edited it or selected a single-language design model.
func (a *app) syncDesignSampleLocale() {
	d := &a.design
	if e, ok := voiceCatalog().ByLabel(d.model); ok && soleLanguage(e) != "" {
		return
	}
	if matchesAnyLocale(d.script, func(tag string) string {
		return i18n.TIn(tag, "Hello! This is the voice you designed. How does it sound?")
	}) || slices.Contains(slices.Collect(maps.Values(designLines)), d.script) {
		d.script = i18n.T("Hello! This is the voice you designed. How does it sound?")
	}
}

// syncMusicSampleLocale updates an untouched Music example prompt/lyrics
// when no explicit music language is pinned.
func (a *app) syncMusicSampleLocale() {
	if a.musicPrompt == "" || a.musicLang != "" {
		return
	}
	target := localeBaseLang(i18n.Locale())
	for _, ex := range musicExamples() {
		for lang, p := range ex.prompt {
			if a.musicPrompt != p {
				continue
			}
			if a.musicLyrics != "" && a.musicLyrics != ex.lyrics[lang] {
				return
			}
			if next := ex.prompt[target]; next != "" {
				a.musicPrompt = next
			}
			if a.musicLyrics != "" {
				if ly := ex.lyrics[target]; ly != "" {
					a.musicLyrics = ly
				}
			}
			return
		}
	}
}

// syncCallsSampleLocale updates Calls' untouched default disclosure,
// example brief and max-minutes label.
func (a *app) syncCallsSampleLocale() {
	f := &a.callForm
	if f.disclose && !f.edited {
		f.disclosure, _ = a.formDisclosure()
	}
	switch {
	case matchesAnyLocale(f.brief, func(tag string) string {
		return i18n.TIn(tag, "Book a table for two this Friday at 7 pm under the name Sam. If 7 is taken, anything between 6 and 8 is fine. Ask whether they have outdoor seating.")
	}):
		f.brief = i18n.T("Book a table for two this Friday at 7 pm under the name Sam. If 7 is taken, anything between 6 and 8 is fine. Ask whether they have outdoor seating.")
	case matchesAnyLocale(f.brief, func(tag string) string {
		return i18n.TIn(tag, "I have an appointment on Tuesday at 10 am under the name Sam. Ask to move it to Thursday morning or Friday afternoon, and confirm the new time.")
	}):
		f.brief = i18n.T("I have an appointment on Tuesday at 10 am under the name Sam. Ask to move it to Thursday morning or Friday afternoon, and confirm the new time.")
	case matchesAnyLocale(f.brief, func(tag string) string {
		return i18n.TIn(tag, "Ask what their opening hours are this weekend and whether they are open on the public holiday on Monday.")
	}):
		f.brief = i18n.T("Ask what their opening hours are this weekend and whether they are open on the public holiday on Monday.")
	}
	if f.minutes != "" {
		for _, n := range callMinutes {
			if slices.ContainsFunc(i18n.Supported(), func(tag string) bool {
				return f.minutes == i18n.NIn(tag, n, "%d min", "%d min", n)
			}) {
				f.minutes = minutesLabel(n)
				break
			}
		}
	}
}

// syncToolsSampleLocale updates Tools' untouched A/B comparison sentence.
func (a *app) syncToolsSampleLocale() {
	if matchesAnyLocale(a.ab.text, func(tag string) string {
		return i18n.TIn(tag, "The quick brown fox jumps over the lazy dog.")
	}) {
		a.ab.text = i18n.T("The quick brown fox jumps over the lazy dog.")
	}
}
