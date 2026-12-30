package main

// The Studio's inspector (thread #42, phase C): what most takes need —
// the model, the voice, the speed — and, folded under 「高级」, the rest
// (sampling, refinement, seed, output options), pre-filled with the
// model's recommended settings (studio_presets.go). The generate bar says
// which model and voice will speak.

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// studioInspectorState is the inspector's view state.
type studioInspectorState struct {
	refTranscribing string // the reference clip being transcribed ("" = none)
}

func (a *app) inspector() {
	c := ui.Current()
	t := curTheme(c)
	p := a.preset()
	custom := a.modelLabel == catalog.CustomLabel

	// The voice first (0.5 F3): what most takes change.
	a.studioVoiceField(p)
	if p.IsExternal() {
		a.characterNotes() // voicevox_view.go: the character's terms and credit
	}
	if studioNeedsDescription(p) && !a.studioUsesSavedVoice(p) {
		ui.Field(i18n.T("Voice description"), func() {
			uiTextArea(usePtr(a, &a.voice)).Lines(2, 5).Placeholder(i18n.T("e.g. a calm, warm female narrator, mid-thirties")).Key("description").
				Label(i18n.T("Voice description"))
		})
	}
	// What the model is for, then what it is (family, quantisation,
	// size, licence: thread #45 keeps them out of the picker's text).
	about := p.Description()
	if p.ID != "custom" {
		about += "\n\n" + p.TechnicalSummary()
	}
	ui.Column().Style(mygostyle.Gap(px(t, 6))).Children(func() {
		ui.Row().Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Text(i18n.T("Model")).Style(mygostyle.FontWeight(600), mygostyle.Grow(1))
			infoTip(about)
		})
		a.modelPicker("model", catalog.WorkflowStudio, p, func(e catalog.Entry) {
			if e.ID == "custom" {
				a.modelLabel = catalog.CustomLabel
			} else {
				a.modelLabel = e.Label
			}
			a.modelChanged()
		}, pickerOpts{Custom: true, Row: true, Langs: []string{a.studioScriptLang()}, Characters: true})
		if custom {
			uiTextInput(usePtr(a, &a.customRepo)).Placeholder("owner/model-name").Key("repo").Label(i18n.T("Repo"))
		}
		if !p.Licence.Commercial {
			caption(i18n.T("Non-commercial use only")).Style(mygostyle.TextColor(mygostyle.Palette.Warning)).Tooltip(p.Licence.Name)
		}
	})
	if p.Has(catalog.CapSpeed) {
		a.speedField()
	}
	ui.Column().Style(mygostyle.Gap(px(t, sp1))).Children(func() {
		a.settingsRows(p)
	})
	ui.Divider()
	a.advancedSection("studio", a.studioChanges(), false, a.restoreRecommended, func() { a.studioAdvanced(p) })
}

// studioNeedsDescription: the model speaks a voice made from a
// description and has neither speakers nor cloning (Qwen3-TTS
// VoiceDesign), so the description is the voice.
func studioNeedsDescription(e catalog.Entry) bool {
	return e.Has(catalog.CapDesign) && len(e.Voices) == 0 && !e.Has(catalog.CapClone)
}

// splitVoice splits the voice field into a built-in speaker of ids and
// the style after it ("Vivian, calm and warm" → "Vivian", "calm and
// warm"); speaker is "" when the field names none.
func splitVoice(voice string, ids []string) (speaker, style string) {
	voice = strings.TrimSpace(voice)
	for _, id := range ids {
		if rest, ok := strings.CutPrefix(voice, id); ok && (rest == "" || strings.HasPrefix(rest, ",")) {
			return id, strings.TrimSpace(strings.TrimPrefix(rest, ","))
		}
	}
	return "", voice
}

// joinVoice is the voice field for a speaker and a style.
func joinVoice(speaker, style string) string {
	style = strings.TrimSpace(style)
	switch {
	case speaker == "":
		return style
	case style == "":
		return speaker
	}
	return speaker + ", " + style
}

// studioVoiceLabel names the Studio's voice for model e.
func (a *app) studioVoiceLabel(e catalog.Entry) string {
	if e.IsExternal() {
		return a.characterLabel(a.studioCharacterVoice())
	}
	if v := a.findVoice(a.studioVoice); v != nil {
		return v.Name
	}
	if a.studioClip != nil && e.Has(catalog.CapClone) {
		return i18n.T("Unsaved clip: %s", a.studioClip.Name)
	}
	if e.Has(catalog.CapClone) && strings.TrimSpace(a.refAudio) != "" {
		return i18n.T("Clip: %s", filepath.Base(a.refAudio))
	}
	if sp, _ := splitVoice(a.voice, e.AllVoiceIDs()); sp != "" {
		return sp
	}
	return i18n.T("Model default")
}

// studioVoiceField is the voice: one list of the model's speakers, the
// saved voices it can speak with, a clip to clone (models that clone)
// and Manage voices…; under it, what the choice needs saying.
func (a *app) studioVoiceField(e catalog.Entry) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Column().Key("voice-field").Style(mygostyle.Gap(px(t, 6))).Children(func() {
		a.voiceHeader()
		a.studioVoicePicker(e)

		switch v := a.findVoice(a.studioVoice); {
		case v != nil:
			ui.Row().Key("studio-voice-info").Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
				col := k.Text2
				text := voiceKindLabel(v)
				if ok, why := voiceUsable(v, e); !ok {
					col, text = mygostyle.Palette.Warning, why
				}
				caption(text).Style(mygostyle.TextColor(col), mygostyle.Grow(1), mygostyle.MinWidth(0))
				if ok, _ := voiceUsable(v, e); !ok && canMakePortable(v) && e.Has(catalog.CapClone) {
					ghostButton(i18n.T("Make portable")).Tooltip(i18n.T("Save an approximate clone of this voice that models that clone can speak with")).OnClick(func() {
						defer a.bump()
						a.makePortable(v)
					})
				} else {
					ghostButton(i18n.T("Edit")).Key("voice-edit").OnClick(func() {
						a.openVoiceEditor(v.ID)
						a.bump()
					})
				}
			})
		case e.Has(catalog.CapClone) && a.studioClip == nil && strings.TrimSpace(a.refAudio) != "":
			ui.Row().Key("ref-clip").Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
				text := i18n.T("Cloned from this clip; its transcript is under Advanced.")
				if a.inspectorUI.refTranscribing == a.refAudio {
					text = i18n.T("Transcribing the clip…")
				}
				caption(text).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
				iconButton(icons.Close, i18n.T("Clear")).Tooltip(i18n.T("Stop cloning this clip")).OnClick(func() {
					defer a.bump()
					a.refAudio, a.refText = "", ""
				})
			})
		case e.NeedsReference && !a.studioUsesSavedVoice(e):
			caption(i18n.T("Required: %s only clones voices.", modelRef(e))).Style(mygostyle.TextColor(mygostyle.Palette.Warning))
		}
	})
}

// studioAdvanced are the Studio's 「高级」 controls, those the model takes.
func (a *app) studioAdvanced(p catalog.Entry) {
	c := ui.Current()
	t := curTheme(c)
	if p.IsExternal() {
		a.characterAdvanced() // voicevox_view.go
	}
	saved := a.studioUsesSavedVoice(p)
	if services.CloneTakesInstruct(capNames(p)) && (saved || strings.TrimSpace(a.refAudio) != "") {
		// VoxCPM2 (thread #165): the clone keeps its voice and takes how to
		// say this take; cloneDelivery adds it after the voice's own style.
		fieldInfo(i18n.T("Delivery"), i18n.T("How the cloned voice says this take, in a few words: “a little faster, cheerful”, “whispering”."), func() {
			uiTextInput(usePtr(a, &a.voice)).Placeholder(i18n.T("e.g. a little faster, cheerful")).Key("clone-delivery").Label(i18n.T("Delivery"))
		})
	} else if p.Has(catalog.CapVoiceStyle) && !studioNeedsDescription(p) && !saved {
		if ids := p.AllVoiceIDs(); len(ids) > 0 {
			speaker, style := splitVoice(a.voice, ids)
			fieldInfo(i18n.T("Style"), i18n.T("How the speaker sounds, in a few words: “calm and warm”, “excited”."), func() {
				uiTextInput(localPtr(&style)).Placeholder(i18n.T("e.g. calm and warm")).Key("style").Label(i18n.T("Style")).OnChange(func() {
					a.pullPtr(&style)
					a.voice = joinVoice(speaker, style)
				})
			})
		} else {
			ui.Field(i18n.T("Voice description"), func() {
				uiTextArea(usePtr(a, &a.voice)).Lines(1, 4).Placeholder(i18n.T("Optional: describe the voice to make")).Key("description").Label(i18n.T("Voice description"))
			})
		}
	}
	if p.ID == "custom" && !saved {
		ui.Field(i18n.T("Voice"), func() {
			uiTextInput(usePtr(a, &a.voice)).Placeholder(i18n.T("Model default")).Key("custom-voice").Label(i18n.T("Voice"))
		})
	}
	if p.Has(catalog.CapClone) && strings.TrimSpace(a.refAudio) != "" && !saved && a.studioClip == nil {
		ui.Field(i18n.T("Reference transcript"), func() {
			uiTextArea(usePtr(a, &a.refText)).Lines(2, 4).Placeholder(i18n.T("What the reference clip says")).Key("ref-text").Label(i18n.T("Reference transcript"))
		})
	}
	if p.Has(catalog.CapDuration) {
		fieldInfo(i18n.T("Duration (seconds, 0 = natural)"), i18n.T("A duration overrides the speed."), func() {
			numberInput(usePtr(a, &a.duration), 0, 600, 0.5, numOpts{Label: i18n.T("Duration")})
		})
	}
	if a.traits().Steps {
		tiers := tierSteps(a.recommended())
		tier := slices.Index(tiers, a.shownSteps())
		fieldInfo(i18n.T("Voice refinement"), i18n.T("More steps sound cleaner and take longer."), func() {
			tierSig := ui.NewSignal(tier)
			segmentedFit(tierSig, i18n.T("Fast"), i18n.T("Balanced"), i18n.T("Quality")).Key("steps-tier").Label(i18n.T("Voice refinement")).OnChange(func() {
				if idx := tierSig.Peek(); idx >= 0 && idx < len(tiers) {
					a.steps = tiers[idx]
					a.bump()
				}
			})
		})
	}
	rec := a.recommended()
	if p.Has(catalog.CapGuidance) {
		g := shown(a.guidance, rec.Guidance, 2)
		gSig := localPtr(&g)
		ui.Column().Style(mygostyle.Gap(px(t, 4))).Children(func() {
			ui.Text(func() string { return i18n.T("Prompt guidance  %.1f", gSig.Get()) }).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.TextColor(tok(t).Text2))
			snapped(ui.Slider(gSig, 1, 4).Key("guidance").Label(i18n.T("Prompt guidance")), &g, 0.1).OnChange(func() {
				a.guidance = gSig.Peek()
			})
		})
	}
	if p.Has(catalog.CapSampling) {
		temp, topP := shown(a.temperature, rec.Temperature, 0.9), shown(a.topP, rec.TopP, 1)
		tempSig := localPtr(&temp)
		ui.Column().Style(mygostyle.Gap(px(t, 4))).Children(func() {
			ui.Text(func() string { return i18n.T("Temperature  %.2f", tempSig.Get()) }).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.TextColor(tok(t).Text2))
			snapped(ui.Slider(tempSig, 0.05, 1.5).Key("temperature").Label(i18n.T("Temperature")), &temp, 0.05).OnChange(func() {
				a.temperature = tempSig.Peek()
			})
		})
		topPSig := localPtr(&topP)
		ui.Column().Style(mygostyle.Gap(px(t, 4))).Children(func() {
			ui.Text(func() string { return i18n.T("Top P  %.2f", topPSig.Get()) }).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.TextColor(tok(t).Text2))
			snapped(ui.Slider(topPSig, 0.05, 1).Key("topp").Label(i18n.T("Top P")), &topP, 0.05).OnChange(func() {
				a.topP = topPSig.Peek()
			})
		})
	}
	formRow("seed-pin-row", i18n.T("Pin the seed"), i18n.T("The same seed and settings make the same take."), func() {
		ui.Switch(usePtr(a, &a.seedPinned), "").Key("seed-pin").Label(i18n.T("Pin the seed"))
	})
	if a.seedPinned {
		ui.Row().Style(mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center)).Children(func() {
			numberInput(usePtr(a, &a.seed), 1, 1<<31-1, 1, numOpts{Label: i18n.T("Seed"), Grow: true})
			iconButton(icons.Refresh, i18n.T("New seed")).OnClick(func() {
				defer a.bump()
				a.newSeed()
			})
		})
	}
	formRow("normalize-row", i18n.T("Read numbers as words"), i18n.T("Numbers, times, dates, money and abbreviations, before the model reads them."), func() {
		ui.Switch(usePtr(a, &a.normalize), "").Key("normalize").Label(i18n.T("Read numbers as words"))
	})
	formRow("even-out-row", i18n.T("Even out volume"), i18n.T("Levels the take to −18 LUFS without EQ or compression."), func() {
		ui.Switch(usePtr(a, &a.evenOut), "").Key("even-out").Label(i18n.T("Even out volume"))
	})
	formRow("align-words-row", i18n.T("Word-level timestamps"), i18n.T("Automatically align every word after generating audio, for read-along preview and subtitle/timestamp export."), func() {
		ui.Switch(usePtr(a, &a.alignWords), "").Key("align-words").Label(i18n.T("Word-level timestamps"))
	})
	if a.alignWords && p.Family != "neutts_mini" {
		if e, ok := catalog.Builtin().ByID(catalog.DefaultAlign); ok {
			if ready, known := a.modelOnDisk(e); known && !ready {
				m := a.model(e)
				dl := i18n.T("Download")
				if m.downloading {
					dl = i18n.T("Downloading…")
				}
				ui.Row().Key("align-words-need").Style(mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center)).Children(func() {
					caption(i18n.T("Needs %s", modelRef(e))).Style(mygostyle.TextColor(mygostyle.Palette.Warning), mygostyle.Grow(1), mygostyle.MinWidth(0))
					ghostIconButton(icons.DownloadMinimalistic, dl).Key("studio-align-download").Label(dl).Disabled(m.downloading).OnClick(func() {
						defer a.bump()
						a.download(e)
					})
				})
			}
		}
	}
}

// studioSummary is the generate bar's caption: the model and the voice
// that will speak, the speed, how many settings differ from the
// recommended ones. A click shows the panel's settings.
func (a *app) studioSummary() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	p := a.preset()
	parts := []string{p.DisplayName(), a.studioVoiceLabel(p)}
	if p.ID == "custom" {
		parts[0] = catalog.ShortRepo(p.Repo)
	}
	if p.Has(catalog.CapSpeed) && a.speed > 0 && a.speed != 1 {
		parts = append(parts, strconv.FormatFloat(a.speed, 'f', 2, 64)+"×")
	}
	changes := slices.DeleteFunc(a.studioChanges(), func(s string) bool { return s == i18n.T("Speed") })
	if len(changes) > 0 {
		parts = append(parts, changesLabel(changes))
	}
	text := strings.Join(parts, " · ")
	b := ghostBase().Style(mygostyle.Padding(px(t, 4), px(t, 6)), mygostyle.MinWidth(0), mygostyle.Shrink(1)).Label(text).Tooltip(i18n.T("Model and voice: change them in Settings"))
	b.Children(func() {
		ui.Text(text).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.TextColor(k.Text2), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"), mygostyle.MinWidth(0))
	})
	b.OnClick(func() {
		defer a.bump()
		a.showStudioPanel(studioTabSettings)
	})
}

// transcribeRef fills the reference transcript of a clip just chosen, in
// the background, if the user has not typed one meanwhile.
func (a *app) transcribeRef(path string) {
	if strings.TrimSpace(a.refText) != "" {
		return
	}
	a.inspectorUI.refTranscribing = path
	a.transcribeClip(path, "", func(text string, err error) {
		a.post(func() {
			if a.inspectorUI.refTranscribing == path {
				a.inspectorUI.refTranscribing = ""
			}
			if err == nil && a.refAudio == path && strings.TrimSpace(a.refText) == "" {
				a.refText = text
			}
		})
	})
}
