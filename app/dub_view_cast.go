package main

// The Dub page's Cast and Generate step panels (voice controls, timing),
// the confirmation dialog, Dub → Story, and small helpers; split from
// dub_view.go.

import (
	"math"
	"slices"
	"strconv"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/refcheck"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// dubCastPanel: the casting board.
func (a *app) dubCastPanel() {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	locked := a.dubLocked()
	ui.Row().Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
		dubPanelTitle(i18n.N(len(p.SpeakerLabels()), "Cast · %d speaker", "Cast · %d speakers", len(p.SpeakerLabels())))
		infoTip(i18n.T("Drag a voice onto a speaker, or pick one from the list. Auto clones each speaker's own voice."))
	})
	a.dubDialogueRow(locked)
	dl := a.dubDialogue()
	choices := a.dubVoiceChoices()
	// The chips.
	ui.Row().Key("cast-chips").Style(mygostyle.Gap(px(t, 4)), mygostyle.Wrap(true)).Children(func() {
		for _, v := range choices {
			ui.Text(v.label).Key("chip-"+v.ref).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.TextColor(tok(t).Text2), mygostyle.SingleLine(true), mygostyle.Padding(px(t, 3), px(t, sp2)), mygostyle.Radius(px(t, radiusControl)), mygostyle.Background(tok(t).Hover), mygostyle.Cursor(mygostyle.CursorGrab)).Drag(dubVoiceChip{ref: v.ref})
		}
	})
	if len(p.SpeakerLabels()) == 0 {
		caption(i18n.T("Speakers appear once the source is transcribed."))
	}
	opts := a.dubVoiceOptions(choices)
	for _, sp := range p.SpeakerLabels() {
		speaker := sp
		overSig := ui.NewSignal(false)
		card := fillCard().Style(
			mygostyle.Gap(px(t, 6)), mygostyle.Padding(px(t, sp3)),
			mygostyle.BorderWidth(func() float32 {
				if overSig.Get() {
					return 2
				}
				return 0
			}),
			mygostyle.BorderColor(mygostyle.Palette.Accent),
		).OnDragOver(func(_ dubVoiceChip, over bool) {
			overSig.Set(over)
		}).OnDrop(func(chip dubVoiceChip, _ ui.Point) {
			if !locked {
				a.dubCast(speaker, chip.ref)
				a.bump()
			}
		})
		card.Children(func() {
			ui.Row().Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Text(p.SpeakerName(sp)).Style(mygostyle.FontWeight(600), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"))
				if r, ok := p.References[sp]; ok {
					info := i18n.T("Own voice: %s–%s", tlClock(r.Start), tlClock(r.End))
					if r.Enhanced {
						info += " · " + i18n.T("cleaned")
					}
					ui.Text(info).Style(mygostyle.FontSize(px(t, fsMicro)), mygostyle.TextColor(tok(t).Text2), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"), mygostyle.MinWidth(0), mygostyle.Shrink(1)).Tooltip(info)
					path := a.dubSvc.Path(p.ID, r.File)
					id := "dubref:" + p.ID + ":" + sp
					playToggle(a.pl.Playing(id), i18n.T("Hear the voice sample"), i18n.T("Hear the voice sample")).OnClick(func() {
						defer a.bump()
						a.dubStopPlayer()
						if err := a.pl.Toggle(id, path); err != nil {
							a.toast(i18n.T("Cannot play: %v", err))
						}
					})
				}
			})
			if r, ok := p.References[sp]; ok && refcheck.GradeOf(r.Hints, refcheck.UseClone) == refcheck.Poor { // the reference checker (#83)
				ui.Row().Key("ref-check").Style(mygostyle.Gap(px(t, 6))).Children(func() {
					iconMark(icons.DangerTriangle, mygostyle.Palette.Warning, "")
					caption(dubRefWarning(r.Hints)).Style(mygostyle.TextColor(mygostyle.Palette.Warning), mygostyle.Grow(1), mygostyle.MinWidth(0))
				})
			}
			a.dubDialogueRefNote(dl, sp)
			if _, ok := p.References[sp]; !ok && p.Stage(dub.StageReferences, "").Status == dub.StatusDone {
				ui.Row().Style(mygostyle.Gap(px(t, 6))).Children(func() {
					iconMark(icons.DangerTriangle, mygostyle.Palette.Warning, "")
					caption(i18n.T("Says too little to clone: uses the default voice unless cast.")).Style(mygostyle.TextColor(mygostyle.Palette.Warning), mygostyle.Grow(1), mygostyle.MinWidth(0))
				})
			}
			cur := p.Cast[sp]
			o := voicePickerOpts{label: i18n.T("Voice of %s", p.SpeakerName(sp)), text: a.dubVoiceLabel(cur), locked: locked, onPick: func(v string) {
				a.dubCast(speaker, v)
			}}
			a.voicePicker("dub-cast-"+sp, cur, opts, o)
		})
	}
	match := 0
	if p.Settings.VoiceMatch == dub.MatchLine {
		match = 1
	}
	a.dubAdvanced(dubStepCast, locked, func() {
		fieldInfo(i18n.T("Voice match"), i18n.T("Consistent clones each speaker from one sample; Per line clones each line from its own audio (follows the delivery, less stable)."), func() {
			segmentedFit(localPtr(&match), i18n.T("Consistent"), i18n.T("Per line")).Label(i18n.T("Voice match")).Disabled(locked).OnChange(func() {
				a.pullPtr(&match)
				defer a.bump()
				m := dub.MatchConsistent
				if match == 1 {
					m = dub.MatchLine
				}
				a.dubSettings(func(s *dub.Settings) { s.VoiceMatch = m })
			})
		})
	})
}

// dubVoiceChip is a voice dragged onto a speaker.
type dubVoiceChip struct{ ref string }

// dubGeneratePanel: the model, timing, background and voice controls.
func (a *app) dubGeneratePanel() {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	locked := a.dubBusy()
	dubPanelTitle(i18n.T("Generate"))
	cur := entryFor(p.Settings.Model)
	if p.Settings.Model == "" {
		cur = entryFor(a.dubDefaultModel())
	}
	dl := a.dubDialogue()
	ui.Field(i18n.T("Voice model"), func() {
		a.modelPicker("gen-model", catalog.WorkflowDub, cur, func(e catalog.Entry) {
			repo := e.Repo
			a.dubSettings(func(s *dub.Settings) { s.Model = repo })
		}, pickerOpts{Locked: locked, Dialogue: a.dubDialoguePick(dl), Langs: p.Targets})
	})
	a.dubDialogueGenerateNote(dl)
	a.dubLanguageNote(cur, p.Targets, locked)
	caps := dubCaps(p.Settings.Model)
	if caps.NeedsReference {
		caption(i18n.T("%s only clones voices: each line speaks in its speaker's own voice or a saved cloned voice.", modelRef(entryFor(p.Settings.Model)))).Style(mygostyle.TextColor(tok(t).Text3))
	}
	if caps.Duration {
		caption(i18n.T("This model can speak each line in exactly its time (Lip sync), but then it may change words: Smart fit is safer.")).Style(mygostyle.TextColor(tok(t).Text3))
	}
	// Timing.
	timings := dub.Timings
	tnames := []string{i18n.T("Concise"), i18n.T("Smart fit"), i18n.T("Stretch video"), i18n.T("Lip sync")}
	tcur := tnames[max(slices.Index(timings, p.Settings.Timing), 0)]
	fieldInfo(i18n.T("Timing"), dubTimingHelp(p.Settings.Timing), func() {
		uiSelect(localPtr(&tcur), tnames).Key("gen-timing").Label(i18n.T("Timing")).Disabled(locked).OnChange(func() {
			a.pullPtr(&tcur)
			defer a.bump()
			tm := timings[slices.Index(tnames, tcur)]
			a.dubSettings(func(s *dub.Settings) { s.Timing = tm })
		})
	})
	dubSwitch("gen-bg", i18n.T("Keep background (music and effects)"), "", p.Settings.KeepBackground, locked, func(v bool) {
		a.dubSettings(func(s *dub.Settings) { s.KeepBackground = v })
		a.bump()
	})
	sectionTitle(i18n.T("Tracks"))
	// Tracks.
	for _, l := range p.Targets {
		tr := p.Track(l)
		state := i18n.T("not generated")
		if tr.File != "" {
			state = tlClock(tr.Seconds)
			if n := a.dubStaleCount(l); n > 0 {
				state += " · " + i18n.N(n, "%d changed", "%d changed", n)
			}
			if tr.QC != nil && !tr.QCStale() {
				state += " · " + i18n.N(tr.QC.Flagged, "%d to re-listen", "%d to re-listen", tr.QC.Flagged)
			}
		} else if n := len(tr.Lines); n > 0 {
			state = i18n.N(n, "%d line rendered", "%d lines rendered", n)
		}
		ui.Row().Key("track-"+l).Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Text(dubLangName(l)).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"))
			ui.Text(state).Style(mygostyle.FontSize(px(t, fsMicro)), mygostyle.TextColor(tok(t).Text2), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"), mygostyle.MinWidth(0), mygostyle.Shrink(1)).Tooltip(state)
			if services.DubTrackHasWords(p, l) && (tr.Speech != "" || tr.File != "") {
				langCode, rel := l, tr.Speech
				if rel == "" {
					rel = tr.File
				}
				b := iconButton(icons.ClockCircle, i18n.T("Time preview")).Key("dub-align-preview-" + langCode).
					Tooltip(i18n.T("Preview word-level highlights and export timestamps"))
				b.Style(mygostyle.Background(tok(t).AccentSoft), mygostyle.TextColor(tok(t).AccentInk))
				b.OnClick(func() {
					defer a.bump()
					audio := rel
					if a.dubSvc != nil {
						audio = a.dubSvc.Path(p.ID, rel)
					}
					a.openAlignOutput(audio, p.Title, langCode, services.DubTrackAlignment(p, langCode))
				})
			}
		})
	}
	// Verify is in the editor's toolbar.
	a.dubAdvanced(dubStepGenerate, locked, func() { a.dubVoiceControls(caps, locked) })
}

// dubVoiceControls are the Generate step's voice controls: steps,
// guidance, speed and style, as the model takes them.
func (a *app) dubVoiceControls(caps services.DubModelCaps, locked bool) {
	p := a.dub
	// Unset: the model's recommended values for dubbing (presets).
	pre, _ := catalog.PresetFor(entryFor(p.Settings.Model).ID)
	rec := pre.ParamsFor(catalog.WorkflowDub)
	if caps.Steps {
		// The range around the model's recommendation: a quarter to twice
		// it (OmniVoice: 8–64 around 32; VoxCPM2: 2–20 around 10).
		def := float64(services.StepsBalanced)
		if rec.Steps != nil {
			def = float64(*rec.Steps)
		}
		steps := float64(p.Settings.Steps)
		if steps == 0 {
			steps = def
		}
		lo := max(math.Floor(def/4), 2)
		stepsSig := ui.NewSignal(steps)
		ui.Field(i18n.T("Steps: %d", int(steps)), func() {
			ui.StepSlider(stepsSig, lo, 2*def, 1).Key("gen-steps").Label(i18n.T("Steps")).Disabled(locked).OnChange(func() {
				v := int(stepsSig.Peek())
				a.dubSettings(func(s *dub.Settings) { s.Steps = v })
				a.bump()
			})
		})
	}
	if caps.Guidance {
		g := shown(p.Settings.Guidance, rec.Guidance, 2)
		gSig := ui.NewSignal(g)
		ui.Field(i18n.T("Guidance: %.1f", g), func() {
			ui.StepSlider(gSig, 0, 4, 0.1).Key("gen-cfg").Label(i18n.T("Guidance")).Disabled(locked).OnChange(func() {
				v := dubRound(gSig.Peek())
				a.dubSettings(func(s *dub.Settings) { s.Guidance = v })
				a.bump()
			})
		})
	}
	speed := p.Settings.Speed
	if speed == 0 {
		speed = 1
	}
	speedSig := ui.NewSignal(speed)
	ui.Field(i18n.T("Speed: %.2f×", speed), func() {
		ui.StepSlider(speedSig, 0.5, 2, 0.05).Key("gen-speed").Label(i18n.T("Speed")).Disabled(locked || !caps.Speed).OnChange(func() {
			v := dubRound(speedSig.Peek())
			if v == 1 {
				v = 0
			}
			a.dubSettings(func(s *dub.Settings) { s.Speed = v })
			a.bump()
		})
	})
	if caps.Instruct {
		style := p.Settings.Instruct
		ui.Field(i18n.T("Voice style"), func() {
			uiTextInput(localPtr(&style)).Placeholder(i18n.T("e.g. calm documentary narrator")).Key("gen-style").Label(i18n.T("Voice style")).Disabled(locked).OnChange(func() {
				a.pullPtr(&style)
				v := strings.TrimSpace(style)
				a.dubSettings(func(s *dub.Settings) { s.Instruct = v })
			})
		})
	}
	a.alignWordsRowCallback("dub", p.Settings.AlignWords, locked, func(v bool) {
		a.dubSettings(func(s *dub.Settings) { s.AlignWords = v })
		a.bump()
	})
}

// dubTimingHelp explains a timing strategy.
func dubTimingHelp(tm dub.Timing) string {
	switch tm {
	case dub.TimingConcise:
		return i18n.T("Lines are never sped up: a line too long for its time is flagged for a shorter rewrite.")
	case dub.TimingSmart:
		return i18n.T("A line may run into the pause after it; only what is left is sped up (at most 1.25×).")
	case dub.TimingStretchVideo:
		return i18n.T("As Smart fit, sped up at most 1.1×; the video slows under lines that still do not fit (needs an engine update: until then those lines overflow).")
	}
	return i18n.T("Each line is fitted to its time: sped up (at most 1.5×) or slowed slightly, pitch kept; what still does not fit is cut.")
}

// --- confirmations ------------------------------------------------------------------------------

// dubConfirmDialog asks before removing work.
func (a *app) dubConfirmDialog() {
	if !a.dubConfirmOpen {
		return
	}
	what := a.dubConfirm
	var title, msg, yes string
	switch {
	case what == "remove":
		title, msg, yes = i18n.T("Remove the source?"), i18n.T("Its transcript, translations and generated tracks go with it. This cannot be undone."), i18n.T("Remove")
	case what == "transcribe":
		title, msg, yes = i18n.T("Transcribe again?"), i18n.T("The transcript is made again from the audio: your edits, translations and generated tracks are lost."), i18n.T("Transcribe again")
	case what == "story":
		title, msg, yes = i18n.T("Replace the Stories script?"), i18n.T("This replaces the current Stories script and cast. Your dub is not changed."), i18n.T("Replace")
	case strings.HasPrefix(what, "delete:"):
		title, msg, yes = i18n.T("Delete this dub?"), i18n.T("The project and every file made for it are deleted. The source file is kept."), i18n.T("Delete")
	default:
		a.dubConfirmOpen = false
		return
	}
	ui.AlertDialog(usePtr(a, &a.dubConfirmOpen), title, msg,
		ui.AlertButton{Label: yes, Destructive: true, OnClick: func() {
			a.dubConfirmOpen = false
			switch {
			case what == "remove":
				a.dubRemoveSource()
			case what == "transcribe":
				a.dubRun(services.RunRequest{Through: dub.StageReferences, Force: []dub.Stage{dub.StageTranscribe}})
			case what == "story":
				a.dubToStory()
			case strings.HasPrefix(what, "delete:"):
				a.deleteDub(strings.TrimPrefix(what, "delete:"))
			}
			a.bump()
		}},
		ui.AlertButton{Label: i18n.T("Cancel"), OnClick: func() {
			a.dubConfirmOpen = false
			a.bump()
		}},
	)
}

// --- Dub → Story ---------------------------------------------------------------------------------

// dubAskStory makes a Stories script of the dub, asking first when the
// Stories page has a script.
func (a *app) dubAskStory() {
	if a.lfStories != nil && !a.lfStories.empty() {
		a.dubConfirm, a.dubConfirmOpen = "story", true
		return
	}
	a.dubToStory()
}

// dubToStory hands the dub to the Stories page: one character per
// speaker (with their cast voice where Stories can use it), one line
// per segment, in the language shown.
func (a *app) dubToStory() {
	p := a.dub
	if p == nil || a.lfStories == nil {
		return
	}
	st := p.ToStory(a.dubLang)
	model := p.Settings.Model
	d := services.NewLongformDoc(core.ProjectStory, model)
	d.Title, d.Language = st.Title, st.Lang
	ids := map[string]string{}
	for i, ch := range st.Characters {
		id := "c" + strconv.Itoa(i+1)
		ids[ch.Name] = id
		d.Cast = append(d.Cast, services.CastMember{ID: id, Name: ch.Name, Voice: ch.Voice})
	}
	for i, l := range st.Lines {
		d.Lines = append(d.Lines, services.StoryLine{ID: "l" + strconv.Itoa(i+1), Text: l.Text, Character: ids[l.Character], Voice: l.Voice, Speed: l.Speed})
	}
	a.setLfDoc(a.lfStories, d, "", "")
	a.lfStories.opened, a.lfStories.listing = true, false
	a.navigate("/stories")
	a.toast(i18n.T("The dub is a Stories script now."))
}

// sortedKeys are a map's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// dubSwitch is a switch with its label beside it (and a ⓘ with info,
// "" for none); it reports a change.
func dubSwitch(key, label, info string, on bool, disabled bool, onChange func(bool)) {
	sig := ui.NewSignal(on)
	formRow(key+"-row", label, info, func() {
		ui.Switch(sig, "").Key(key).Label(label).Disabled(disabled).OnChange(func() {
			if onChange != nil {
				onChange(sig.Peek())
			}
		})
	})
}

// dubAnyTranslated reports whether any line has a translation (or failed one).
func dubAnyTranslated(p *dub.Project) bool {
	for _, s := range p.Segments {
		if len(s.Lines) > 0 {
			return true
		}
	}
	return false
}

// dubRefWarning says why a speaker's own voice sample is poor (it comes
// from the source: nothing to record again).
func dubRefWarning(hints []string) string {
	switch {
	case slices.Contains(hints, refcheck.CodeVeryNoisy):
		return i18n.T("Their voice sample is very noisy: the clone may carry the noise. Cast a saved voice if it does.")
	case slices.Contains(hints, refcheck.CodeClipping):
		return i18n.T("Their voice sample is distorted: the clone may be too. Cast a saved voice if it is.")
	}
	return i18n.T("Their voice sample is short: the clone may sound unlike them. Cast a saved voice if it does.")
}
