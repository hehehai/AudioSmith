package main

// The Dub page's Translate step panel with its glossary and paste
// panels; split from dub_view.go.

import (
	"slices"
	"strconv"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/translate"
)

// dubTranslatePanel: target languages, the translator and its options,
// the glossary and pasting.
func (a *app) dubTranslatePanel() {
	p := a.dub
	locked := a.dubBusy()
	dubPanelTitle(i18n.T("Translate"))
	a.dubPrimaryPick(p, locked)
	if note := dubRetargetNote(p); note != "" {
		caption(note)
	}
	a.dubDialectPick(p, locked)
	ok, name := a.dubTranslatorReady(p.Settings)
	if !ok {
		a.translatorNeededCard("tl-needs", "tl-setup")
	}
	a.dubAdvanced(dubStepTranslate, locked, func() {
		a.dubMoreLanguages(p, locked)
		a.dubTranslatorFields(p, ok, name, locked)
	})
}

// dubPrimaryPick is the primary target's select.
func (a *app) dubPrimaryPick(p *dub.Project, locked bool) {
	names := make([]string, 0, len(dubTargetLangs)+1)
	ids := slices.Clone(dubTargetLangs)
	cur := p.Primary()
	if cur != "" && !slices.Contains(ids, cur) {
		ids = append(ids, cur)
	}
	for _, l := range ids {
		names = append(names, dubLangName(l))
	}
	v := names[max(slices.Index(ids, cur), 0)]
	label := i18n.T("Dub into")
	ui.Field(label, func() {
		ui.Select(usePtr(a, &v), names).Key("tl-primary").Label(label).Disabled(locked).OnChange(func() {
			a.pullPtr(&v)
			defer a.bump()
			l := ids[slices.Index(names, v)]
			a.dubSet(func(p *dub.Project) {
				if len(p.Targets) == 0 {
					p.Targets = []string{l}
				} else {
					p.Targets[0] = l
					p.Targets = slices.Compact(p.Targets)
				}
				p.ChooseTargets(p.Targets)
			})
			a.dubLang = l
		})
	})
}

// dubDialectPick is the primary target's dialect, for languages with
// dialects.
func (a *app) dubDialectPick(p *dub.Project, locked bool) {
	base, _, _ := strings.Cut(p.Primary(), "-")
	ds, ok := dubDialects[base]
	if !ok {
		return
	}
	opts := append([]string{base}, ds...)
	labels := make([]string, len(opts))
	for i, d := range opts {
		labels[i] = i18n.T("Default")
		if d != base {
			labels[i] = d
		}
	}
	cur := labels[max(slices.Index(opts, p.Primary()), 0)]
	ui.Field(i18n.T("Dialect"), func() {
		ui.Select(usePtr(a, &cur), labels).Key("tl-dialect").Label(i18n.T("Dialect")).Disabled(locked).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			dd := opts[slices.Index(labels, cur)]
			a.dubSet(func(p *dub.Project) { p.Targets[0] = dd; p.ChooseTargets(p.Targets) })
			a.dubLang = dd
		})
	})
}

// translatorNeededCard says translating needs a translation engine, with
// the way to Settings → Writing help (keys: the card's, the button's).
func (a *app) translatorNeededCard(key, setupKey string) {
	c := ui.Current()
	t := curTheme(c)
	fillCard().Style(mygostyle.Gap(px(t, sp2)), mygostyle.Padding(px(t, sp3))).Children(func() {
		ui.Row().Style(mygostyle.Gap(px(t, 6))).Children(func() {
			iconMark(icons.DangerTriangle, mygostyle.Palette.Warning, "")
			caption(i18n.T("Translating needs a translation engine: a local model (Ollama, LM Studio) or a provider in Settings → Writing help.")).Style(mygostyle.TextColor(tok(t).Text), mygostyle.Grow(1), mygostyle.MinWidth(0))
		})
		ui.Button(i18n.T("Set up writing help")).Key(setupKey).OnClick(func() {
			defer a.bump()
			a.navigate("/settings/writing")
		})
	})
}

// langChip is a target language with its remove button.
func langChip(key, l string, locked bool, remove func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Key(key).Style(mygostyle.Gap(px(t, 2)), mygostyle.Align(mygostyle.Center), mygostyle.Padding(px(t, 2), px(t, 2), px(t, 2), px(t, sp2)), mygostyle.Radius(px(t, radiusControl)), mygostyle.Background(tok(t).Hover)).Children(func() {
		ui.Text(dubLangName(l)).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.SingleLine(true))
		iconButton(icons.Close, i18n.T("Remove %s", dubLangName(l))).Style(mygostyle.Width(px(t, 22)), mygostyle.Height(px(t, 22))).Disabled(locked).OnClick(func() {
			remove()
		})
	})
}

// dubMoreLanguages are the targets after the primary, with Add.
func (a *app) dubMoreLanguages(p *dub.Project, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	ui.Text(i18n.T("More languages"))
	ui.Row().Key("tl-more").Style(mygostyle.Gap(px(t, 4)), mygostyle.Wrap(true), mygostyle.Align(mygostyle.Center)).Children(func() {
		for _, l := range p.Targets[min(1, len(p.Targets)):] {
			ll := l
			langChip("chip-"+l, l, locked, func() {
				a.dubSet(func(p *dub.Project) {
					p.ChooseTargets(slices.DeleteFunc(p.Targets, func(x string) bool { return x == ll }))
				})
			})
		}
		dropButton(icons.AddCircle, i18n.T("Add")).Style(mygostyle.NoShrink(true)).Menu(func(m *ui.Menu) {
			for _, l := range dubTargetLangs {
				if slices.Contains(p.Targets, l) {
					continue
				}
				m.Item(dubLangName(l)).Disabled(locked).OnClick(func() {
					defer a.bump()
					ll := l
					a.dubSet(func(p *dub.Project) { p.ChooseTargets(append(p.Targets, ll)) })
				})
			}
		})
	})
}

// dubTranslatorFields are the translator and its options (ok, name: the
// translator is ready, by name).
func (a *app) dubTranslatorFields(p *dub.Project, ok bool, name string, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	engines := []string{"llm", "deepl", "google", "microsoft"}
	names := []string{i18n.T("Language model"), "DeepL", "Google Cloud Translation", "Microsoft Translator"}
	cur := names[max(slices.Index(engines, p.Settings.Translator), 0)]
	ui.Field(i18n.T("Translator"), func() {
		ui.Select(usePtr(a, &cur), names).Key("tl-engine").Label(i18n.T("Translator")).Disabled(locked).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			e := engines[slices.Index(names, cur)]
			a.dubSettings(func(s *dub.Settings) { s.Translator = e })
		})
	})
	if ok && name != "" {
		caption(i18n.T("Uses %s", name))
	}
	if p.Settings.Translator != "llm" && p.Settings.Translator != "" {
		a.mtKeyRow(p.Settings.Translator) // family_keys_view.go
		caption(i18n.T("The service's API key is kept in the Keychain as “mt.%s”.", p.Settings.Translator)).Style(mygostyle.TextColor(tok(t).Text3))
	}
	if p.Settings.Translator == "llm" || p.Settings.Translator == "" {
		quals := []translate.Quality{translate.Fast, translate.Autofit, translate.Cinematic}
		qi := max(slices.Index(quals, p.Settings.Quality), 0)
		fieldInfo(i18n.T("Quality"), i18n.T("Fast is one literal pass; Autofit rewrites lines that would not fit their time; Cinematic drafts, critiques and adapts for natural phrasing."), func() {
			segmentedFit(usePtr(a, &qi), i18n.T("Fast"), i18n.T("Autofit"), i18n.T("Cinematic")).Label(i18n.T("Quality")).Disabled(locked).OnChange(func() {
				a.pullPtr(&qi)
				defer a.bump()
				q := quals[qi]
				a.dubSettings(func(s *dub.Settings) { s.Quality = q })
			})
		})
		dubSwitch("tl-autogloss", i18n.T("Auto glossary"), "", p.Settings.AutoGlossary, locked, func(v bool) {
			a.dubSettings(func(s *dub.Settings) { s.AutoGlossary = v })
			a.bump()
		})
	}
	dubSwitch("tl-shorter", i18n.T("Suggest shorter lines"), "", p.Settings.SuggestShorter, locked, func(v bool) {
		a.dubSettings(func(s *dub.Settings) { s.SuggestShorter = v })
		a.bump()
	})
	forms := []translate.Formality{translate.FormalityAuto, translate.FormalityFormal, translate.FormalityInformal}
	fnames := []string{i18n.T("Automatic"), i18n.T("Formal"), i18n.T("Informal")}
	fcur := fnames[max(slices.Index(forms, p.Settings.Formality), 0)]
	ui.Field(i18n.T("Register"), func() {
		ui.Select(usePtr(a, &fcur), fnames).Key("tl-formality").Label(i18n.T("Register")).Disabled(locked).OnChange(func() {
			a.pullPtr(&fcur)
			defer a.bump()
			f := forms[slices.Index(fnames, fcur)]
			a.dubSettings(func(s *dub.Settings) { s.Formality = f })
		})
	})
	style := p.Settings.Style
	ui.Field(i18n.T("Style notes"), func() {
		ui.TextArea(usePtr(a, &style)).Lines(2, 6).Placeholder(i18n.T("Tone, audience, how freely to adapt…")).Key("tl-style").Label(i18n.T("Style notes")).Disabled(locked).OnChange(func() {
			a.pullPtr(&style)
			v := []rune(style)
			v = v[:min(len(v), translate.MaxStyle)]
			a.dubSettings(func(s *dub.Settings) { s.Style = string(v) })
		})
	})
}

// --- glossary and paste panels ------------------------------------------------------------

// dubGlossaryPanel is the glossary.
func (a *app) dubGlossaryPanel() {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	g := &a.dubGloss
	ui.Column().Key("dub-gloss").Style(mygostyle.Gap(px(t, sp2)), mygostyle.Width(func() float32 { return min(px(t, 620), c.Size().Get().Width-px(t, 64)) }), mygostyle.MaxHeight(func() float32 { return min(px(t, 520), c.Size().Get().Height-px(t, 64)) })).Children(func() {
		ui.Row().Style(mygostyle.Gap(px(t, sp1)), mygostyle.Align(mygostyle.Center)).Children(func() {
			sectionHeading(i18n.N(len(p.Glossary), "Glossary · %d term", "Glossary · %d terms", len(p.Glossary))).Style(mygostyle.Grow(1))
			ghostIconButton(icons.MagicStick3, i18n.T("Auto")).Label(i18n.T("Auto")).Tooltip(i18n.T("Ask the language model for names and recurring terms")).
				Disabled(g.extracting || len(p.Segments) == 0 || a.llmRouter == nil).OnClick(func() {
				defer a.bump()
				a.dubExtractTerms()
			})
			iconButton(icons.Close, i18n.T("Close")).OnClick(func() {
				defer a.bump()
				g.open = false
			})
		})
		if len(p.Glossary) == 0 {
			caption(i18n.T("No terms yet. Add one below, or Auto."))
		}
		for i, term := range p.Glossary {
			ii := i
			ui.Row().Key("term-"+strconv.Itoa(i)).Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
				if g.editing == ii {
					ui.TextInput(usePtr(a, &g.eSrc)).Key("es").Label(i18n.T("Source term")).Style(mygostyle.Grow(1))
					ui.TextInput(usePtr(a, &g.eTgt)).Key("et").Label(i18n.T("Translation")).Style(mygostyle.Grow(1))
					ui.TextInput(usePtr(a, &g.eNot)).Key("en").Label(i18n.T("Note")).Style(mygostyle.Grow(1))
					ui.Button(i18n.T("Save")).Key("save").OnClick(func() {
						defer a.bump()
						a.dubSaveTerm(ii)
					})
					ghostButton(i18n.T("Cancel")).OnClick(func() {
						defer a.bump()
						g.editing = -1
					})
					return
				}
				line := term.Source + " → " + term.Target
				if term.Note != "" {
					line += " · " + term.Note
				}
				truncText(line).Style(mygostyle.Grow(1))
				if term.Auto {
					tagChip(i18n.T("auto"))
				}
				iconButton(icons.Pen, i18n.T("Edit")).OnClick(func() {
					defer a.bump()
					g.editing, g.eSrc, g.eTgt, g.eNot = ii, term.Source, term.Target, term.Note
				})
				iconButton(icons.TrashBinMinimalistic, i18n.T("Delete %s", term.Source)).OnClick(func() {
					defer a.bump()
					a.dubDeleteTerm(ii)
				})
			})
		}
		ui.Row().Key("g-add").Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.TextInput(usePtr(a, &g.src)).Placeholder(i18n.T("Source")).Key("src").Label(i18n.T("Source term")).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
			ui.TextInput(usePtr(a, &g.tgt)).Placeholder(i18n.T("Translation")).Key("tgt").Label(i18n.T("Translation")).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
			ui.TextInput(usePtr(a, &g.note)).Placeholder(i18n.T("Note (optional)")).Key("note").Label(i18n.T("Note")).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
			primaryButton(i18n.T("Add term")).Disabled(strings.TrimSpace(g.src) == "" || strings.TrimSpace(g.tgt) == "").OnClick(func() {
				defer a.bump()
				a.dubAddTerm()
			})
		})
		caption(i18n.T("Terms go into every translation; yours win over auto ones.")).Style(mygostyle.TextColor(tok(t).Text3))
	})
}

// dubPastePanel pastes a translation.
func (a *app) dubPastePanel() {
	c := ui.Current()
	t := curTheme(c)
	ps := &a.dubPaste
	ui.Column().Key("dub-paste").Style(mygostyle.Gap(px(t, sp2)), mygostyle.Width(func() float32 { return min(px(t, 620), c.Size().Get().Width-px(t, 64)) })).Children(func() {
		ui.Row().Style(mygostyle.Gap(px(t, sp1)), mygostyle.Align(mygostyle.Center)).Children(func() {
			sectionHeading(i18n.T("Paste translation · %s", dubLangName(a.dubLang))).Style(mygostyle.Grow(1))
			ghostIconButton(icons.Import, i18n.T("Load .srt / .vtt")).Label(i18n.T("Load .srt / .vtt")).OnClick(func() {
				defer a.bump()
				a.dubPasteFile()
			})
			iconButton(icons.Close, i18n.T("Close")).OnClick(func() {
				defer a.bump()
				ps.open = false
			})
		})
		box := ui.TextArea(usePtr(a, &ps.text)).Lines(3, 10).
			Placeholder(i18n.T("Paste subtitles (SRT/VTT), numbered lines (1. …), or one line per segment.")).Key("p-text").Label(i18n.T("Translation to paste"))
		box.OnFileDrop(func(files []string) {
			if len(files) > 0 {
				path := files[0]
				a.background(func() {
					data, err := readFileText(path)
					a.post(func() {
						if err != nil {
							ps.err = err.Error()
							return
						}
						ps.text = data
					})
				})
			}
		})
		a.dubPastePreview()
		if strings.TrimSpace(ps.text) == "" {
			return
		}
		pv := ps.preview
		mode := map[dub.PasteMode]string{dub.PasteTimed: i18n.T("Timestamped"), dub.PasteNumbered: i18n.T("Numbered lines"), dub.PastePlain: i18n.T("Plain lines")}[pv.Mode]
		ui.Row().Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			tagChip(mode)
			ui.Text(i18n.T("%d of %d segments matched", pv.Matched, len(pv.Rows))).Style(mygostyle.FontSize(px(t, fsCaption)))
			if pv.Unused > 0 {
				iconMark(icons.DangerTriangle, mygostyle.Palette.Warning, "")
				caption(i18n.N(pv.Unused, "%d pasted line went unused", "%d pasted lines went unused", pv.Unused)).Style(mygostyle.TextColor(mygostyle.Palette.Warning))
			}
		})
		shown := 0
		for _, r := range pv.Rows {
			if shown >= 8 {
				break
			}
			if r.After == "" {
				continue
			}
			shown++
			caption(firstOf(r.Before, "—")+"  →  "+r.After).Style(mygostyle.MaxLines(2), mygostyle.Ellipsis("…"))
		}
		if pv.Matched > shown {
			caption(i18n.N(pv.Matched-shown, "+ %d more", "+ %d more", pv.Matched-shown)).Style(mygostyle.TextColor(tok(t).Text3))
		}
		if ps.err != "" {
			caption(ps.err).Style(mygostyle.TextColor(mygostyle.Palette.Danger))
		}
		ui.Row().Style(mygostyle.Justify(mygostyle.End)).Children(func() {
			primaryButton(i18n.N(pv.Matched, "Apply to %d segment", "Apply to %d segments", pv.Matched)).Disabled(pv.Matched == 0 || a.dubLocked()).OnClick(func() {
				defer a.bump()
				a.dubApplyPaste()
			})
		})
	})
}
