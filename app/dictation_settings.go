package main

// Settings → Dictation: on/off, the shortcut (record one, check it
// against macOS's and AudioSmith's own, see it verified when pressed),
// toggle or hold, model, language, microphone, clean-up, vocabulary,
// typing or copying, sounds. Settings → General gains "Keep running in
// the menu bar".

import (
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/dictation"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/lang"
	"github.com/hehehai/AudioSmith/internal/llm"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// dictSettingsForm is what Settings → Dictation binds to.
type dictSettingsForm struct {
	vocab     string
	recording bool   // the shortcut recorder listens
	pending   string // the shortcut it heard
	recErr    string
	recHandle ui.Element
}

// loadDictSettingsForm sets the form from a.prefs.
func (a *app) loadDictSettingsForm() {
	a.dictSet.vocab = a.prefs.Dictation.Vocabulary
}

// dictLanguages are the languages dictation offers: Auto, then Whisper's.
func dictLanguages() (labels, codes []string) {
	labels, codes = []string{i18n.T("Auto-detect")}, []string{""}
	for _, l := range lang.All() {
		if l.Whisper {
			labels, codes = append(labels, flaggedLanguage(l)), append(codes, l.Code)
		}
	}
	return labels, codes
}

// m2SettingsChanged applies changed settings to transcription, dictation
// and writing help (shell_settings.go calls it).
func (a *app) m2SettingsChanged(old, new settings.Settings) {
	if old.Dictation.Shortcut != new.Dictation.Shortcut || old.Dictation.Enabled != new.Dictation.Enabled {
		a.applyDictShortcut()
	}
	a.applyLLM()
	a.syncLLMForm()
	if !a.dictSet.recording {
		a.loadDictSettingsForm()
	}
	if new.Transcribe.Mode != old.Transcribe.Mode {
		a.trMode = 1
		if new.Transcribe.Mode == settings.TranscribeFast {
			a.trMode = 0
		}
	}
	a.updateTray()
}

func (a *app) dictEnabledSwitch(key string) {
	switchValue(key, i18n.T("Dictation shortcut"), a.prefs.Dictation.Enabled, func(on bool) {
		a.updateSettings(func(s *settings.Settings) { s.Dictation.Enabled = on })
		a.applyDictShortcut()
	})
}

func (a *app) dictationSettings() {
	c := ui.Current()
	t := c.Theme()
	f := &a.dictSet
	d := a.prefs.Dictation
	ui.Text(i18n.T("Dictate into any app: press the shortcut, speak, and the text is typed where your cursor is. Speech stays on this Mac.")).
		Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	settingGroup("", func() {
		settingRow("dict-enabled", i18n.T("Dictation shortcut"), i18n.T("Works in every app while AudioSmith runs."), func() {
			a.dictEnabledSwitch("dict-enabled-switch")
		})
		if d.Enabled {
			settingBlock("dict-shortcut-block", func() { a.shortcutRow() })
		}
		settingRow("dict-mode", i18n.T("Mode"), i18n.T("Toggle: press once to start, again to stop. Hold: dictate while the keys are held; a quick tap keeps listening."), func() {
			modes := []string{settings.DictationToggle, settings.DictationHold}
			segmentedValue("dict-mode-seg", i18n.T("Mode"), d.Mode, modes, []string{i18n.T("Toggle"), i18n.T("Hold")}, func(m string) {
				a.updateSettings(func(s *settings.Settings) { s.Dictation.Mode = m })
			})
		})

	})
	settingGroup(i18n.T("Speech recognition"), func() {
		e := a.dictModel()
		desc := i18n.T("%s answers fastest; %s covers the other languages.", modelRef(catalog.Builtin().STTFor("", false)), modelRef(catalog.Builtin().STTFor("", true)))
		if ready, known := a.modelOnDisk(e); known && !ready {
			desc = i18n.T("%s is not downloaded yet.", modelRef(e))
		}
		settingRowNote("dict-model", i18n.T("Model"), desc, func() {
			modelSelect("dict-model-select", e, sttEntries(), i18n.T("Model"), px(t, 260), func(x catalog.Entry) {
				id := x.ID
				a.updateSettings(func(s *settings.Settings) { s.Dictation.Model = id })
				a.bump()
			})
			if ready, known := a.modelOnDisk(e); known && !ready {
				m := a.model(e)
				label := i18n.T("Download")
				if m.downloading {
					label = i18n.T("Downloading…")
				}
				ui.Button(label).Key("dict-model-download").Disabled(m.downloading).OnClick(func() {
					defer a.bump()
					a.download(e)
				})
			}
		})
		settingRow("dict-lang", i18n.T("Language"), i18n.T("Choosing your language makes short dictations more accurate."), func() {
			labels, codes := dictLanguages()
			selectValue("dict-lang-select", i18n.T("Language"), d.Language, codes, labels, func(code string) {
				a.updateSettings(func(s *settings.Settings) { s.Dictation.Language = code })
			}).Style(style.Width(px(t, 260)))
		})
		settingRow("dict-device", i18n.T("Microphone"), "", func() {
			a.loadDevices()
			a.deviceSelect("dict-device-select", i18n.T("Microphone"), d.Device, func(id string) {
				a.updateSettings(func(s *settings.Settings) { s.Dictation.Device = id })
			}).Style(style.Width(px(t, 260)))
		})
		// Shared by every recording, not only dictation (mic_aec.go).
		settingRow("rec-aec", i18n.T("Echo cancellation"), echoSettingHint(), func() {
			a.echoSwitch("rec-aec-switch", false)
		})
		n := utf8.RuneCountInString(f.vocab)
		settingRow("dict-vocab", i18n.T("Vocabulary"), i18n.T("Names and terms to expect, separated by commas or lines; clean-up keeps them."), func() {})
		settingFoot("dict-vocab-foot", func() { a.vocabField(n) })
	})
	a.dictTextSettings()
}

// vocabField is the vocabulary's text area, its count and Save.
func (a *app) vocabField(n int) {
	c := ui.Current()
	t := curTheme(c)
	f := &a.dictSet
	d := a.prefs.Dictation
	ui.TextArea(usePtr(a, &f.vocab)).Lines(2, 5).Placeholder(i18n.T("AudioSmith, MLX, Kubernetes, Ana Lucía")).Key("dict-vocab-area").Label(i18n.T("Vocabulary"))
	ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
		color := style.Palette.TextMuted
		if n > settings.MaxVocabulary {
			color = style.Palette.Danger
		}
		ui.Text(i18n.T("%d / %d characters", n, settings.MaxVocabulary)).Style(style.FontSize(px(t, 11)), style.TextColor(color), style.Grow(1))
		ui.Button(i18n.T("Save")).Key("dict-vocab-save").Disabled(f.vocab == d.Vocabulary || n > settings.MaxVocabulary).OnClick(func() {
			defer a.bump()
			v := f.vocab
			a.updateSettings(func(s *settings.Settings) { s.Dictation.Vocabulary = v })
			a.toast(i18n.T("Vocabulary saved"))
		})
	})
}

// dictTextSettings is Dictation's Text group: clean-up, the result,
// sounds, Try it.
func (a *app) dictTextSettings() {
	c := ui.Current()
	t := c.Theme()
	d := a.prefs.Dictation
	settingGroup(i18n.T("Text"), func() {
		ok, who := a.llmAvailable()
		cleanDesc := i18n.T("No language model: only the built-in polish runs. Set one up in Writing help.")
		if ok {
			cleanDesc = i18n.T("%s removes fillers and applies self-corrections; after 4 seconds the polished text is used instead.", who)
		}
		settingRowNote("dict-cleanup", i18n.T("Clean up with a language model"), cleanDesc, func() {
			switchValue("dict-cleanup-switch", i18n.T("Clean up with a language model"), d.Cleanup, func(on bool) {
				a.updateSettings(func(s *settings.Settings) { s.Dictation.Cleanup = on })
				if on {
					a.warmLocalLLM(llm.SkillDictationCleanup) // local_llm_warm.go
				}
			})
			if !ok {
				ui.Button(i18n.T("Writing help")).Key("dict-writing").OnClick(a.navAction("/settings/writing"))
			}
		})
		outDesc := i18n.T("Typing uses the clipboard and ⌘V, then puts back what you had copied. It needs Accessibility.")
		if !a.dictSys.AccessibilityTrusted() {
			outDesc = i18n.T("Typing needs Accessibility (Settings → Dictation): until then the text is copied.")
		}
		settingRowNote("dict-output", i18n.T("Result"), outDesc, func() {
			outputs := []string{settings.OutputPaste, settings.OutputCopy}
			segmentedValue("dict-output-seg", i18n.T("Result"), d.Output, outputs, []string{i18n.T("Type it"), i18n.T("Copy only")}, func(o string) {
				a.updateSettings(func(s *settings.Settings) { s.Dictation.Output = o })
			})
		})
		settingRow("dict-sounds", i18n.T("Sounds"), i18n.T("A sound when listening starts and stops, and when something goes wrong. Choosing a sound plays it."), func() {
			switchValue("dict-sounds-switch", i18n.T("Sounds"), d.Sounds, func(on bool) {
				a.updateSettings(func(s *settings.Settings) { s.Dictation.Sounds = on })
			})
		})
		if d.Sounds {
			a.dictSoundRows()
		}
		settingRow("dict-try", i18n.T("Try it"), i18n.T("Dictates here: the text is copied, since AudioSmith is in front."), func() {
			label := i18n.T("Start dictation")
			if s := a.dict; s != nil && (s.phase == dictStarting || s.phase == dictListening) {
				label = i18n.T("Stop dictation")
			}
			ui.Button(label).Key("dict-try-button").OnClick(a.uiAction((*app).dictToggle))
		})
		settingFoot("dict-not-yet", func() {
			ui.Text(i18n.T("Not yet: live text while you speak.")).
				Style(style.FontSize(px(t, fsMicro)), style.TextColor(style.Palette.TextMuted))
		})
	})
}

// shortcutRow shows the shortcut, its state, and the recorder.
func (a *app) shortcutRow() {
	c := ui.Current()
	t := curTheme(c)
	f := &a.dictSet
	d := a.prefs.Dictation
	status, color := i18n.T("Press it anywhere to check it works."), style.Palette.TextMuted
	switch {
	case a.dictRegErr != "":
		status, color = a.dictRegErr, style.Palette.Danger
	case a.dictVerified:
		status, color = i18n.T("Verified: it works on this Mac."), style.Palette.Success
	case a.dictKeys == nil:
		status = i18n.T("It is registered when AudioSmith runs.")
	}
	ui.Row().Key("dict-shortcut").Style(style.Gap(px(t, 16)), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2))).Children(func() {
			ui.Text(dictation.GlyphsOf(d.Shortcut)).Style(style.FontSize(px(t, 15)), style.FontWeight(style.Bold))
			ui.Text(status).Key("dict-shortcut-status").Style(style.FontSize(px(t, 12)), style.TextColor(color))
		})
		rec := ui.ButtonBase().Key("dict-record").Style(style.Padding(px(t, 5), px(t, 12)), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).
			Label(i18n.T("Record a shortcut")).Ref(&f.recHandle)
		if f.recording {
			rec.Style(style.BorderWidth(2), style.BorderColor(style.Palette.Accent)).AutoFocus().OnKey(a.recordKey)
		}
		rec.OnClick(func() {
			if !f.recording {
				a.startShortcutRecording()
				a.bump()
			}
		})
		rec.Children(func() {
			label := i18n.T("Record a shortcut")
			switch {
			case f.recording && f.pending != "":
				label = dictation.GlyphsOf(f.pending)
			case f.recording:
				label = i18n.T("Press keys…")
			}
			ui.Text(label)
		})
		if f.recording {
			primaryButton(i18n.T("Save")).Disabled(f.pending == "").OnClick(func() {
				a.saveShortcut(f.pending)
				a.bump()
			})
			ui.Button(i18n.T("Cancel")).Key("dict-record-cancel").OnClick(func() {
				a.stopShortcutRecording()
				a.bump()
			})
		} else {
			ui.Button(i18n.T("Reset")).Key("dict-reset").Tooltip(dictation.GlyphsOf(settings.DefaultShortcut)).
				Disabled(d.Shortcut == settings.DefaultShortcut).OnClick(func() {
				a.saveShortcut(settings.DefaultShortcut)
				a.bump()
			})
		}
	})
	if f.recording {
		hint := i18n.T("Press the keys together, e.g. ⌥Space or ⌃⇧D. Esc cancels.")
		col := style.Palette.TextMuted
		if f.recErr != "" {
			hint, col = f.recErr, style.Palette.Danger
		} else if f.pending != "" {
			if s, err := dictation.ParseShortcut(f.pending); err == nil {
				if cs := dictation.Conflicts(s, appShortcuts()); len(cs) > 0 {
					hint, col = conflictText(cs[0]), style.Palette.Warning
				} else if hits := a.shortcutUsedBy(f.pending); len(hits) > 0 {
					hint, col = usedByText(hits), style.Palette.Warning // another ActNow app's (family_coord.go)
				}
			}
		}
		ui.Text(hint).Key("dict-record-hint").Style(style.FontSize(px(t, 12)), style.TextColor(col))
	} else {
		a.familyShortcutWarnings() // family_coord.go
	}
}

// m2GeneralSettings adds M2's rows to Settings → General.
func (a *app) m2GeneralSettings() {
	settingRow("close-tray", i18n.T("Keep running in the menu bar"), i18n.T("Closing the window keeps AudioSmith in the menu bar, so dictation keeps working."), func() {
		switchValue("close-tray-switch", i18n.T("Keep running in the menu bar"), a.prefs.General.CloseToTray, func(on bool) {
			a.updateSettings(func(s *settings.Settings) { s.General.CloseToTray = on })
		})
	})
}
