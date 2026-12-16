package main

// A saved voice's detail (0.5 F4: the panel of voice_detail.go; before,
// the profile editor): name, transcript, style, language and tags; the
// portrait; the reference (play, replace); 「试一句」 with a lock to the
// take it makes; the ownership statement; where the voice was used;
// export.

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// voiceEdit is the editor's state for one voice.
type voiceEdit struct {
	id   string
	orig core.Voice // as stored when last loaded or saved

	name, transcript, style, language, tags string

	usage  *core.VoiceUsage
	saving bool

	trySet   bool // tryText was set (the voice's language's line at first)
	tryText  string
	tryModel string // catalogue label

	unlockOpen, revokeOpen bool
	consentOpen            bool
	consent                micState

	exportOpen    bool
	exportRef     bool
	exportLicence string
}

func newVoiceEdit(v core.Voice) *voiceEdit {
	e := &voiceEdit{id: v.ID, exportRef: true}
	e.load(v)
	return e
}

func (e *voiceEdit) load(v core.Voice) {
	e.orig = v
	e.name, e.transcript, e.style, e.language = v.Name, v.RefText, v.Style, v.Language
	e.tags = strings.Join(v.Tags, ", ")
}

// refresh takes a newer stored profile, keeping the fields being edited.
func (e *voiceEdit) refresh(v core.Voice) {
	old := e.orig
	keep := func(cur *string, was, now string) {
		if *cur == was {
			*cur = now
		}
	}
	keep(&e.name, old.Name, v.Name)
	keep(&e.transcript, old.RefText, v.RefText)
	keep(&e.style, old.Style, v.Style)
	keep(&e.language, old.Language, v.Language)
	keep(&e.tags, strings.Join(old.Tags, ", "), strings.Join(v.Tags, ", "))
	e.orig = v
}

// edited is the profile with the editor's fields.
func (e *voiceEdit) edited() core.Voice {
	v := e.orig
	v.Name, v.RefText, v.Style, v.Language = strings.TrimSpace(e.name), strings.TrimSpace(e.transcript), strings.TrimSpace(e.style), strings.TrimSpace(e.language)
	v.Tags = nil
	for _, tag := range strings.FieldsFunc(e.tags, func(r rune) bool { return r == ',' || r == '，' }) {
		if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(v.Tags, tag) {
			v.Tags = append(v.Tags, tag)
		}
	}
	return v
}

func (e *voiceEdit) dirty() bool {
	v, o := e.edited(), e.orig
	return v.Name != o.Name || v.RefText != o.RefText || v.Style != o.Style || v.Language != o.Language || !slices.Equal(v.Tags, o.Tags)
}

// loadUsage reads where a voice was used.
func (a *app) loadUsage(id string) {
	svc := a.lib.svc.Voices
	a.background(func() {
		u, err := svc.Usage(context.Background(), id)
		a.post(func() {
			if err == nil && a.edit != nil && a.edit.id == id {
				a.edit.usage = &u
			}
		})
	})
}

// saveVoiceEdit saves the editor's fields.
func (a *app) saveVoiceEdit() {
	e := a.edit
	if e == nil || e.saving {
		return
	}
	v := e.edited()
	if v.Name == "" {
		a.toast(i18n.T("Give the voice a name."))
		return
	}
	e.saving = true
	svc := a.lib.svc.Voices
	a.background(func() {
		saved, err := svc.Save(context.Background(), v)
		a.post(func() {
			if a.edit == e {
				e.saving = false
			}
			if err != nil {
				a.toastWarn(i18n.T("Could not save the voice profile: %v", err))
				return
			}
			if a.edit == e {
				e.load(saved)
			}
			a.toast(i18n.T("Saved"))
		})
	})
}

// voiceAction runs a change of a voice's files in the background and
// reports it.
func (a *app) voiceAction(fn func(ctx context.Context, svc core.VoiceService) (core.Voice, error), ok string) {
	svc := a.lib.svc.Voices
	a.background(func() {
		_, err := fn(context.Background(), svc)
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not change the voice: %v", err))
				return
			}
			if ok != "" {
				a.toast(ok)
			}
		})
	})
}

// setVoicePortrait makes an image a saved voice's portrait.
func (a *app) setVoicePortrait(id, path string) {
	a.background(func() {
		png, err := portraitPNG(path)
		a.post(func() {
			if err != nil {
				a.toastWarn(portraitErrorText(err))
				return
			}
			v := a.findVoice(id)
			if v == nil {
				return
			}
			cur := *v
			a.voiceAction(func(ctx context.Context, svc core.VoiceService) (core.Voice, error) {
				return svc.SaveFiles(ctx, cur, core.VoiceFiles{Portrait: png})
			}, "")
		})
	})
}

// consentStatement is the statement a user reads to verify a voice is theirs.
func consentStatement() string {
	return i18n.T("I confirm that this voice is my own, and I consent to AudioSmith cloning it on my behalf.")
}

// voiceEditor is a saved voice's detail (voice_detail.go): its head,
// the preview, the hand-offs, 「试一句」, then the reference, settings,
// where it is used, the lock, ownership and export, and Delete.
func (a *app) voiceEditor() {
	c := ui.Current()
	t := c.Theme()
	e := a.edit
	v := a.findVoice(e.id)
	if v == nil {
		return
	}
	if e.consent.phase != "" {
		a.refreshAfter(100 * time.Millisecond)
	}
	ui.Column().Key("editor-"+v.ID).Style(s.Padding(px(t, panelPad)), s.Gap(px(t, sp3))).Children(func() {
		id := v.ID
		desc := firstOf(v.Style, v.Design)
		detailHead(v.Name, voiceKindLabel(v)+" · "+i18n.DateTime(v.CreatedAt), desc, v.Tags, func() {
			a.portraitPicker("editor-portrait", v.ID, v.Name, detailAvatarD, a.portrait(v), a.savedPlaying(v), func(p string) { a.setVoicePortrait(id, p) }, func() {
				cur := *v
				a.voiceAction(func(ctx context.Context, svc core.VoiceService) (core.Voice, error) {
					return svc.SaveFiles(ctx, cur, core.VoiceFiles{RemovePortrait: true})
				}, "")
			})
		}, func() { voiceBadges(v) }, func() { a.voiceRowMenu(v, i18n.T("More actions for %s", v.Name)) }, a.dismissPanel("voice-editor"))
		a.editorAudio(v)
		handoffRow("editor-handoffs", func() {
			use := primaryButton
			if e.dirty() {
				use = ui.Button // Save is the primary while there are changes
			}
			use(i18n.T("Use in Text to speech")).Key("editor-studio").OnClick(func() {
				defer a.bump()
				a.useVoiceInStudio(v)
			})
		}, func() {
			uiButton(i18n.T("Use as a story character")).Key("editor-stories").OnClick(func() {
				defer a.bump()
				a.useVoiceInStories(v)
			})
			uiButton(i18n.T("Narrate an audiobook")).Key("editor-book").OnClick(func() {
				defer a.bump()
				a.useVoiceInAudiobook(v)
			})
		})
		a.editorTry(v)
		if v.Kind == core.VoiceCloned || v.Kind == core.VoiceDesigned && !v.Locked {
			detailSection("editor-ref-sec", i18n.T("Reference"), func() {
				a.editorReference(v) // voice_editor_ref.go (#83)
				if v.Kind == core.VoiceCloned && v.RefCheck == nil && v.RefOriginal == "" {
					caption(i18n.T("Not checked: it was saved before the reference checker."))
				}
			})
		}
		detailSection("editor-settings", i18n.T("Settings"), func() {
			a.editorFields(v)
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				if e.dirty() {
					primaryButton(i18n.T("Save")).Disabled(e.saving).OnClick(func() {
						defer a.bump()
						a.saveVoiceEdit()
					})
				} else {
					uiButton(i18n.T("Save")).Key("editor-save").Disabled(true)
				}
			})
		})
		a.editorUsage(v)
		a.editorLock(v)
		a.editorConsent(v)
		a.editorExport(v)
		ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center), s.BorderColor(tok(t).Line), s.BorderWidth(1, 0, 0, 0), s.Padding(px(t, sp2), 0, 0)).Children(func() {
			ghostIconButton(icons.TrashBinMinimalistic, i18n.T("Delete")).Label(i18n.T("Delete")).OnClick(func() {
				defer a.bump()
				a.askDeleteVoice(v.ID)
			})
			ui.Spacer()
			ghostIconButton(icons.Copy, i18n.T("Duplicate")).Label(i18n.T("Duplicate")).OnClick(func() {
				defer a.bump()
				a.duplicateVoice(v.ID)
			})
		})
	})
	a.editorAlerts(v)
}

// editorAudio is the large preview: the voice's sample or reference (a
// built-in speaker's clip), and Replace / Open in Design.
func (a *app) editorAudio(v *core.Voice) {
	what := i18n.T("Reference clip")
	line := v.RefText
	switch {
	case v.Locked && v.Sample != "":
		what, line = i18n.T("Locked take"), v.SampleText
	case v.Kind == core.VoiceDesigned && v.Sample != "":
		what, line = i18n.T("Voice sample"), v.SampleText
	case v.Kind == core.VoiceDesigned:
		what = i18n.T("No sample yet")
	case v.Kind == core.VoiceBuiltin:
		what, line = i18n.T("Preview"), v.Speaker
	}
	if v.Kind == core.VoiceCloned && !v.Locked && v.RefSeconds > 0 {
		what += " · " + i18n.T("%.1f s", v.RefSeconds)
	}
	busy := ""
	if j := a.voiceJob("sample", v.ID); j.running() {
		busy = j.status
	}
	detailPlayer("editor-audio", "editor-play", a.savedPlaying(v), what, line, busy, func() { a.previewSaved(v) }, func() {
		if v.Kind == core.VoiceCloned {
			iconButton(icons.UploadMinimalistic, i18n.T("Replace reference")).Key("replace-ref").OnClick(func() {
				defer a.bump()
				a.startClone(v.ID)
			})
		}
		if v.Kind == core.VoiceDesigned {
			iconButton(icons.MagicStick3, i18n.T("Open in Design")).Key("open-design").OnClick(func() {
				defer a.bump()
				a.openDesignFor(v)
			})
		}
	})
	if j := a.voiceJob("sample", v.ID); j != nil && j.err != "" {
		statusMark(icons.DangerCircle, s.Palette.Danger, j.err).Tooltip(j.err)
	}
}

func (a *app) editorFields(v *core.Voice) {
	c := ui.Current()
	e := a.edit
	ui.Field(i18n.T("Profile name"), func() {
		uiTextInput(usePtr(a, &e.name)).Key("editor-name").Label(i18n.T("Profile name"))
	})
	if v.Kind == core.VoiceCloned {
		ui.Field(i18n.T("Transcript"), func() {
			uiTextArea(usePtr(a, &e.transcript)).Lines(2, 5).
				Placeholder(i18n.T("(Optional) What the clip says. Leave it empty to let the engine listen.")).Key("editor-transcript").
				Label(i18n.T("Transcript"))
		})
		a.styleField("editor-style", &e.style)
	} else if v.Design != "" {
		ui.Field(i18n.T("Description"), func() {
			ui.Text(v.Design).Style(s.FontSize(px(curTheme(c), 12))).Selectable()
		})
	}
	ui.Field(i18n.T("Language"), func() {
		uiAutocomplete(usePtr(a, &e.language), voiceLanguages()).Placeholder(i18n.T("Auto")).Key("editor-language").Label(i18n.T("Language"))
	})
	ui.Field(i18n.T("Tags"), func() {
		uiTextInput(usePtr(a, &e.tags)).Placeholder(i18n.T("e.g. narration, warm")).Key("editor-tags").Label(i18n.T("Tags"))
	})
}

// tryModels are the models the voice can be tried with.
func tryModels(v *core.Voice) []catalog.Entry {
	var out []catalog.Entry
	for _, e := range voiceCatalog().ForTask(catalog.TaskTTS) {
		if ok, _ := voiceUsable(v, e); ok && v.Kind != core.VoiceBuiltin {
			out = append(out, e)
		}
	}
	return out
}

// editorTry is "Try this voice": a phrase, a model, a take; the take can
// become the voice's locked identity.
func (a *app) editorTry(v *core.Voice) {
	c := ui.Current()
	t := curTheme(c)
	e := a.edit
	if !e.trySet {
		e.tryText, e.trySet = tryLine(v.Language), true
	}
	detailSection("editor-try", i18n.T("Try a line"), func() {
		ms := tryModels(v)
		if len(ms) == 0 {
			caption(i18n.T("No model can speak with this voice."))
			return
		}
		labels := make([]string, len(ms))
		for i, m := range ms {
			labels[i] = m.Label
		}
		if !slices.Contains(labels, e.tryModel) {
			e.tryModel = labels[0]
			if p := a.preset(); slices.Contains(labels, p.Label) {
				e.tryModel = p.Label
			}
		}
		// The select shows friendly names; e.tryModel keeps the label.
		names := make([]string, len(ms))
		for i, m := range ms {
			names[i] = m.DisplayName()
		}
		pick := names[slices.Index(labels, e.tryModel)]
		ui.Column().Style(s.Gap(px(t, 8))).Children(func() {
			uiTextArea(usePtr(a, &e.tryText)).Lines(2, 4).Key("try-text").Label(i18n.T("Test phrase"))
			ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
				uiSelect(localPtr(&pick), names).Key("try-model").Label(i18n.T("Model")).Tooltip(modelTip(ms[slices.Index(labels, e.tryModel)])).Style(s.Grow(1), s.MinWidth(0)).OnChange(func() {
					a.pullPtr(&pick)
					defer a.bump()
					if i := slices.Index(names, pick); i >= 0 {
						e.tryModel = labels[i]
					}
				})
				j := a.voiceJob("try", v.ID)
				uiButton(i18n.T("Generate")).Key("try-go").Disabled(j.running() || strings.TrimSpace(e.tryText) == "").OnClick(func() {
					defer a.bump()
					a.tryVoice(v.ID)
				})
			})
			a.tryResult("try", a.voiceJob("try", v.ID), func(take *core.Take) {
				if v.LockTake != take.ID {
					ghostIconButton(icons.LockKeyhole, i18n.T("Lock voice identity")).Key("lock-voice").Label(i18n.T("Lock voice identity")).
						Tooltip(i18n.T("Every take with this voice reuses this take's audio and seed")).OnClick(func() {
						a.lockVoice(v.ID, take.ID)
						a.bump()
					})
				}
			})
		})
	})
}

// tryVoice generates the test phrase with the chosen model.
func (a *app) tryVoice(id string) {
	e := a.edit
	v := a.findVoice(id)
	if e == nil || v == nil {
		return
	}
	m, ok := voiceCatalog().ByLabel(e.tryModel)
	if !ok {
		return
	}
	t := core.Take{Text: strings.TrimSpace(e.tryText), Model: m.Repo}
	a.fillVoice(&t, v, m)
	a.voiceGenerate("try", id, t, func() { a.tryVoice(id) })
}

func (a *app) lockVoice(id, takeID string) {
	a.voiceAction(func(ctx context.Context, svc core.VoiceService) (core.Voice, error) {
		return svc.Lock(ctx, id, takeID)
	}, i18n.T("Voice locked: every take reuses the same audio and seed."))
}

func (a *app) editorLock(v *core.Voice) {
	c := ui.Current()
	t := curTheme(c)
	if !v.Locked {
		return
	}
	ui.Column().Key("editor-lock").Children(func() {
		banner(icons.LockKeyhole, tok(t).Text2, i18n.T("This voice is reproducible: every take uses the same locked audio and seed (%d).", v.Seed), func() {
			ghostButton(i18n.T("Unlock")).OnClick(func() {
				defer a.bump()
				a.edit.unlockOpen = true
			})
		})
	})
}

// editorConsent is the voice ownership section: the statement, recorded.
func (a *app) editorConsent(v *core.Voice) {
	c := ui.Current()
	t := curTheme(c)
	e := a.edit
	collapsible(i18n.T("Voice ownership"), usePtr(a, &e.consentOpen), func() {
		if v.Verified() {
			iconMark(icons.VerifiedCheck, s.Palette.Success, i18n.T("Verified"))
		}
	}, func() {
		a.loadDevices() // once
		ui.Column().Style(s.Gap(px(t, 8))).Children(func() {
			switch {
			case v.Verified():
				ui.Text(i18n.T("You recorded the consent statement on %s.", i18n.Date(v.Consent.At))).Style(s.FontSize(px(t, fsCaption)))
				caption("“" + v.Consent.Statement + "”")
				ui.Row().Children(func() {
					ghostButton(i18n.T("Revoke")).OnClick(func() {
						defer a.bump()
						e.revokeOpen = true
					})
				})
				return
			case v.Consent.State == core.ConsentIncluded:
				statusMark(icons.DangerTriangle, s.Palette.Warning, i18n.T("The imported file says the speaker consented. Record the statement yourself to verify the voice here.")).
					Tooltip(i18n.T("The imported file says the speaker consented. Record the statement yourself to verify the voice here."))
			}
			ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
				ui.Text(i18n.T("Read this statement aloud:")).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2), s.Grow(1), s.MinWidth(0))
				infoTip(i18n.T("Record yourself reading the statement below to show the voice is yours. Verification will be needed for sharing and agent features, never for making speech on this Mac."))
			})
			ui.Text("“"+consentStatement()+"”").Style(s.FontWeight(600), s.Padding(px(t, sp2), px(t, sp3)), s.Radius(px(t, radiusControl)), s.Background(tok(t).Subtle))
			id, statement, loc := v.ID, consentStatement(), i18n.Locale()
			ui.Column().Style(s.Align(s.Center), s.Gap(px(t, 6))).Children(func() {
				a.micControls(&e.consent, func(path string) {
					a.voiceAction(func(ctx context.Context, svc core.VoiceService) (core.Voice, error) {
						return svc.SetConsent(ctx, id, core.ConsentRecording{Audio: path, Statement: statement, Locale: loc})
					}, i18n.T("Voice ownership verified"))
				})
			})
		})
	})
}

// editorUsage says where the voice was used.
func (a *app) editorUsage(v *core.Voice) {
	c := ui.Current()
	t := curTheme(c)
	u := a.edit.usage
	detailSection("editor-usage", i18n.T("Where this voice has been used"), func() {
		if u == nil || (u.Takes == 0 && u.Segments == 0) {
			caption(i18n.T("Not used yet."))
			return
		}
		parts := []string{i18n.N(u.Takes, "%d take", "%d takes", u.Takes)}
		if len(u.Projects) > 0 {
			parts = append(parts, i18n.N(len(u.Projects), "%d project", "%d projects", len(u.Projects)),
				i18n.N(u.Segments, "%d segment", "%d segments", u.Segments))
		}
		caption(strings.Join(parts, " · "))
		for _, p := range u.Projects {
			a.projectUsageLink(p) // M3: opens the project (longform_projects.go, thread #18)
		}
		if u.Takes > 0 {
			ui.Row().Style(s.Gap(px(t, sp1))).Children(func() {
				ghostIconButton(icons.History, i18n.T("Show in Assets")).Label(i18n.T("Show in Assets")).OnClick(func() {
					defer a.bump()
					a.navigate("/assets")
				})
			})
		}
	})
}

// editorExport writes the voice as a .asvoice file.
func (a *app) editorExport(v *core.Voice) {
	c := ui.Current()
	t := curTheme(c)
	e := a.edit
	collapsible(i18n.T("Export voice file"), usePtr(a, &e.exportOpen), nil, func() {
		ui.Column().Style(s.Gap(px(t, sp2))).Children(func() {
			if v.Kind == core.VoiceCloned {
				ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
					ui.Checkbox(usePtr(a, &e.exportRef), i18n.T("Include the reference clip")).Key("export-ref").Style(s.MinWidth(0))
					infoTip(i18n.T("Off: the file carries only a short preview, and the voice can't be cloned as faithfully."))
				})
			}
			labels, ids := licenceChoices()
			cur := labels[0]
			if i := slices.Index(ids, e.exportLicence); i >= 0 {
				cur = labels[i]
			}
			ui.Field(i18n.T("Licence"), func() {
				uiSelect(localPtr(&cur), labels).Key("export-licence").Label(i18n.T("Licence")).OnChange(func() {
					a.pullPtr(&cur)
					defer a.bump()
					e.exportLicence = ids[slices.Index(labels, cur)]
				})
			})
			if note := ncNote(v); note != "" {
				banner(icons.DangerTriangle, s.Palette.Warning, note, nil)
			}
			ui.Row().Children(func() {
				secondaryIconButton(icons.Export, i18n.T("Export")).Label(i18n.T("Export")).OnClick(func() {
					defer a.bump()
					a.exportVoice(v.ID, e.exportRef && v.Kind == core.VoiceCloned, e.exportLicence)
				})
			})
		})
	})
}

// ncNote warns when the voice was made with a model whose weights allow
// only non-commercial use.
func ncNote(v *core.Voice) string {
	for _, repo := range []string{v.CreatedWith, v.Model} {
		if repo == "" {
			continue
		}
		if e, ok := catalog.Builtin().ByRepo(repo); ok && !e.Licence.Commercial {
			return i18n.T("Made with %s, whose licence (%s) allows only non-commercial use: what you make with this voice may be bound by it too.", modelRef(e), e.Licence.Name)
		}
	}
	return ""
}

func (a *app) editorAlerts(v *core.Voice) {
	e := a.edit
	id := v.ID
	ui.AlertDialog(usePtr(a, &e.unlockOpen), i18n.T("Unlock this voice?"), i18n.T("Takes will no longer reuse the locked audio and seed, so they may sound a little different each time."),
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Unlock voice"), OnClick: func() {
			a.voiceAction(func(ctx context.Context, svc core.VoiceService) (core.Voice, error) { return svc.Unlock(ctx, id) }, i18n.T("Voice unlocked"))
			a.bump()
		}},
	)
	ui.AlertDialog(usePtr(a, &e.revokeOpen), i18n.T("Revoke the verification?"), i18n.T("The consent recording is deleted. You can record it again at any time."),
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Revoke verification"), Destructive: true, OnClick: func() {
			a.voiceAction(func(ctx context.Context, svc core.VoiceService) (core.Voice, error) {
				return svc.RevokeConsent(ctx, id)
			}, i18n.T("Verification revoked"))
			a.bump()
		}},
	)
}
