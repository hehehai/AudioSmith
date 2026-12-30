package main

// The step details panel: a step's name and settings, its inputs (the
// scripts of a Start step, the clips of a Source step) and what is wrong
// with it; with no step selected, the workflow's name and problems.

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/workflow"
)

// wfInspector builds the Step panel.
func (a *app) wfInspector() {
	c := ui.Current()
	t := curTheme(c)
	locked := a.wfLocked()
	n := a.wfNode(a.wfSel)
	if n == nil {
		a.wfWorkflowDetails()
		return
	}
	id := n.ID
	changed := func() { a.wfEdit(func(*workflow.Workflow) {}) }
	ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
		wfKindTile(n.Kind, px(t, 26), px(t, 16))
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text(n.Kind.Label()).Style(style.FontWeight(style.Bold))
			ui.Text(n.Kind.About()).Style(style.FontSize(px(t, 11.5)), style.TextColor(style.Palette.TextMuted))
		})
	})
	a.wfDiagnostics(a.wfReport().For(id))
	ui.Field(i18n.T("Step name"), func() {
		uiTextInput(usePtr(a, &n.Name)).Placeholder(n.Kind.Label()).Key("wf-step-name-" + id).Label(i18n.T("Step name")).Disabled(locked).OnChange(func() {
			a.pullPtr(&n.Name)
			changed()
		})
	})
	switch n.Kind {
	case workflow.KindStart:
		a.wfScriptsPanel(n)
	case workflow.KindSource:
		a.wfClipsPanel(n)
	case workflow.KindSpeak, workflow.KindConvert:
		a.wfVoicePanel(n)
	case workflow.KindTranscribe:
		a.wfLangSelect("wf-tr-lang-"+id, i18n.T("Language spoken"), &n.P.From, true)
		stt := dubModels(a.lib).STT
		if stt != "" {
			ui.Text(i18n.T("Uses %s for speech to text.", modelName(stt))).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		}
	case workflow.KindTranslate:
		a.wfLangSelect("wf-tl-from-"+id, i18n.T("From"), &n.P.From, true)
		a.wfLangSelect("wf-tl-to-"+id, i18n.T("Into"), &n.P.To, false)
		a.wfTranslatorSelect(n)
	case workflow.KindNormalize:
		a.wfNormalizePanel(n)
	case workflow.KindCondition:
		labels := make([]string, len(workflow.Matches))
		for i, m := range workflow.Matches {
			labels[i] = m.Label()
		}
		cur := n.P.Match.Label()
		ui.Field(i18n.T("Match"), func() {
			uiSelect(localPtr(&cur), labels).Key("wf-cond-match-" + id).Label(i18n.T("Match")).Disabled(locked).OnChange(func() {
				a.pullPtr(&cur)
				defer a.bump()
				if i := slices.Index(labels, cur); i >= 0 {
					m := workflow.Matches[i]
					a.wfEdit(func(w *workflow.Workflow) { w.Node(id).P.Match = m })
				}
			})
		})
		ui.Field(i18n.T("Text to look for"), func() {
			uiTextInput(usePtr(a, &n.P.Text)).Key("wf-cond-text-" + id).Label(i18n.T("Text to look for")).Disabled(locked).OnChange(func() {
				a.pullPtr(&n.P.Text)
				changed()
			})
		})
		ui.Text(i18n.T("The yes branch runs when the text matches; otherwise the no branch runs. Capitals are ignored.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	case workflow.KindExport:
		a.wfExportPanel(n)
	}
	ui.Box().Style(style.Height(1), style.Background(tok(t).Line))
	ui.Row().Children(func() {
		ghostIconButton(icons.TrashBinMinimalistic, i18n.T("Remove step")).Label(i18n.T("Remove step")).Disabled(locked).OnClick(func() {
			defer a.bump()
			a.wfSel = id
			a.wfRemoveSelected()
		})
	})
}

// wfWorkflowDetails is the panel without a selected step.
func (a *app) wfWorkflowDetails() {
	c := ui.Current()
	t := curTheme(c)
	ui.Field(i18n.T("Workflow name"), func() {
		uiTextInput(usePtr(a, &a.wf.Name)).Key("wf-name").Label(i18n.T("Workflow name")).Disabled(a.wfLocked()).OnChange(func() {
			a.pullPtr(&a.wf.Name)
			a.wfEdit(func(*workflow.Workflow) {})
		})
	})
	var general []workflow.Diagnostic
	for _, d := range a.wfReport().Diags {
		if d.Node == "" {
			general = append(general, d)
		}
	}
	a.wfDiagnostics(general)
	ui.Text(i18n.T("Select a step to set it up.")).Style(style.TextColor(style.Palette.TextMuted))
	ui.Text(i18n.T("Drag from a step's right-hand port to another step to link them. Arrow keys move the selected step; Delete removes it. ⌘-scroll zooms, scroll or drag the background to move around.")).
		Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
}

// wfDiagnostics lists problems.
func (a *app) wfDiagnostics(ds []workflow.Diagnostic) {
	c := ui.Current()
	t := curTheme(c)
	for i, d := range ds {
		col := style.Palette.Danger
		if d.Severity == workflow.Warning {
			col = style.Palette.Warning
		}
		ui.Row().Key(fmt.Sprintf("wf-diag-%d", i)).Style(style.Gap(px(t, 6)), style.Padding(px(t, 6), px(t, 8)), style.Radius(px(t, radiusTag)), style.BorderWidth(1), style.BorderColor(col)).Children(func() {
			ui.Text(d.Text()).Style(style.FontSize(px(t, 12)), style.TextColor(col), style.Grow(1), style.MinWidth(0))
			if d.Code == wfCodeNotDownloaded {
				uiButton(i18n.T("Models")).Key("wf-diag-models").OnClick(func() {
					defer a.bump()
					a.navigate("/models")
				})
			}
		})
	}
}

// --- inputs ---------------------------------------------------------------------------------

// wfScriptsPanel edits a Start step's scripts.
func (a *app) wfScriptsPanel(n *workflow.Node) {
	c := ui.Current()
	t := curTheme(c)
	locked := a.wfLocked()
	id := n.ID
	items := 0
	for _, s := range n.P.Scripts {
		items += len(workflow.SplitScript(s.Text))
	}
	ui.Row().Style(style.Align(style.Center)).Children(func() {
		ui.Text(i18n.T("Scripts")).Style(style.FontWeight(style.Bold), style.Grow(1))
		ui.Text(i18n.T("%d of %d items", items, workflow.MaxScripts)).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	})
	ui.Text(i18n.T("Each script is one item. A line with only --- splits a script into several.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	for j := range n.P.Scripts {
		s := &n.P.Scripts[j]
		jj := j
		ui.Column().Key(fmt.Sprintf("wf-script-%s-%d", id, j)).Style(style.Gap(px(t, 4))).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(px(t, 6))).Children(func() {
				name := s.Name
				if name == "" {
					name = i18n.T("Script %d", jj+1)
				}
				ui.Text(name).Style(style.FontSize(px(t, 12)), style.FontWeight(style.Bold), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				chars := utf8.RuneCountInString(s.Text)
				col := style.Palette.TextMuted
				if chars > workflow.MaxScriptChars {
					col = style.Palette.Danger
				}
				ui.Textf("%d / %d", chars, workflow.MaxScriptChars).Style(style.FontSize(px(t, 11)), style.TextColor(col))
				if len(n.P.Scripts) > 1 {
					iconButton(icons.Close, i18n.T("Remove %s", name)).Disabled(locked).OnClick(func() {
						defer a.bump()
						a.wfEdit(func(w *workflow.Workflow) {
							p := &w.Node(id).P
							p.Scripts = slices.Delete(p.Scripts, jj, jj+1)
						})
					})
				}
			})
			uiTextArea(usePtr(a, &s.Text)).Lines(3, 10).
				Placeholder(i18n.T("Welcome to this lesson. Let's get started.")).Key("text").Label(i18n.T("Script %d", jj+1)).
				Disabled(locked).OnChange(func() {
				a.pullPtr(&s.Text)
				a.wfEdit(func(*workflow.Workflow) {})
			})
		})
	}
	ui.Row().Style(style.Gap(px(t, 6)), style.Wrap(true)).Children(func() {
		uiButton(i18n.T("Add script")).Key("wf-script-add-" + id).Disabled(locked || len(n.P.Scripts) >= workflow.MaxScripts).OnClick(func() {
			defer a.bump()
			a.wfEdit(func(w *workflow.Workflow) {
				p := &w.Node(id).P
				p.Scripts = append(p.Scripts, workflow.Script{})
			})
		})
		uiButton(i18n.T("Import scripts")).Key("wf-script-import-" + id).Tooltip(i18n.T("TXT, Markdown, DOCX or EPUB: one script per file")).
			Disabled(locked).OnClick(func() {
			defer a.bump()
			a.wfImportScripts(id)
		})
	})
}

// wfClipsPanel edits a Source step's clips.
func (a *app) wfClipsPanel(n *workflow.Node) {
	c := ui.Current()
	t := curTheme(c)
	locked := a.wfLocked()
	id := n.ID
	ui.Row().Style(style.Align(style.Center)).Children(func() {
		ui.Text(i18n.T("Audio clips")).Style(style.FontWeight(style.Bold), style.Grow(1))
		ui.Text(i18n.T("%d of %d", len(n.P.Clips), workflow.MaxClips)).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	})
	for j, cl := range n.P.Clips {
		jj := j
		ui.Row().Key(fmt.Sprintf("wf-clip-%s-%d", id, j)).Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text(cl.Name).Style(style.FontSize(px(t, 12.5)), style.SingleLine(true), style.Ellipsis("…"))
				ui.Textf("%.1f MB", float64(cl.Size)/1e6).Style(style.FontSize(px(t, 11)), style.TextColor(style.Palette.TextMuted))
			})
			iconButton(icons.Close, i18n.T("Remove %s", cl.Name)).Disabled(locked).OnClick(func() {
				defer a.bump()
				a.wfEdit(func(w *workflow.Workflow) {
					p := &w.Node(id).P
					p.Clips = slices.Delete(p.Clips, jj, jj+1)
				})
			})
		})
	}
	overSig := ui.NewSignal(false)
	zone := ui.Column().Key("wf-clip-drop-"+id).Style(
		style.Gap(px(t, 6)), style.Padding(px(t, 12)), style.Radius(px(t, radiusCard)), style.Align(style.Center),
		style.BorderWidth(func() float32 {
			if overSig.Get() {
				return 2
			}
			return 1
		}),
		style.BorderColor(func() style.Color {
			if overSig.Get() {
				return style.Palette.Accent
			}
			return style.Palette.Border
		}),
	).OnFileDragOver(func(over bool) {
		overSig.Set(over)
	}).OnFileDrop(func(files []string) {
		a.wfClipFiles(id, files)
		a.bump()
	})
	zone.Children(func() {
		ui.Text(i18n.T("Drop audio files here, up to 50 clips of 64 MiB each.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
		uiButton(i18n.T("Add audio")).Key("wf-clip-add-" + id).Disabled(locked || len(n.P.Clips) >= workflow.MaxClips).OnClick(func() {
			defer a.bump()
			a.wfAddClips(id)
		})
	})
}

// --- settings -----------------------------------------------------------------------------

// wfVoicePanel sets a Speak or Convert step's model, voice, language and speed.
func (a *app) wfVoicePanel(n *workflow.Node) {
	c := ui.Current()
	t := curTheme(c)
	locked := a.wfLocked()
	id := n.ID
	models := dubTTSModels()
	labels := make([]string, 0, len(models)+1)
	repos := make([]string, 0, len(models)+1)
	for _, e := range models {
		labels, repos = append(labels, modelSelectLabel(e)), append(repos, e.Repo)
	}
	if n.P.Model != "" && !slices.Contains(repos, n.P.Model) {
		labels, repos = append(labels, modelName(n.P.Model)), append(repos, n.P.Model)
	}
	if n.P.Model == "" {
		labels, repos = append([]string{i18n.T("Choose a voice model")}, labels...), append([]string{""}, repos...)
	}
	cur := labels[max(slices.Index(repos, n.P.Model), 0)]
	ui.Field(i18n.T("Voice model"), func() {
		uiSelect(localPtr(&cur), labels).Key("wf-model-" + id).Label(i18n.T("Voice model")).Disabled(locked).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			if i := slices.Index(labels, cur); i >= 0 && repos[i] != "" {
				repo := repos[i]
				a.wfEdit(func(w *workflow.Workflow) {
					p := &w.Node(id).P
					if p.Model != repo {
						p.Model, p.Voice = repo, ""
					}
				})
			}
		})
	})
	if n.P.Model != "" {
		if e := entryFor(n.P.Model); e.Repo != "" {
			if ready, known := a.modelOnDisk(e); known && !ready {
				ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
					ui.Text(i18n.T("%s is not downloaded yet.", modelRef(e))).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.Warning), style.Grow(1))
					uiButton(i18n.T("Download")).Key("wf-download-" + id).OnClick(func() {
						defer a.bump()
						a.askLicence(e, func() { a.download(e) })
					})
				})
			}
		}
	}
	choices := a.wfVoiceChoices(n.P.Model)
	vl := make([]string, len(choices))
	for i, ch := range choices {
		vl[i] = ch.label
	}
	vi := slices.IndexFunc(choices, func(ch dubVoiceChoice) bool { return ch.ref == n.P.Voice })
	if vi < 0 {
		vl = append(vl, a.wfVoiceLabel(n.P.Voice))
		choices = append(choices, dubVoiceChoice{ref: n.P.Voice})
		vi = len(vl) - 1
	}
	vcurSig := ui.NewSignal(vl[vi])
	ui.Field(i18n.T("Voice"), func() {
		uiSelect(vcurSig, vl).Key("wf-voice-" + id).Label(i18n.T("Voice")).Disabled(locked || n.P.Model == "").OnChange(func() {
			if i := slices.Index(vl, vcurSig.Peek()); i >= 0 {
				ref := choices[i].ref
				a.wfEdit(func(w *workflow.Workflow) { w.Node(id).P.Voice = ref })
			}
		})
	})
	a.wfLangSelect("wf-lang-"+id, i18n.T("Language"), &n.P.Language, true)
	ui.Field(i18n.T("Speed"), func() {
		speedSig := sliderPtr(a, &n.P.Speed)
		ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
			ui.Slider(speedSig, workflow.MinSpeed, workflow.MaxSpeed).Key("wf-speed-" + id).Step(0.05).Label(i18n.T("Speed")).
				Disabled(locked).Style(style.Grow(1)).OnChange(func() {
				a.wfEdit(func(*workflow.Workflow) {})
			})
			ui.Text(func() string { return fmt.Sprintf("%.2f×", speedSig.Get()) }).Style(style.FontSize(px(t, 12)), style.Width(px(t, 44)))
		})
	})
	if n.Kind == workflow.KindConvert {
		e := entryFor(n.P.Model)
		hint := i18n.T("Time-stretched to the original's length.")
		if e.Has(catalog.CapDuration) {
			hint = i18n.T("The model speaks to the original's length.")
		}
		ui.Checkbox(usePtr(a, &n.P.MatchDuration), i18n.T("Keep the original length")).Key("wf-match-" + id).Disabled(locked).OnChange(func() {
			a.pullPtr(&n.P.MatchDuration)
			defer a.bump()
			a.wfEdit(func(*workflow.Workflow) {})
		})
		if n.P.MatchDuration {
			ui.Text(hint).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		}
		ui.Text(i18n.T("Transcribes each clip, then speaks its words in this voice.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	}
}

// wfVoiceChoices are the voices a step can use with a model: its
// default, saved voices it can speak with, design presets and its own
// speakers.
func (a *app) wfVoiceChoices(model string) []dubVoiceChoice {
	out := []dubVoiceChoice{{"", i18n.T("Default voice"), ""}}
	if model == "" {
		return out
	}
	e := entryFor(model)
	seen := map[string]int{}
	for i := range a.voices {
		v := &a.voices[i]
		if ok, _ := voiceUsable(v, e); ok {
			label := v.Name
			if k := seen[v.Name]; k > 0 {
				label = fmt.Sprintf("%s (%d)", v.Name, k+1)
			}
			seen[v.Name]++
			out = append(out, dubVoiceChoice{v.ID, label, i18n.T("Saved voices")})
		}
	}
	if canDesign(e) {
		for _, pr := range dubPresets() {
			out = append(out, dubVoiceChoice{dub.PresetPrefix + pr.ID, pr.Name.In(i18n.Locale()), i18n.T("Design presets")})
		}
	}
	for _, id := range e.VoiceIDsIn(i18n.Locale()) {
		out = append(out, dubVoiceChoice{dub.SpeakerPrefix + id, id, i18n.T("Model voices")})
	}
	return out
}

// wfVoiceLabel names a voice reference.
func (a *app) wfVoiceLabel(ref string) string {
	if ref == "" {
		return i18n.T("Default voice")
	}
	return a.dubVoiceLabel(ref)
}

// wfLangSelect picks a language (auto: with "Auto-detect").
func (a *app) wfLangSelect(key, label string, v *string, auto bool) {
	ids := slices.Clone(dubTargetLangs)
	if auto {
		ids = append([]string{""}, ids...)
	}
	if *v != "" && !slices.Contains(ids, *v) {
		ids = append(ids, *v)
	}
	names := make([]string, len(ids))
	for i, l := range ids {
		names[i] = dubLangName(l)
	}
	cur := names[max(slices.Index(ids, *v), 0)]
	ui.Field(label, func() {
		uiSelect(localPtr(&cur), names).Key(key).Label(label).Disabled(a.wfLocked()).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			if i := slices.Index(names, cur); i >= 0 {
				l := ids[i]
				a.wfEdit(func(*workflow.Workflow) { *v = l })
			}
		})
	})
}

// wfTranslatorSelect picks a Translate step's translator.
func (a *app) wfTranslatorSelect(n *workflow.Node) {
	c := ui.Current()
	t := curTheme(c)
	id := n.ID
	ids := []string{"", "deepl", "google", "microsoft"}
	names := []string{i18n.T("Language model (Settings → Writing help)"), "DeepL", "Google Cloud Translation", "Microsoft Translator"}
	cur := names[max(slices.Index(ids, n.P.Translator), 0)]
	ui.Field(i18n.T("Translator"), func() {
		uiSelect(localPtr(&cur), names).Key("wf-translator-" + id).Label(i18n.T("Translator")).Disabled(a.wfLocked()).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			if i := slices.Index(names, cur); i >= 0 {
				tr := ids[i]
				a.wfEdit(func(w *workflow.Workflow) { w.Node(id).P.Translator = tr })
			}
		})
	})
	if ok, name := a.dubTranslatorReady(dub.Settings{Translator: n.P.Translator}); ok && name != "" {
		ui.Text(i18n.T("Translates with %s.", name)).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	} else if n.P.Translator == "" {
		uiButton(i18n.T("Set up a language model")).Key("wf-llm-settings").OnClick(func() {
			defer a.bump()
			a.navigate("/settings/writing")
		})
	}
	if n.P.Translator != "" {
		ui.Text(i18n.T("Text goes to this online service; its key is in Settings → Writing help.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	}
}

// wfNormalizePanel sets a Normalize step's level.
func (a *app) wfNormalizePanel(n *workflow.Node) {
	c := ui.Current()
	t := curTheme(c)
	locked := a.wfLocked()
	id := n.ID
	mode := 0
	if n.P.Level == workflow.LevelPeak {
		mode = 1
	}
	ui.Field(i18n.T("Level"), func() {
		segmentedFit(localPtr(&mode), i18n.T("Loudness"), i18n.T("Peak")).Label(i18n.T("Level")).Disabled(locked).OnChange(func() {
			a.pullPtr(&mode)
			defer a.bump()
			m := mode
			a.wfEdit(func(w *workflow.Workflow) {
				p := &w.Node(id).P
				if m == 1 {
					p.Level, p.Target = workflow.LevelPeak, workflow.DefaultPeak
				} else {
					p.Level, p.Target = workflow.LevelLoudness, workflow.DefaultLoudness
				}
			})
		})
	})
	lo, hi, unit := workflow.MinLoudness, workflow.MaxLoudness, "LUFS"
	if n.P.Level == workflow.LevelPeak {
		lo, hi, unit = workflow.MinPeak, workflow.MaxPeak, "dBFS"
	}
	ui.Field(i18n.T("Target (%s)", unit), func() {
		numberInput(usePtr(a, &n.P.Target), lo, hi, 1, numOpts{Label: i18n.T("Target (%s)", unit), Disabled: locked, OnChange: func(float64) {
			a.wfEdit(func(*workflow.Workflow) {})
		}})
	})
	if n.P.Level == workflow.LevelPeak {
		ui.Text(i18n.T("Raises or lowers each file so its loudest sample is at this level.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	} else {
		ui.Text(i18n.T("Brings each file to this loudness (−16 for podcasts, −19 for audiobooks, −23 for broadcast), peaks under −1 dBTP.")).
			Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	}
}

// wfExportPanel sets an Export step's folder, names and format.
func (a *app) wfExportPanel(n *workflow.Node) {
	c := ui.Current()
	t := curTheme(c)
	locked := a.wfLocked()
	id := n.ID
	ui.Field(i18n.T("Folder"), func() {
		ui.Column().Style(style.Gap(px(t, 4))).Children(func() {
			if n.P.Folder == "" {
				ui.Text(i18n.T("None: the results stay in the Results list, ready to export.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
			} else {
				ui.Text(n.P.Folder).Style(style.FontSize(px(t, 12)), style.MaxLines(2), style.Ellipsis("…"))
			}
			ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
				uiButton(i18n.T("Choose")).Key("wf-folder-" + id).Disabled(locked).OnClick(func() {
					defer a.bump()
					a.wfChooseFolder(id)
				})
				if n.P.Folder != "" {
					uiButton(i18n.T("Clear")).Key("wf-folder-clear-" + id).Disabled(locked).OnClick(func() {
						defer a.bump()
						a.wfEdit(func(w *workflow.Workflow) { w.Node(id).P.Folder = "" })
					})
				}
			})
		})
	})
	ui.Field(i18n.T("File names"), func() {
		uiTextInput(usePtr(a, &n.P.Template)).Key("wf-template-" + id).Label(i18n.T("File names")).Disabled(locked).OnChange(func() {
			a.pullPtr(&n.P.Template)
			a.wfEdit(func(*workflow.Workflow) {})
		})
	})
	ui.Text(i18n.T("Tokens: %s", strings.Join(workflow.TemplateTokens, " "))).Style(style.FontSize(px(t, 11.5)), style.TextColor(style.Palette.TextMuted))
	in := a.wfReport().In[id]
	formats := workflow.FormatsFor(in)
	if len(formats) == 0 {
		ui.Text(i18n.T("Link a step into this one to choose a format.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		return
	}
	names := make([]string, len(formats))
	for i, f := range formats {
		names[i] = wfFormatName(f)
	}
	cur := names[max(slices.Index(formats, workflow.ExportFormat(n.P.Format, in)), 0)]
	ui.Field(i18n.T("Format"), func() {
		uiSelect(localPtr(&cur), names).Key("wf-format-" + id).Label(i18n.T("Format")).Disabled(locked).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			if i := slices.Index(names, cur); i >= 0 {
				f := formats[i]
				a.wfEdit(func(w *workflow.Workflow) { w.Node(id).P.Format = f })
			}
		})
	})
}

// wfFormatName names an export format.
func wfFormatName(f string) string {
	switch f {
	case workflow.FormatWAV:
		return i18n.T("WAV (24-bit)")
	case workflow.FormatM4A:
		return i18n.T("M4A (AAC)")
	case workflow.FormatTXT:
		return i18n.T("Text (TXT)")
	case workflow.FormatSRT:
		return i18n.T("Subtitles (SRT)")
	case workflow.FormatVTT:
		return i18n.T("Subtitles (WebVTT)")
	case workflow.FormatJSON:
		return i18n.T("Transcript (JSON)")
	}
	return strings.ToUpper(f)
}
