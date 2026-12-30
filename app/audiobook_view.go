package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/text"
	"github.com/hehehai/AudioSmith/internal/text/markup"
)

// audiobookPage is /audiobook: the manuscript and its render in the main
// column, the book's settings in the inspector (beside it, or a drawer
// when the window is narrow).
func (a *app) audiobookPage() {
	p := a.lfBook
	a.syncManuscript(p)
	a.autosaveLf(p)
	a.lfToasts()
	if !a.lfEditing(p) {
		a.lfEntryPage(p) // longform_entry.go (0.5 F5)
		a.autosaveLf(p)
		return
	}
	locked := a.lfLocked(p)
	inline, shown := a.lfLayout(p)
	n := len(p.spec.Chapters)
	pageHeaderBar(a.lfEditorHead(p, i18n.N(n, "%d chapter", "%d chapters", n), func(bool) {
		a.bookHeader(p, locked, shown)
	}))
	a.lfEditorBody(p, inline, shown, func() {
		a.manuscriptToolbar(p, locked)
		a.manuscriptView(p, locked)
		a.manuscriptWarnings(p)
		a.lfRenderPanel(p)
	}, func() {
		a.lfSection(p, "setup", i18n.T("Setup"), entryFor(p.doc.Model).DisplayName(), func() { a.lfSetup(p, locked) })
		a.lfSection(p, "cast", i18n.T("Cast"), lfCount(len(bookCast(p))), func() { a.bookCastCard(p, locked) })
		if len(p.blocks) > 0 { // audiobook_dialogue_view.go
			a.lfSection(p, "dialogue", i18n.T("Dialogue passages"), lfCount(len(p.blocks)), func() { a.bookDialogueCard(p, locked) })
		}
		a.lfSection(p, "plan", i18n.T("Chapters"), lfCount(len(p.spec.Chapters)), func() { a.chapterPlan(p) })
		a.lfSection(p, "book", i18n.T("Cover & details"), "", func() { a.lfBookCard(p, locked) })
		a.lfAdvanced(p, locked) // longform_advanced.go: production, stems, pronunciations
	})
	a.lfConfirm(p)
	a.syncManuscript(p)
	a.autosaveLf(p)
}

// bookHeader is an open book's header: Import, the inspector toggle,
// and ⋯ (Save, the sample, Clear, Stories).
func (a *app) bookHeader(p *lfPage, locked, shown bool) {
	lfImportButton(p, "ab-import", i18n.T("TXT, Markdown, EPUB or DOCX, up to 64 MB, split into chapters"), locked).OnClick(func() {
		defer a.bump()
		a.importBook(p)
	})
	p.panel.toggle(a, icons.PanelRight, shown, i18n.T("Show the inspector"), i18n.T("Hide the inspector"))
	moreMenu("", func(m *ui.Menu) {
		a.lfSaveItems(m, p) // longform_entry.go
		m.Item(i18n.T("Load sample")).Disabled(locked).OnClick(func() {
			defer a.bump()
			a.loadSample(p)
		})
		m.Item(i18n.T("Clear")).Disabled(locked || !p.clearable()).OnClick(func() {
			defer a.bump()
			p.confirm, p.confirmOpen = "clear", true
		})
		m.Separator()
		m.Item(i18n.T("Go to Stories")).OnClick(func() {
			defer a.bump()
			a.navigate("/stories")
		})
		a.lfDeleteItem(m, p, locked) // longform_entry.go
	})
}

// lfLocked reports whether a page's inputs are locked: its render runs,
// or it imports.
func (a *app) lfLocked(p *lfPage) bool {
	if p.importing {
		return true
	}
	r := a.lfRenders[p.render]
	return r != nil && r.rec.State == core.RenderRunning
}

// lfToasts shows the pending toasts with Undo.
func (a *app) lfToasts() {
	c := ui.Current()
	for _, u := range a.lfUndo {
		c.ToastAction(u.msg, i18n.T("Undo"), u.undo)
	}
	a.lfUndo = nil
}

// manuscriptToolbar: Insert ▾ (pauses, voices, delivery), Reactions ▾,
// and the sample while the manuscript is empty.
func (a *app) manuscriptToolbar(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
		drop := func(ic icons.Icon, label string) ui.Element {
			if p.narrow {
				return iconButton(ic, label)
			}
			return dropButton(ic, label).Style(style.NoShrink(true))
		}
		drop(icons.AddCircle, i18n.T("Insert")).Key("mk-insert").Tooltip(i18n.T("Insert a pause, a voice switch or a delivery change")).Disabled(locked).Menu(func(m *ui.Menu) {
			m.Item(i18n.X("markup", "Pause")).OnClick(func() {
				defer a.bump()
				a.insertMarkup(p, "[pause 500ms]")
			})
			m.Item(i18n.T("Voice")).OnClick(func() {
				defer a.bump()
				a.insertVoice(p)
			})
			m.Item(i18n.T("Dialogue passage")).OnClick(func() {
				defer a.bump()
				a.insertDialogue(p) // audiobook_dialogue.go
			})
			m.Separator()
			for _, s := range []struct{ label, tag string }{
				{i18n.T("Slow"), markup.Slow}, {i18n.T("Fast"), markup.Fast},
				{i18n.T("Emphasis"), markup.Emphasis}, {i18n.T("Spell"), markup.Spell},
			} {
				m.Item(s.label).OnClick(func() {
					defer a.bump()
					a.wrapMarkup(p, "["+s.tag+"]", "[/"+s.tag+"]")
				})
			}
		})
		drop(icons.SmileCircle, i18n.T("Reactions")).Key("mk-reactions").Disabled(locked).Menu(func(m *ui.Menu) {
			for _, tag := range markup.DefaultNonVerbal {
				m.Item(nonVerbalLabel(tag) + "  [" + tag + "]").OnClick(func() {
					defer a.bump()
					a.insertMarkup(p, "["+tag+"]")
				})
			}
		})
		ui.Spacer()
		if strings.TrimSpace(p.doc.Script) == "" {
			ghostButton(i18n.T("Load sample")).Tooltip(i18n.T("A short book that shows chapters, voices, pauses and reactions")).Disabled(locked).OnClick(func() {
				defer a.bump()
				a.loadSample(p)
			})
			return
		}
		a.manuscriptStats(p)
	})
}

// manuscriptView is the editor.
func (a *app) manuscriptView(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	st := p.ed
	st.Font = editor.Font{Family: "system-ui", Size: px(t, 15)}
	st.Placeholder = i18n.T("# Chapter One\n\nOnce upon a time… [pause 500ms] the end.\n\n# Chapter Two\n\n[voice:Mara] Hello!")
	st.Label = i18n.T("Manuscript")
	st.ReadOnly = locked
	st.Theme = manuscriptTheme(t)
	st.Refresh()
	box := ui.Column().Key("ms-box").Style(style.Grow(1), style.MinHeight(px(t, 140)), style.Radius(px(t, radiusCard)), style.BorderWidth(1), style.BorderColor(tok(t).Line), style.Background(editor.DefaultTheme(t).Background), style.Padding(px(t, sp2), px(t, sp1))).OnFileDrop(func(files []string) {
		if len(files) > 0 && !locked {
			a.importBookFrom(p, files[0])
		}
	})
	box.Children(func() {
		if p.importing {
			ui.Row().Style(style.Gap(px(t, 6)), style.Padding(px(t, 6)), style.Align(style.Center)).Children(func() {
				ui.Spinner()
				caption(i18n.T("Importing…"))
			})
		}
		a.manuscriptDeco(p) // audiobook_dialogue_editor.go
		var view ui.Element
		st.OnInput = func(ev editor.InputEvent) bool {
			if ev.Kind == editor.InputCommand {
				if ctx := a.uiCtx; ctx != nil {
					ctx.Post(func() {
						if view != (ui.Element{}) {
							view.Relayout()
						}
						if p.ed != nil && p.ed.Buffer.Version() != p.edVersion {
							a.syncManuscript(p)
							a.autosaveLf(p)
							a.bumpLater()
						}
					})
				}
			}
			return false
		}
		view = editor.View(st).Key("ms").Style(style.Grow(1), style.MinHeight(0))
		first := true
		ui.Watch(st.Version, func(_, _ uint64) {
			if first {
				first = false
				return
			}
			a.syncManuscript(p)
			a.autosaveLf(p)
			a.bumpLater()
		})
	})
}

// manuscriptTheme colours the manuscript like the Studio's script
// (scriptTheme), with chapter headings in the text colour, semibold.
func manuscriptTheme(t *ui.Theme) *editor.Theme {
	th := scriptTheme(t)
	th.Tokens[editor.TokenHeading].Color = tok(t).Text
	th.Tokens[editor.TokenHeading].Bold = true
	// Dialogue passages (audiobook_dialogue_editor.go).
	th.Tokens[tokenMarker] = editor.TokenStyle{Color: tok(t).AccentInk, Bold: true}
	th.Tokens[tokenDirection] = editor.TokenStyle{Color: tok(t).Text3, Italic: true}
	for i, col := range speakerColors(t) {
		th.Tokens[speakerKinds[i]] = editor.TokenStyle{Color: col, Bold: true}
	}
	return th
}

// manuscriptStats: chapters · words · estimated runtime.
func (a *app) manuscriptStats(p *lfPage) {
	st := p.stats
	parts := []string{i18n.N(max(st.Chapters, 1), "%d chapter", "%d chapters", max(st.Chapters, 1))}
	if st.Words > 0 {
		parts = append(parts, i18n.N(st.Words, "%d word", "%d words", st.Words))
	}
	if st.Chars > 0 {
		parts = append(parts, i18n.N(st.Chars, "%d character", "%d characters", st.Chars))
	}
	if n := len(p.blocks); n > 0 {
		parts = append(parts, i18n.N(n, "%d dialogue passage", "%d dialogue passages", n))
	}
	parts = append(parts, i18n.T("%s est. runtime", clockRuntime(st.Seconds)))
	s := strings.Join(parts, " · ")
	caption(s).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1)).Tooltip(s)
}

// clockRuntime is M:SS, or H:MM from an hour.
func clockRuntime(seconds float64) string {
	s := int(seconds + 0.5)
	if s >= 3600 {
		return strconv.Itoa(s/3600) + ":" + twoDigits(s/60%60)
	}
	return strconv.Itoa(s/60) + ":" + twoDigits(s%60)
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// manuscriptWarnings is "Before you create": unknown voices, empty
// chapters, tags read aloud. Dismissed until the next edit.
func (a *app) manuscriptWarnings(p *lfPage) {
	c := ui.Current()
	t := curTheme(c)
	var warn []services.Problem
	for _, pr := range p.problems {
		switch pr.Code {
		case services.ProblemUnknownVoice, services.ProblemEmptyChapter, services.ProblemUnknownTag, services.ProblemMissingVoice,
			services.ProblemDialogueUnclosed, services.ProblemDialogueNested, services.ProblemDialogueStrayClose, services.ProblemDialogueEmpty,
			services.ProblemDialogueUnknown:
			warn = append(warn, pr)
		}
	}
	if len(warn) == 0 || p.dismissed == p.fp || a.lfLocked(p) {
		return
	}
	k := tok(t)
	card().Style(style.Padding(px(t, sp2), px(t, sp3)), style.Gap(px(t, 2)), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			iconMark(icons.DangerTriangle, style.Palette.Warning, "")
			ui.Text(i18n.T("Before you create")).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
			iconButton(icons.Close, i18n.T("Dismiss")).OnClick(func() {
				defer a.bump()
				p.dismissed = p.fp
			})
		})
		ui.ScrollView().Key("ab-warn-list").Style(style.MaxHeight(px(t, 96))).Children(func() {
			ui.Column().Style(style.Gap(0), style.Padding(0, 0, 0, px(t, 22))).Children(func() {
				for i, pr := range warn {
					msg := problemText(pr)
					if pr.Span.End > pr.Span.Start {
						start, end := pr.Span.Start, pr.Span.End
						b := ui.ButtonBase().Key("w-"+strconv.Itoa(i)).Label(msg).Tooltip(i18n.T("Show in the manuscript")).Style(style.Padding(px(t, 2), px(t, 6)), style.Radius(px(t, radiusTag)))
						b.Style(style.Hover(style.Background(k.Hover)))
						b.Children(func() {
							caption(msg).Style(style.Grow(1), style.MinWidth(0))
						}).OnClick(func() {
							defer a.bump()
							p.ed.Select(start, end)
						})
						continue
					}
					caption(msg).Style(style.Padding(px(t, 2), px(t, 6)))
				}
			})
		})
	})
}

// bookCastCard maps every [voice:NAME] of the manuscript to a voice.
func (a *app) bookCastCard(p *lfPage, locked bool) {
	names := bookCast(p)
	if len(names) == 0 {
		caption(i18n.T("Add [voice:NAME] tags to the manuscript to cast more voices; the narrator reads the rest."))
		return
	}
	if p.doc.VoiceCast == nil {
		p.doc.VoiceCast = map[string]string{}
	}
	e := entryFor(p.doc.Model)
	inPassage := services.DialogueNames(p.doc.Script)
	for _, n := range names {
		ref := p.doc.VoiceCast[n]
		label, none := n, i18n.T("Narrator voice")
		if slices.Contains(inPassage, n) { // a speaker of a dialogue passage
			label, none = n+" · "+i18n.X("cast mark", "dialogue"), i18n.T("Its own voice, given at generation")
		}
		ui.Field(label, func() {
			a.lfVoiceSelect("ab-cast-"+n, &ref, e, none, locked)
		})
		if ref != p.doc.VoiceCast[n] {
			p.doc.VoiceCast[n] = ref
		}
	}
}

// chapterPlan lists the chapters as they will render (title · characters)
// with an audition each.
func (a *app) chapterPlan(p *lfPage) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	if len(p.spec.Chapters) == 0 {
		caption(i18n.T("Write or import a manuscript to see its chapters."))
		return
	}
	ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
		caption(i18n.T("Preview a chapter")).Style(style.Grow(1), style.MinWidth(0))
		infoTip(i18n.T("Listen to one chapter with every setting before making the whole book; it warms the cache."))
	})
	ui.ScrollView().Key("plan").Style(style.MaxHeight(px(t, 260))).Children(func() {
		ui.Column().Style(style.Gap(px(t, 2))).Children(func() {
			for i, ch := range p.spec.Chapters {
				title := ch.Title
				if title == "" {
					title = i18n.T("Chapter %d", i+1)
				}
				chars := 0
				for _, l := range ch.Lines {
					for _, s := range l.Spans {
						chars += text.RuneLen(s.Text)
					}
				}
				what := "chapter:" + strconv.Itoa(i)
				ui.Row().Key("plan-"+strconv.Itoa(i)).Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						truncText(title)
						ui.Text(i18n.N(chars, "%d character", "%d characters", chars)).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
					})
					a.auditionButton(p, what, i18n.T("Preview chapter: %s", title))
				})
			}
		})
	})
}

// auditionButton renders, plays or stops an audition: headphones to
// render one, then play / pause.
func (a *app) auditionButton(p *lfPage, what, label string) {
	c := ui.Current()
	t := curTheme(c)
	st, r := a.auditionState(p, what)
	switch st {
	case "running":
		ui.Box().Style(style.Width(iconSide(t)), style.Height(iconSide(t)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			ui.Spinner().Label(i18n.T("Rendering the preview…"))
		})
	case "done":
		playToggle(a.pl.Playing("audition:"+r.rec.ID), label, label).OnClick(func() {
			defer a.bump()
			a.playAudition(r)
		})
	default:
		iconButton(icons.HeadphonesRound, label).Disabled(a.engState != engineReady).OnClick(func() {
			defer a.bump()
			a.startLf(p, what)
		})
	}
}

// lexiconCard is the book's pronunciations: word → say it as.
func (a *app) lexiconCard(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	dups := services.DuplicateWords(p.doc.Lexicon)
	remove := -1
	for i := range p.doc.Lexicon {
		e := &p.doc.Lexicon[i]
		ui.Row().Key("lex-"+strconv.Itoa(i)).Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
			uiTextInput(usePtr(a, &e.Word)).Placeholder(i18n.T("Word")).Key("w").Label(i18n.T("Word")).Style(style.Grow(1), style.MinWidth(0)).Disabled(locked)
			iconMark(icons.AltArrowRight, tok(t).Text3, "")
			uiTextInput(usePtr(a, &e.Say)).Placeholder(i18n.T("Say it as…")).Key("s").Label(i18n.T("Say it as…")).Style(style.Grow(1), style.MinWidth(0)).Disabled(locked)
			iconButton(icons.Close, i18n.T("Remove")).Disabled(locked).OnClick(func() {
				defer a.bump()
				remove = i
			})
		})
	}
	if remove >= 0 {
		p.doc.Lexicon = append(p.doc.Lexicon[:remove:remove], p.doc.Lexicon[remove+1:]...)
	}
	if len(dups) > 0 {
		ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
			iconMark(icons.DangerCircle, style.Palette.Danger, "")
			caption(i18n.T("Keep one pronunciation per word: %s", strings.Join(dups, ", "))).Style(style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
		})
	}
	ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
		ghostIconButton(icons.AddCircle, i18n.T("Add word")).Label(i18n.T("Add word")).Disabled(locked).OnClick(func() {
			defer a.bump()
			p.doc.Lexicon = append(p.doc.Lexicon, services.LexiconEntry{})
		})
		infoTip(i18n.T("Words of this book and how to say them, on top of Settings → Studio → Pronunciation."))
	})
}
