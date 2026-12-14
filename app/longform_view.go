package main

// Panels the Stories and Audiobook pages share: the layout, the setup
// card, the confirmation before replacing a draft, and clearing the
// script. The production overrides and book card, the render bar and the
// outputs are in longform_view_book.go, longform_view_render.go and
// longform_view_outputs.go.

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"

	"github.com/hehehai/AudioSmith/internal/services"
)

// lfAction is uiAction for a command on a particular story or book.
func (a *app) lfAction(p *lfPage, run func(*app, *lfPage)) func() {
	return func() {
		defer a.bump()
		run(a, p)
	}
}

// lfLayout places a longform page's inspector: beside the main column
// when both fit, else a drawer; it also notes whether the main column is
// narrow (rows fold their actions into ⋯, the header shows icons).
func (a *app) lfLayout(p *lfPage) (inline, shown bool) {
	c := ui.Current()
	t := c.Theme()
	inline, shown = p.panel.layout(a, px(t, lfInspectorWidth), px(t, 480))
	w := a.pageWidth()
	if inline && shown {
		w -= laneWidth(t, px(t, lfInspectorWidth))
	}
	p.narrow = w < px(t, 600)
	return inline, shown
}

// lfInspector is a longform page's inspector: its sections, beside the
// page or as a drawer.
func (a *app) lfInspector(p *lfPage, inline, shown bool, sections func()) {
	c := ui.Current()
	t := curTheme(c)
	p.panel.view(a, "lf-inspector", i18n.T("Inspector"), inline, shown, px(t, lfInspectorWidth), func() {
		ui.Column().Style(s.Padding(px(t, panelPad)), s.Gap(px(t, sp1))).Children(sections)
	})
}

// lfEditorBody is an open page's body: the main column, and the
// inspector with its sections beside it or as a drawer.
func (a *app) lfEditorBody(p *lfPage, inline, shown bool, main, sections func()) {
	c := ui.Current()
	t := c.Theme()
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(bodyTop(t), gutterRBeside(t, px(t, inspectorWidth), inline && shown), px(t, sp4), gutterL(t)), s.Gap(px(t, sp3))).Children(main)
		a.lfInspector(p, inline, shown, sections)
	})
}

// lfImportButton is an open page's Import button (an icon when the page
// is narrow); it reports a click.
func lfImportButton(p *lfPage, key, tip string, locked bool) ui.Element {
	imp := i18n.T("Import")
	var b ui.Element
	if p.narrow {
		b = iconButton(icons.Import, imp)
	} else {
		b = ghostIconButton(icons.Import, imp).Label(imp)
	}
	return b.Key(key).Tooltip(tip).Disabled(locked)
}

// lfEditorMenu is the inspector toggle and project menu shared by both editors.
func (a *app) lfEditorMenu(p *lfPage, locked, shown bool) {
	p.panel.toggle(a, icons.PanelRight, shown, i18n.T("Show the inspector"), i18n.T("Hide the inspector"))
	moreMenu("", func(m *ui.Menu) {
		a.lfSaveItems(m, p)
		sample := (*app).loadSample
		if p.kind == core.ProjectStory {
			sample = (*app).loadSampleStory
			m.Item(i18n.T("Paste or import text")).Checked(a.reviewOpen(p)).Disabled(locked).OnClick(func() {
				defer a.bump()
				p.open["review"] = !a.reviewOpen(p)
			})
		}
		m.Item(i18n.T("Load sample")).Disabled(locked).OnClick(a.lfAction(p, sample))
		m.Item(i18n.T("Clear")).Disabled(locked || !p.clearable()).OnClick(func() {
			defer a.bump()
			p.confirm, p.confirmOpen = "clear", true
		})
		m.Separator()
		if p.kind == core.ProjectStory {
			m.Item(i18n.T("Go to Audiobook")).OnClick(a.navAction("/audiobook"))
		} else {
			m.Item(i18n.T("Go to Stories")).OnClick(a.navAction("/stories"))
		}
		a.lfDeleteItem(m, p, locked)
	})
}

// lfSection is a collapsible section of a page's inspector; summary
// shows on its header (a model, a count).
func (a *app) lfSection(p *lfPage, key, title, summary string, fn func()) {
	c := ui.Current()
	t := curTheme(c)
	openSig := ui.NewSignal(p.open[key])
	ui.Watch(openSig.Get, func(v, _ bool) {
		if p.open[key] != v {
			p.open[key] = v
			a.bump()
		}
	})
	var trailing func()
	if summary != "" {
		trailing = func() {
			caption(summary).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1), s.MaxWidth(px(t, 150)))
		}
	}
	collapsible(title, openSig, trailing, func() {
		ui.Column().Style(s.Gap(px(t, sp3)), s.Padding(0, 0, px(t, sp2))).Children(fn)
	})
}

// lfCount is a section's count summary, "" for none.
func lfCount(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// lfSetup is the setup card: title (the project's name), model, default
// voice, speed, and an audiobook's format (the rest is under Advanced,
// longform_advanced.go).
func (a *app) lfSetup(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	d := &p.doc
	placeholder := i18n.T("Untitled story")
	if p.kind == core.ProjectAudiobook {
		placeholder = i18n.T("Untitled audiobook")
	}
	ui.Field(i18n.T("Title"), func() {
		ui.TextInput(usePtr(a, &d.Title)).Placeholder(placeholder).Key("lf-title").Label(i18n.T("Title")).Disabled(locked)
	})
	e := entryFor(d.Model)
	ui.Field(i18n.T("Model"), func() {
		a.modelPicker("lf-model", lfWorkflow(p), e, func(ne catalog.Entry) {
			d.Model, p.auto = ne.Repo, false
		}, pickerOpts{Locked: locked, Dialogue: a.storyDialoguePick(p), Langs: []string{lfContentLang(d)}, Uses: lfUses(p), Characters: true})
	})
	if m := a.model(e); e.ID != "custom" && m.known && m.local.State != hub.Downloaded {
		ui.Row().Key("lf-download").Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
			iconMark(icons.DangerTriangle, s.Palette.Warning, "")
			caption(i18n.T("%s is not downloaded yet.", modelRef(e))).Style(s.TextColor(s.Palette.Warning), s.Grow(1), s.MinWidth(0))
			if !m.downloading {
				secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Download")).Label(i18n.T("Download")).Tooltip(e.Repo).OnClick(func() {
					defer a.bump()
					a.download(e)
				})
			}
		})
	}
	label := i18n.T("Narrator voice")
	if p.kind == core.ProjectStory {
		label = i18n.T("Default voice")
	}
	ui.Field(label, func() {
		before := d.Voice
		a.lfVoiceSelect("lf-voice-"+string(p.kind), &d.Voice, e, i18n.T("None"), locked)
		if d.Voice != before {
			p.auto = false
		}
	})
	if e.NeedsReference {
		caption(i18n.T("%s only clones voices: each line needs a saved cloned voice.", modelRef(e)))
	} else if len(a.lfVoices(e)) == 0 {
		caption(i18n.T("No voices for this model yet: clone or design one first."))
	}
	if e.Has(catalog.CapSpeed) {
		if d.Speed <= 0 {
			d.Speed = 1
		}
		ui.Field(i18n.T("Speed %.2f×", d.Speed), func() {
			snapped(ui.Slider(usePtr(a, &d.Speed), 0.5, 2).Key("lf-speed").Label(i18n.T("Speed")).Disabled(locked), &d.Speed, 0.05)
		})
		if p.kind == core.ProjectStory {
			n := 0
			for _, l := range d.Lines {
				if l.Speed > 0 {
					n++
				}
			}
			if n > 0 {
				ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center), s.Wrap(true)).Children(func() {
					caption(i18n.N(n, "%d line has its own speed", "%d lines have their own speed", n)).Style(s.Grow(1), s.MinWidth(0))
					ghostButton(i18n.T("Use for all lines")).Disabled(locked).OnClick(func() {
						defer a.bump()
						for i := range d.Lines {
							d.Lines[i].Speed = 0
						}
					})
				})
			}
		}
	}
	if p.kind == core.ProjectAudiobook {
		a.lfFormat(p, locked)
	}
}

// lfFormat is the render's format: WAV, or M4B with chapters once the
// engine encodes.
func (a *app) lfFormat(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	d := &p.doc
	formats := []string{i18n.T("WAV")}
	if a.lfEncode != nil && a.lfEncode() {
		formats = append(formats, i18n.T("M4B (chapters)"))
	}
	f := 0
	if d.Format == services.FormatM4B && len(formats) > 1 {
		f = 1
	}
	ui.Field(i18n.T("Format"), func() {
		segmentedFit(usePtr(a, &f), formats...).Label(i18n.T("Format")).Disabled(locked).OnChange(func() {
			a.pullPtr(&f)
			defer a.bump()
			d.Format = services.FormatWAV
			if f == 1 {
				d.Format = services.FormatM4B
			}
		})
	})
	if len(formats) == 1 {
		caption(i18n.T("M4B with chapters and cover comes once the engine can encode it; books are WAV until then.")).Style(s.TextColor(tok(t).Text3))
	}
}

// lfVoiceSelect picks a voice reference for model e in the shared voice
// picker (voice_picker.go): none is the label of "" (the default voice);
// key must be unique in the app (the picker's state is kept by it).
func (a *app) lfVoiceSelect(key string, ref *string, e catalog.Entry, none string, locked bool) {
	a.lfVoicePicker(key, *ref, a.lfVoiceMenu(e, none), locked, func(v string) { *ref = v })
}

// A cast shares the model's choices and previews. Local to the panel build:
// a new library, locale or character engine is reflected at the next build.
type lfVoiceMenu struct {
	opts []voiceOption
	row  map[string]int
}

func (a *app) lfVoiceMenu(e catalog.Entry, none string) lfVoiceMenu {
	voices := a.lfVoices(e)
	opts := make([]voiceOption, 1, len(voices)+1)
	opts[0].label = none
	row := make(map[string]int, len(voices)+1)
	row[""] = 0
	seen := make(map[string]int, len(voices))
	for _, v := range voices {
		l := v.label
		if n := seen[l]; n > 0 {
			l += " (" + strconv.Itoa(n+1) + ")"
		}
		seen[v.label]++
		op := voiceOption{value: v.ref, label: l}
		if id, ok := strings.CutPrefix(v.ref, services.SpeakerRef); ok && e.IsExternal() {
			op = a.characterLfOption(v, id) // voicevox_longform.go
		} else if ok {
			op.group, op.preview = i18n.T("Model voices"), speakerPreview(e, id)
		} else if sv := a.findVoice(v.ref); sv != nil {
			op.group, op.voice, op.sub, op.preview = i18n.T("My voices"), sv, voiceKindLabel(sv), a.savedVoicePreview(sv)
		}
		row[v.ref] = len(opts)
		opts = append(opts, op)
	}
	return lfVoiceMenu{opts: opts, row: row}
}

// lfVoicePicker also binds to map entries, which need a setter instead
// of a pointer to a temporary copy of the value.
func (a *app) lfVoicePicker(key, ref string, menu lfVoiceMenu, locked bool, set func(string)) {
	opts := menu.opts
	chosen, ok := menu.row[ref]
	if !ok {
		// A missing voice belongs to this picker only, never to the shared rows.
		chosen = len(opts)
		opts = append(slices.Clip(opts), voiceOption{value: ref, label: a.lfVoiceLabel(ref) + " ⚠", warn: true})
	}
	a.voicePickerAt(key, ref, opts, chosen, voicePickerOpts{label: opts[0].label, locked: locked, onPick: set})
}

// lfLanguage is a select of the model's languages (codes), Auto first.
func (a *app) lfLanguage(d *services.LongformDoc, e catalog.Entry, locked bool) {
	codes, _, all := languageSupport(e)
	if all {
		codes = []string{"en", "zh", "ja", "ko", "es", "fr", "de", "it", "pt", "ru"}
	}
	ids := append([]string{""}, codes...)
	labels := make([]string, len(ids))
	for i, code := range ids {
		labels[i] = langName(code)
	}
	selectValue("lf-lang", i18n.T("Language"), d.Language, ids, labels, func(id string) {
		d.Language = id
		a.bump()
	}).Disabled(locked)
}

// lfConfirm asks before replacing or deleting.
func (a *app) lfConfirm(p *lfPage) {
	if !p.confirmOpen {
		return
	}
	switch {
	case p.confirm == "new":
		ui.AlertDialog(usePtr(a, &p.confirmOpen), i18n.T("Start a new project?"), i18n.T("The current draft has unsaved changes. Save your current work first."),
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Discard and start new"), Destructive: true, OnClick: func() {
				a.newLf(p)
				a.bump()
			}},
		)
	case p.confirm == "clear":
		msg := i18n.T("Remove the whole manuscript? This cannot be undone.")
		if p.kind == core.ProjectStory {
			msg = i18n.N(len(p.doc.Lines), "Clear %d line and the text being reviewed? The cast stays. This cannot be undone.",
				"Clear all %d lines and the text being reviewed? The cast stays. This cannot be undone.", len(p.doc.Lines))
		}
		ui.AlertDialog(usePtr(a, &p.confirmOpen), i18n.T("Clear the script?"), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Clear"), Destructive: true, OnClick: func() {
				a.clearLf(p)
				a.bump()
			}},
		)
	case p.confirm == "changed":
		title := strings.TrimSpace(p.saveName)
		ui.AlertDialog(usePtr(a, &p.confirmOpen), i18n.T("“%s” was changed elsewhere", title), i18n.T("It was saved from another place, such as an agent through the Local API, after you opened it here. Your changes on this page are not saved yet."),
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Save as a copy"), OnClick: func() {
				a.saveLf(p, true)
				a.bump()
			}},
			ui.AlertButton{Label: i18n.T("Replace it with mine"), Destructive: true, OnClick: func() {
				a.saveLfAs(p, false, true)
				a.bump()
			}},
		)
	case p.confirm == "delete:": // a draft never saved (lfDeleteItem)
		ui.AlertDialog(usePtr(a, &p.confirmOpen), i18n.T("Discard this draft?"), i18n.T("It was never saved: its text is gone for good. Its finished renders are kept."),
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Discard"), Destructive: true, OnClick: func() {
				a.lfDeleteOpen(p, "")
				a.bump()
			}},
		)
	case strings.HasPrefix(p.confirm, "delete:"):
		id := strings.TrimPrefix(p.confirm, "delete:")
		ui.AlertDialog(usePtr(a, &p.confirmOpen), i18n.T("Delete this project permanently?"), i18n.T("Its finished renders and exported files are kept; its unfinished renders are deleted."),
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Delete"), Destructive: true, OnClick: func() {
				a.lfDeleteOpen(p, id)
				a.bump()
			}},
		)
	default:
		title := p.confirm
		for _, pr := range p.projects {
			if pr.ID == p.confirm {
				title = pr.Title
			}
		}
		target := p.confirm
		ui.AlertDialog(usePtr(a, &p.confirmOpen), i18n.T("Open “%s”?", title), i18n.T("It replaces the current draft. Save your current work first."),
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Open"), OnClick: func() {
				a.openLfProject(target)
				a.bump()
			}},
		)
	}
}

// clearLf empties the script (the cast stays).
func (a *app) clearLf(p *lfPage) {
	p.doc.Lines, p.doc.ImportText, p.sel = nil, "", -1
	if p.kind == core.ProjectAudiobook {
		a.setManuscript(p, "")
	}
}

// clearLfUndo empties a story's script at once, with Undo.
func (a *app) clearLfUndo(p *lfPage) {
	lines, review := slices.Clone(p.doc.Lines), p.doc.ImportText
	a.clearLf(p)
	a.toastUndo(i18n.N(len(lines), "Cleared %d line", "Cleared %d lines", len(lines)), func() {
		p.doc.Lines, p.doc.ImportText = lines, review
	})
}
