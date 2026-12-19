package main

// Stories and Audiobook, simplified (thread #42, phase D): one 「高级」
// section at the foot of the inspector (language, the production
// settings, a stem per character; a story's M4B book with its cover and
// details; an audiobook's own pronunciations), and the project in a
// 「项目 ▾」 menu of the header, its name being the title.

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/services"
)

// lfDefaultProduction is a new page's production settings.
func lfDefaultProduction(p *lfPage) services.Production {
	if p.kind == core.ProjectStory {
		return services.DefaultStoryProduction()
	}
	return services.DefaultProduction()
}

// lfChanges names what a page's Advanced settings change from the
// recommendation (the pacing is a core choice: not counted).
func (a *app) lfChanges(p *lfPage) []string {
	d := &p.doc
	pr, def := d.Production, lfDefaultProduction(p)
	e := entryFor(d.Model)
	var out []string
	add := func(on bool, name string) {
		if on {
			out = append(out, name)
		}
	}
	add(pr.Steps != 0 && modelInfo(e.Repo).Steps, i18n.T("Voice refinement"))
	add(pr.Guidance != 0 && e.Has(catalog.CapGuidance), i18n.T("Guidance"))
	add(pr.VaryRepeats, i18n.T("Vary repeated lines"))
	_, paced := services.GapsOf(pr.Pacing)
	add(!(paced && p.kind == core.ProjectStory) && pr.LineGapMs != def.LineGapMs, i18n.T("Gap between lines"))
	add(pr.ParagraphGapMs != def.ParagraphGapMs, i18n.T("Gap between paragraphs"))
	add(pr.KeepEdges, i18n.T("Trim engine silence"))
	add(pr.Seed != 0, i18n.T("Seed"))
	add(p.kind == core.ProjectStory && pr.NoMerge, i18n.T("Merge a character's lines"))
	add(p.kind == core.ProjectStory && pr.NoLevel, i18n.T("Even out each voice"))
	add(p.kind == core.ProjectStory && pr.NoEmotionGaps, i18n.T("Pauses follow the emotion"))
	add(p.kind == core.ProjectStory && pr.NoTracks, i18n.T("Each character's part in one go"))
	add(pr.AlignWords, i18n.T("Word-level timestamps"))
	return out
}

// lfRestore brings the production settings back to the recommended ones,
// keeping the pacing.
func (a *app) lfRestore(p *lfPage) {
	pacing := p.doc.Production.Pacing
	p.doc.Production = lfDefaultProduction(p)
	p.doc.Production.Pacing = pacing
}

// lfAdvanced is a page's 「高级」 section.
func (a *app) lfAdvanced(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	d := &p.doc
	e := entryFor(d.Model)
	page := "story"
	if p.kind == core.ProjectAudiobook {
		page = "audiobook"
	}
	ui.Column().Key("lf-advanced").Style(style.Padding(px(t, sp1), 0, 0)).Children(func() {
		a.advancedSection(page, a.lfChanges(p), locked, func() { a.lfRestore(p) }, func() {
			if e.Has(catalog.CapLanguage) || e.ID == "custom" {
				ui.Field(i18n.T("Language"), func() { a.lfLanguage(d, e, locked) })
			}
			if p.kind == core.ProjectStory && d.Production.Pacing != services.PacingFixed {
				merge := !d.Production.NoMerge
				formRow("perf-merge-row", i18n.T("Merge a character's lines"), i18n.T("Consecutive lines of one character are said in one go, so the voice flows from one into the next; they are split back into lines for the player and stems (or made one by one when they cannot be)."), func() {
					ui.Switch(localPtr(&merge), "").Key("perf-merge").Label(i18n.T("Merge a character's lines")).Disabled(locked).OnChange(func() {
						a.pullPtr(&merge)
						defer a.bump()
						d.Production.NoMerge = !merge
					})
				})
				level := !d.Production.NoLevel
				formRow("perf-level-row", i18n.T("Even out each voice"), i18n.T("Brings each character's lines toward one loudness, so a voice does not jump in level from line to line; louder or softer directions keep part of their difference."), func() {
					ui.Switch(localPtr(&level), "").Key("perf-level-switch").Label(i18n.T("Even out each voice")).Disabled(locked).OnChange(func() {
						a.pullPtr(&level)
						defer a.bump()
						d.Production.NoLevel = !level
					})
				})
				emoGaps := !d.Production.NoEmotionGaps
				formRow("perf-emotion-gaps-row", i18n.T("Pauses follow the emotion"), i18n.T("Lines with an emotion change the pauses around them: excited or angry lines come quicker, hesitant or sad ones after a longer pause."), func() {
					ui.Switch(localPtr(&emoGaps), "").Key("perf-emotion-gaps").Label(i18n.T("Pauses follow the emotion")).Disabled(locked).OnChange(func() {
						a.pullPtr(&emoGaps)
						defer a.bump()
						d.Production.NoEmotionGaps = !emoGaps
					})
				})
				tracks := !d.Production.NoTracks
				formRow("perf-tracks-row", i18n.T("Each character's part in one go"), i18n.T("A character's lines with emotions are said in one synthesis per stretch of one feeling, so the voice carries on from line to line, and cut apart again with the forced aligner (%s). Narration, and a stretch that cannot be cut cleanly, are made line by line. Off: every line on its own.", modelRefID(catalog.DefaultAlign)), func() {
					ui.Switch(localPtr(&tracks), "").Key("perf-tracks").Label(i18n.T("Each character's part in one go")).Disabled(locked).OnChange(func() {
						a.pullPtr(&tracks)
						defer a.bump()
						d.Production.NoTracks = !tracks
					})
				})
			}
			a.lfProduction(p, locked)
			a.alignWordsRow(page, &d.Production.AlignWords, locked, nil)
			formRow("book-stems-row", i18n.T("A stem per character"), i18n.T("Each character's lines on the book's timeline, silent elsewhere, for mixing. As large as the book per character."), func() {
				ui.Switch(usePtr(a, &d.Stems), "").Key("book-stems").Label(i18n.T("A stem per character")).Disabled(locked)
			})
			if p.kind == core.ProjectStory {
				sectionTitle(i18n.T("As an audiobook"))
				a.lfFormat(p, locked)
				if d.Format == services.FormatM4B {
					a.lfBookCard(p, locked)
				}
				return
			}
			sectionTitle(i18n.T("Pronunciation"))
			a.lexiconCard(p, locked)
		})
	})
}

// lfProjectName is the name a page is saved under: its title, else
// "Untitled story" / "Untitled audiobook".
func lfProjectName(p *lfPage) string {
	if t := strings.TrimSpace(p.doc.Title); t != "" {
		return t
	}
	if p.kind == core.ProjectAudiobook {
		return i18n.T("Untitled audiobook")
	}
	return i18n.T("Untitled story")
}
