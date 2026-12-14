package main

// The Dub page (/dub): the steps in its header (dub_steps.go: Source → Transcribe → Translate → Cast
// → Generate → Export) whose step shows its panel on the left, and the
// workspace on the right: banners (an interrupted run, errors with their
// fix, review checkpoints, stage warnings), the video preview, the
// transport row (dub_transport.go: the player, the timeline's tools and
// the step's action), the timeline lane, and the transcript editor. The
// header's status says what runs (dub_status.go); there is no footer
// (thread #134).

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

var (
	dubIcon   = icons.VideoFramePlayHorizontal
	batchIcon = icons.LayersMinimalistic
)

// dubTargetLangs are the languages the pickers offer first (any BCP-47
// code can be typed too).
var dubTargetLangs = []string{"es", "es-MX", "fr", "fr-CA", "de", "it", "pt", "pt-BR", "zh-Hans", "zh-Hant", "yue", "ja", "ko",
	"en", "en-GB", "ru", "uk", "pl", "nl", "sv", "da", "nb", "fi", "cs", "el", "tr", "ar", "he", "fa", "hi", "bn", "ur", "ta", "te",
	"id", "ms", "vi", "th", "fil", "sw", "ro", "hu"}

// dubLanguageOptions keeps a project's custom tag alongside the shared
// choices. An optional first row (automatic or default) has the empty ID.
func dubLanguageOptions(current, first string) (ids, labels []string) {
	ids = slices.Clone(dubTargetLangs)
	if current != "" && !slices.Contains(ids, current) {
		ids = append(ids, current)
	}
	if first != "" {
		ids = append([]string{""}, ids...)
	}
	labels = make([]string, len(ids))
	for i, id := range ids {
		labels[i] = dubLangName(id)
	}
	if first != "" {
		labels[0] = first
	}
	return ids, labels
}

// dubDialects are the dialect variants offered for a language.
var dubDialects = map[string][]string{
	"es": {"es-ES", "es-MX", "es-AR", "es-CO", "es-CL"}, "pt": {"pt-BR", "pt-PT"}, "en": {"en-US", "en-GB", "en-AU", "en-IN"},
	"fr": {"fr-FR", "fr-CA", "fr-BE"}, "de": {"de-DE", "de-AT", "de-CH"}, "ar": {"ar-EG", "ar-SA", "ar-MA"}, "nl": {"nl-NL", "nl-BE"},
}

// dubPage is /dub: the steps and status in the header, the workspace, and
// the step's panel on the right (a drawer when the window is narrow).
func (a *app) dubPage() {
	c := ui.Current()
	t := c.Theme()
	a.dubShortcuts()
	if a.dubPlaying() {
		afterShown(100*time.Millisecond, a.bump) // the playhead moves
		a.dubVideoSync(false)
	}
	width := px(t, inspectorWidth+20)
	inline, shown := a.dubSide.layout(a, width, px(t, 480))
	w := a.pageWidth()
	if inline && shown {
		w -= laneWidth(t, width)
	}
	a.dubNarrow = w < px(t, 560)
	a.dubWorkW = w
	// Narrow, before the transcript: the workspace has nothing to show
	// yet, so the step's panel takes its place.
	embed := a.dub != nil && !inline && len(a.dub.Segments) == 0
	if embed {
		shown = false
	}
	// The header names the dub under its list (视频配音 / title; ‹ and the
	// list's name lead back to it), its steps, its status and actions; and
	// the step's action until the editor's transport row has it.
	pageHeaderBar(pageHead{title: a.dubTitleOf(a.dub.ID), parent: pageTitle("/dub"), up: "/dub",
		inline: func() { a.dubSteps() }, tools: func(narrow bool) { a.dubHeaderActions(shown, embed, narrow) },
		primary: a.dubHeadPrimary()})
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		// The workspace fills the page; when the window is too short for
		// its notices, player, timeline and some lines, it scrolls.
		work := ui.ScrollView().Key("dub-work").Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.ClipX))
		size := work.Size()
		lines := len(a.dub.Segments) > 0 && !embed
		avail := func() float32 {
			// With lines the list scrolls itself; fill the actual viewport
			// as soon as layout reports it, including after a resize.
			if lines {
				if h := size.Get().Height; h > 0 {
					return h
				}
			}
			return c.Size().Get().Height - pageTop - 4
		}
		work.Children(func() {
			ui.Column().Style(s.MinHeight(avail), s.Padding(bodyTop(t), gutterRBeside(t, width, inline && shown), px(t, sp2), gutterL(t)), s.Gap(px(t, sp2))).Children(func() {
				a.dubBanners()
				if embed {
					ui.Column().Key("dub-embed").Style(s.Gap(px(t, sp3))).Children(func() {
						// What the source is (#106), above the step's panel, which
						// then leaves out its own card of it.
						a.dubCardAbove = a.dubStep <= dubStepTranscribe && (a.dub.Source.Path != "" || a.dub.Source.URL != "")
						if a.dubCardAbove {
							a.dubSourceCentre(true)
						}
						a.dubStepPanel()
						a.dubCardAbove = false
					})
					return
				}
				a.dubWorkspace()
			})
		})
		a.dubSide.view(a, "dub-side", i18n.T("Step settings"), inline, shown, width, func() {
			ui.Column().Style(s.Padding(px(t, panelPad)), s.Gap(px(t, sp3))).Ref(&a.dubSideFocus).Children(func() { a.dubStepPanel() })
		})
	})
	if a.dubGloss.open {
		ui.Dialog(usePtr(a, &a.dubGloss.open), func(panel ui.Element) { panel.Key("dub-gloss-modal"); a.dubGlossaryPanel() })
	}
	if a.dubPaste.open {
		ui.Dialog(usePtr(a, &a.dubPaste.open), func(panel ui.Element) { panel.Key("dub-paste-modal"); a.dubPastePanel() })
	}
	a.dubConfirmDialog()
}

// dubStepPanel is the panel of the step shown.
func (a *app) dubStepPanel() {
	switch a.dubStep {
	case dubStepSource:
		a.dubSourcePanel()
	case dubStepTranscribe:
		a.dubTranscribePanel()
	case dubStepTranslate:
		a.dubTranslatePanel()
	case dubStepCast:
		a.dubCastPanel()
	case dubStepGenerate:
		a.dubGeneratePanel()
	case dubStepExport:
		a.dubExportPanel()
	}
}

// dubHeaderActions: the status (dub_status.go), the step panel's toggle,
// and ⋯ (Create Story, Delete, Batch).
func (a *app) dubHeaderActions(shown, embed, narrow bool) {
	a.dubHeadStatus(narrow)
	if a.dub != nil && !embed {
		a.dubSide.toggle(a, icons.PanelRight, shown, i18n.T("Show the step settings"), i18n.T("Hide the step settings"))
	}
	moreMenu("", func(m *ui.Menu) {
		if narrow && a.dub != nil && a.dubStatusNow().cancel {
			m.Item(i18n.T("Stop the run")).OnClick(func() {
				defer a.bump()
				a.dubCancel()
			})
			m.Separator()
		}
		if a.dub != nil {
			m.Item(i18n.T("Create Story")).Disabled(len(a.dub.Segments) == 0).OnClick(func() {
				defer a.bump()
				a.dubAskStory()
			})
			m.Item(i18n.T("Delete")).OnClick(func() {
				defer a.bump()
				a.dubConfirm, a.dubConfirmOpen = "delete:"+a.dub.ID, true
			})
			m.Separator()
		}
		m.Item(i18n.T("Batch dubbing")).OnClick(func() {
			defer a.bump()
			a.navigate("/batch")
		})
	})
}

// --- banners --------------------------------------------------------------------------------

// dubBanners: an interrupted run, the last error, review checkpoints and
// stage warnings, each a one-line notice.
func (a *app) dubBanners() {
	p := a.dub
	if a.dubInterrupted() {
		notice("b-recover", noticeWarn, i18n.T("The last run stopped before it finished (the app quit, or a step failed)."), "", func() {
			ui.Button(i18n.T("Continue the run")).Key("b-resume").OnClick(func() {
				defer a.bump()
				a.dubResume()
			})
		}, func() { a.dubSet(func(p *dub.Project) { p.Run = nil }) })
	}
	if a.dubErr != "" {
		a.dubErrorNotice() // dub_list.go
	}
	busy := a.dubBusy()
	if p.Settings.Review && !busy {
		switch {
		case len(p.Segments) > 0 && len(p.Tracks) == 0 && !dubAnyTranslated(p) && !a.dubDismissed["transcript"]:
			notice("b-transcript", noticeInfo, i18n.T("Transcript ready — fix recognition errors now: every translation starts from it."), "", func() {
				ui.Button(i18n.T("Translate →")).Key("b-go-translate").OnClick(func() {
					defer a.bump()
					a.dubStep = dubStepTranslate
					a.dubTranslate(false)
				})
			}, func() { a.dubDismissed["transcript"] = true })
		case p.AllTranslated() && !p.TracksReady() && !a.dubDismissed["translated"]:
			notice("b-translated", noticeInfo, i18n.T("Translations ready — skim them before generating."), "", func() {
				ui.Button(i18n.T("Generate dub →")).Key("b-go-generate").OnClick(func() {
					defer a.bump()
					a.dubStep = dubStepGenerate
					a.dubGenerate()
				})
			}, func() { a.dubDismissed["translated"] = true })
		}
	}
	if p.TracksReady() && !busy && !a.dubDismissed["done"] {
		n := a.dubStaleCount(a.dubLang)
		text := i18n.T("Dub complete — review the timing; changed lines regenerate alone.")
		kind := noticeOK
		if n > 0 {
			text = i18n.N(n, "%d line changed since it was generated.", "%d lines changed since they were generated.", n)
			kind = noticeInfo
		}
		notice("b-done", kind, text, "", nil, func() { a.dubDismissed["done"] = true })
	}
	// Stage warnings: the first, with all of them in its ⓘ; × dismisses
	// them all.
	var codes []string
	for _, k := range sortedKeys(p.Stages) {
		for _, w := range p.Stages[k].Warnings {
			if !slices.Contains(codes, w) && !a.dubDismissed["w:"+w] {
				codes = append(codes, w)
			}
		}
	}
	if len(codes) > 0 {
		text := dubWarningText(codes[0])
		more := ""
		if len(codes) > 1 {
			text = i18n.N(len(codes)-1, "%[2]s (+%[1]d more note)", "%[2]s (+%[1]d more notes)", len(codes)-1, text)
			var all []string
			for _, w := range codes {
				all = append(all, "• "+dubWarningText(w))
			}
			more = strings.Join(all, "\n")
		}
		notice("b-warn", noticeWarn, text, more, nil, func() {
			for _, w := range codes {
				a.dubDismissed["w:"+w] = true
			}
		})
	}
}

// --- the workspace ---------------------------------------------------------------------------

// dubWorkspace: the player and video, the timeline, the editor.
func (a *app) dubWorkspace() {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	if len(p.Segments) == 0 {
		// What the source is, then its video (#106); the header says what
		// runs and has the step's action.
		ui.Column().Key("dub-wait").Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(px(t, sp3)), s.Padding(px(t, sp2), 0)).Children(func() {
			a.dubSourceCentre(false)
		})
		return
	}
	// The editor takes the keyboard where nothing in it does (a click
	// on a line, on empty room; once when it appears): on macOS the Edit
	// menu takes ⌘Z and ⇧⌘Z before the window sees them and sends its
	// undo and redo to the focused element (dubCommand). A text input in
	// it, as a line's text, undoes its own typing. The toolbar's and the
	// lines' buttons leave the focus where it is (KeepFocus).
	ed := ui.Column().Key("dub-ed").Style(s.Grow(1), s.Gap(px(t, sp2))).Focusable().FocusRing(false).Ref(&a.dubEdFocus).Label(i18n.T("Dub editor"))
	if !a.dubSideFocus.FocusWithin() && a.dubEdit == "" {
		ed.AutoFocus()
	}
	ed.TextClient(dubCommander{a}).
		OnKey(a.dubTransportKeys).
		OnShortcut(ui.Cmd, ui.KeyZ, func() { a.dubCommand("undo"); a.bump() }).
		OnShortcut(ui.Cmd|ui.Shift, ui.KeyZ, func() { a.dubCommand("redo"); a.bump() }).
		Children(func() {
			m := a.dubTLModel()
			a.dubPlayerBar(&m)
			if p.Source.Duration > 0 {
				a.dubTimeline(m)
			}
			a.dubToolbar()
			a.dubLines()
		})
}

type dubCommander struct{ a *app }

func (dubCommander) InsertText(string, bool, int, int)   {}
func (dubCommander) Compose(string, int, bool, int, int) {}
func (dubCommander) EndComposition()                     {}
func (dubCommander) TextInputState() ui.TextInputState   { return ui.TextInputState{} }
func (d dubCommander) Command(name string, run bool) bool {
	if !run {
		return name == "undo" || name == "redo"
	}
	ok := d.a.dubCommand(name)
	if ok {
		d.a.bump()
	}
	return ok
}
