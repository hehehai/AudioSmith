package main

// Japanese character voices in the Studio and Settings (thread #171):
// the connector's row of the model picker (or how to get an engine), its
// voices (characters and styles, with their samples and terms), their
// notes, Advanced scales, the terms confirmation, and Settings → Models'
// card of the engines.

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/settings"
	"github.com/hehehai/AudioSmith/internal/voicevox"
)

// termsMark says what a character's terms allow, in a few words, and
// whether it limits commercial use.
func termsMark(t voicevox.Terms) (string, bool) {
	switch t.Use {
	case voicevox.UseNonCommercial:
		return i18n.T("Non-commercial only"), true
	case voicevox.UseIndividual:
		return i18n.T("Companies ask first"), true
	case voicevox.UseAsk:
		return i18n.T("Check the terms before use"), true
	}
	if t.Credit != "" {
		return i18n.T("Commercial use OK · credit required"), false
	}
	if strings.HasPrefix(t.Licence, "ACML") {
		return i18n.T("Commercial use OK · credit optional"), false
	}
	return i18n.T("Commercial use OK"), false
}

// termsNote is a Terms' note in the UI's language.
func termsNote(t voicevox.Terms) string {
	switch t.Note {
	case voicevox.NoteCompanies:
		return i18n.T("Companies and organisations must ask the rights holder first.")
	case voicevox.NoteMochiko:
		return i18n.T("Not for voice works, voice material or games; companies ask first.")
	case voicevox.NoteZunko:
		return i18n.T("Tohoku Zunko project: no political or religious use, no misleading content, see the project's terms.")
	case voicevox.NoteUnknown:
		return i18n.T("Terms not in AudioSmith's table: read them in the engine before using its audio.")
	case voicevox.NoteCustom:
		return i18n.T("The model's own licence: read it before using its audio.")
	}
	return ""
}

// characterPickerRows are the connector's part of the Studio's model
// picker: its row while an engine answers, else how to get one. find
// filters it like the other rows.
func (a *app) characterPickerRows(cur catalog.Entry, find string, pick func(catalog.Entry)) int {
	c := ui.Current()
	e := charactersEntry()
	if e.ID == "" || find != "" && !e.Matches(find) {
		return 0
	}
	a.pokeCharacters()
	t := c.Theme()
	k := tok(t)
	if a.lib != nil && a.lib.vv != nil && a.lib.vv.Online() {
		a.pickerRow(e, cur, e.Description(), "", true, pick)
		return 1
	}
	ui.Column().Key("pm-voicevox-get").Style(style.Gap(px(t, 2)), style.Padding(px(t, 6), px(t, sp2))).Children(func() {
		ui.Text(e.DisplayName()).Style(style.TextColor(k.Text3), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
		ui.Text(i18n.T("Install and open VOICEVOX or AivisSpeech to use their Japanese characters here.")).
			Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.MaxLines(2), style.Ellipsis("…"), style.MinWidth(0))
		a.characterGetLinks()
	})
	return 1
}

// characterGetLinks are the links to get the engines.
func (a *app) characterGetLinks() {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Style(style.Gap(px(t, sp3))).Children(func() {
		for _, k := range voicevox.Kinds {
			linkButton(i18n.T("Get %s", k.Brand())).OnClick(func() {
				defer a.bump()
				c.OpenURL(k.Site())
			})
		}
	})
}

// characterVoiceChoices are the Studio's voice rows on the connector:
// every style of every online character, grouped by character, each
// with its sample and what its terms allow.
func (a *app) characterVoiceChoices() (cur string, opts []voiceOption, acts map[string]func()) {
	a.pokeCharacters()
	acts = map[string]func(){}
	cur = a.studioCharacterVoice()
	vv := a.lib.vv
	for _, ch := range a.characterVoices() {
		id := characterVoiceID(ch)
		sub := ""
		if tm, ok := vv.Terms(id); ok && vv.HasInfo(id) || ok && ch.Engine.Flavor == voicevox.VOICEVOX {
			sub, _ = termsMark(tm)
		}
		op := voiceOption{value: id, label: ch.Style.Name, sub: sub, group: ch.Speaker.Name + " · " + ch.Engine.Flavor.Brand()}
		if p := vv.Sample(id); p != "" {
			op.preview = voicePreview{id: "vp:" + id, path: p}
		}
		opts = append(opts, op)
		acts[id] = func() {
			a.voice, a.vvLast = id, id
		}
	}
	if len(opts) == 0 {
		opts = append(opts, voiceOption{value: "none", label: i18n.T("No engine is running"), warn: true})
	}
	return cur, opts, acts
}

// characterLabel names a character voice: "ずんだもん（ノーマル）".
func (a *app) characterLabel(voice string) string {
	if a.lib == nil || a.lib.vv == nil {
		return voice
	}
	if l := a.lib.vv.Label(voice); l != "" {
		return l
	}
	if voice == "" {
		return i18n.T("No engine is running")
	}
	return voice
}

// characterNotes are the lines under the Studio's voice on the
// connector: what the character's terms allow, the credit its takes
// carry, and the terms' link; or that no engine answers.
func (a *app) characterNotes() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	voice := a.studioCharacterVoice()
	if voice == "" || !a.lib.vv.Online() {
		ui.Column().Key("vv-offline").Style(style.Gap(px(t, 4))).Children(func() {
			caption(i18n.T("Neither VOICEVOX nor AivisSpeech is running: open one of them, then try again.")).Style(style.TextColor(style.Palette.Warning))
			a.characterGetLinks()
		})
		return
	}
	tm, ok := a.lib.vv.Terms(voice)
	if !ok {
		return
	}
	mark, warn := termsMark(tm)
	ui.Column().Key("vv-notes").Style(style.Gap(px(t, 4))).Children(func() {
		m := caption(mark)
		if warn {
			m.Style(style.TextColor(style.Palette.Warning))
		}
		if note := termsNote(tm); note != "" {
			ui.Text(note).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.MaxLines(3), style.Ellipsis("…"))
		}
		if tm.Credit != "" {
			ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
				ui.Text(i18n.T("Credit: %s", tm.Credit)).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.Grow(1), style.MinWidth(0), style.MaxLines(2))
				linkButton(i18n.T("Copy")).OnClick(func() {
					defer a.bump()
					c.WriteClipboard(tm.Credit)
					a.toast(i18n.T("Credit copied"))
				})
			})
		}
		if tm.URL != "" {
			linkButton(i18n.T("Read the terms")).OnClick(func() {
				defer a.bump()
				c.OpenURL(tm.URL)
			})
		}
	})
}

// characterAdvanced are the connector's Advanced fields: the engine's
// scales (pitch on VOICEVOX only: AivisSpeech's suffers from it; tempo
// dynamics on AivisSpeech only) and the silences around the take.
func (a *app) characterAdvanced() {
	ch, _ := a.lib.vv.Lookup(a.studioCharacterVoice())
	aivis := ch.Engine.Flavor == voicevox.Aivis
	s := &a.vvScales
	scale := func(key, label, info string, v *float64, def, lo, hi, step float64) {
		val := *v
		if val == 0 {
			val = def
		}
		fieldInfo(label, info, func() {
			numberInput(ui.NewSignal(val), lo, hi, step, numOpts{Label: label, OnChange: func(nv float64) {
				*v = nv
				if nv == def {
					*v = 0
				}
				a.bump()
			}})
		})
	}
	if !aivis {
		scale("vv-pitch", i18n.T("Pitch"), i18n.T("Higher or lower than the character's own voice."), &s.Pitch, 0, -0.15, 0.15, 0.01)
		scale("vv-intonation", i18n.T("Intonation"), i18n.T("How much the voice rises and falls; lower is flatter."), &s.Intonation, 1, 0.1, 2, 0.05)
	} else {
		scale("vv-intonation", i18n.T("Emotion strength"), i18n.T("How strongly the style's emotion comes through."), &s.Intonation, 1, 0.1, 2, 0.05)
		scale("vv-tempo", i18n.T("Tempo dynamics"), i18n.T("How much the pace varies; higher sounds livelier."), &s.TempoDynamics, 1, 0.1, 2, 0.05)
	}
	scale("vv-volume", i18n.T("Volume"), "", &s.Volume, 1, 0.1, 2, 0.05)
	scale("vv-pre", i18n.T("Silence before (seconds)"), "", &s.PreSilence, 0, 0, 5, 0.05)
	scale("vv-post", i18n.T("Silence after (seconds)"), "", &s.PostSilence, 0, 0, 5, 0.05)
}

// characterAskModal confirms a character's terms before its first take.
func (a *app) characterAskModal() {
	openSig := ui.NewSignal(a.vvAsk != nil)
	ui.Watch(func() bool {
		_ = a.rev.Get()
		return a.vvAsk != nil
	}, func(want, _ bool) {
		if openSig.Peek() != want {
			openSig.Set(want)
		}
	})
	first := true
	ui.Watch(openSig.Get, func(v, _ bool) {
		if first {
			first = false
			return
		}
		if !v && a.vvAsk != nil {
			a.vvAsk = nil
			a.bumpLater()
		}
	})
	modalDialog(openSig, func(panel ui.Element) {
		ui.Dynamic(func() {
			_ = a.rev.Get()
			a.characterAskBody(openSig)
		})
	})
}

func (a *app) characterAskBody(openSig *ui.Signal[bool]) {
	c := ui.Current()
	ask := a.vvAsk
	if ask == nil {
		return
	}
	t := curTheme(c)
	k := tok(t)
	ui.Column().Style(style.Width(px(t, 460)), style.Gap(px(t, sp3))).Children(func() {
		sectionHeading(i18n.T("Terms of %s", ask.name))
		fillCard().Style(style.Gap(px(t, sp2))).Children(func() {
			mark, _ := termsMark(ask.terms)
			ui.Text(mark).Style(style.TextColor(style.Palette.Warning))
			if note := termsNote(ask.terms); note != "" {
				ui.Text(note).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
			}
			if ask.terms.Credit != "" {
				ui.Text(i18n.T("Credit: %s", ask.terms.Credit)).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
			}
			if p := strings.TrimSpace(ask.policy); p != "" {
				ui.ScrollView().Key("vv-policy").Style(style.MaxHeight(px(t, 160))).Children(func() {
					ui.Text(p).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2))
				})
			}
			if ask.terms.URL != "" {
				ui.Link(i18n.T("Read the terms"), ask.terms.URL)
			}
		})
		ui.Checkbox(usePtr(a, &ask.agree), i18n.T("I have read the terms and will use this character's audio only as they allow.")).Key("vv-agree")
		ui.Row().Style(style.Gap(px(t, sp2)), style.Justify(style.End)).Children(func() {
			ui.Button(i18n.T("Cancel")).Key("vv-cancel").OnClick(func() {
				a.vvAsk = nil
				openSig.Set(false)
				a.bump()
			})
			primaryButton(i18n.T("Continue")).Disabled(!ask.agree).OnClick(func() {
				if ask.agree {
					a.confirmCharacter(ask.voice)
					a.vvAsk = nil
					openSig.Set(false)
					if ask.then != nil {
						ask.then()
					}
					a.bump()
				}
			})
		})
	})
}

// charactersSettings is Settings → Models' card of the engines: whether
// each answers (version, characters), its address, and where to get it.
func (a *app) charactersSettings() {
	c := ui.Current()
	e := charactersEntry()
	if e.ID == "" || a.lib == nil || a.lib.vv == nil {
		return
	}
	a.pokeCharacters()
	t := c.Theme()
	k := tok(t)
	ce := a.prefs.Models.Characters
	card().Style(style.Padding(px(t, sp3), px(t, sp4)), style.Gap(px(t, sp2))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			ui.Text(e.DisplayName()).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0))
			modelTags(e, 2)
		})
		caption(i18n.T("AudioSmith connects to the VOICEVOX or AivisSpeech app you installed; it bundles none of their files. Each character's terms apply to its audio, and takes keep the credit they need."))
		for _, en := range a.lib.vv.Engines() {
			url := &ce.VoicevoxURL
			if en.Kind == voicevox.Aivis {
				url = &ce.AivisURL
			}
			ui.Row().Key("vv-engine-"+string(en.Kind)).Style(style.Wrap(true), style.GapX(px(t, sp3)), style.GapY(px(t, 4)), style.Align(style.Center)).Children(func() {
				ui.Text(en.Kind.Brand()).Style(style.Width(px(t, 96)), style.NoShrink(true))
				state, col := i18n.T("Not running"), k.Text3
				if en.Online {
					state, col = i18n.T("Connected · %s · %d characters", en.Version, len(en.Speakers)), style.Palette.Success
				}
				ui.Text(state).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.Grow(1), style.MinWidth(px(t, 120)))
				addr := *url
				in := ui.TextInput(localPtr(&addr)).Placeholder(voicevox.DefaultURL(en.Kind)).Key("url").Label(i18n.T("%s address", en.Kind.Brand())).Style(style.Width(px(t, 220)))
				in.OnChange(func() {
					v, kind := strings.TrimSpace(addr), en.Kind
					a.updateSettings(func(s *settings.Settings) {
						if kind == voicevox.Aivis {
							s.Models.Characters.AivisURL = v
						} else {
							s.Models.Characters.VoicevoxURL = v
						}
					})
					a.vvPoked = time.Time{} // probe the new address at once
				})
				if !en.Online {
					site := en.Kind.Site()
					linkButton(i18n.T("Get %s", en.Kind.Brand())).OnClick(func() {
						defer a.bump()
						c.OpenURL(site)
					})
				}
			})
		}
		if n := len(ce.Confirmed); n > 0 {
			ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
				caption(i18n.N(n, "Terms confirmed for %d character", "Terms confirmed for %d characters", n)).Style(style.Grow(1))
				linkButton(i18n.T("Ask again")).OnClick(func() {
					defer a.bump()
					a.updateSettings(func(s *settings.Settings) { s.Models.Characters.Confirmed = nil })
				})
			})
		}
	})
}

// creditLine is a take's credit under it: the attribution its audio
// must carry when published, and Copy.
func (a *app) creditLine(tk *core.Take) {
	credit := tk.Credit
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("credit").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		if text, url := musicTakeAttribution(tk); text != "" {
			ui.Link(text, url).Style(style.FontSize(px(t, fsCaption)), style.Grow(1)).Tooltip(credit)
		} else {
			ui.Text(i18n.T("Credit: %s", credit)).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.Grow(1), style.MinWidth(0), style.MaxLines(2)).
				Tooltip(i18n.T("Name this credit wherever you publish the audio."))
		}
		linkButton(i18n.T("Copy")).OnClick(func() {
			defer a.bump()
			c.WriteClipboard(credit)
			a.toast(i18n.T("Credit copied"))
		})
	})
}
