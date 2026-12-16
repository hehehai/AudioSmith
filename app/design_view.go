package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/gallery"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	vd "github.com/hehehai/AudioSmith/internal/voicedesign"
)

// designDescribe is the description box and what the parser made of it.
func (a *app) designDescribe() {
	c := ui.Current()
	t := curTheme(c)
	d := &a.design
	loc := i18n.Locale()
	k := tok(t)
	sectionHeading(i18n.T("Describe the voice"))
	uiTextArea(usePtr(a, &d.description)).Lines(2, 6).
		Placeholder(i18n.T("e.g. a warm elderly British storyteller, slightly raspy")).Key("design-description").
		Label(i18n.T("Describe the voice"))
	d.reparse()
	res := d.parsed
	switch {
	case strings.TrimSpace(d.description) == "":
		caption(i18n.T("Describe the voice, or pick a starting point. Either fills in the details below."))
	case len(res.Matched) == 0:
		caption(i18n.T("No voice traits recognised yet: try words like deep, elderly or British."))
	default:
		ui.Row().Key("design-matched").Style(style.Gap(px(t, sp1)), style.Wrap(true)).Children(func() {
			for _, m := range res.Matched {
				info, _ := vd.Info(m.Category)
				op, _ := vd.Lookup(m.Category, m.Value)
				ch := tagChip(m.Phrase + " → " + info.Label.In(loc) + ": " + op.Label.In(loc))
				if !m.Applied {
					ch.Style(ui.LiveOpacity(0.5)).Tooltip(matchNote(m.Note))
				} else {
					ch.Style(style.TextColor(k.AccentInk), style.Background(k.AccentSoft))
				}
			}
		})
	}
	if len(res.Unmatched) > 0 {
		caption(i18n.T("Couldn't map: %s", res.UnmatchedText()))
	}
	if e, ok := voiceCatalog().ByLabel(d.model); ok {
		if eng, ok := vd.EngineFor(e.Family, e.Repo); ok && eng.Vocabulary == vd.VocabFreeform && d.description != "" && d.detailsOpen {
			caption(i18n.T("This model reads your description as written; the details below are extra cues."))
		}
	}
	if d.preset == "" && d.attrs.Summary("en") != d.parsed.Attrs.Canonical().Summary("en") { // picks beyond the description
		ui.Row().Children(func() {
			ghostIconButton(icons.Restart, i18n.T("Reset to description")).Label(i18n.T("Reset to description")).
				Tooltip(i18n.T("Drop your picks: the description alone decides")).OnClick(func() {
				defer a.bump()
				d.attrs = d.parsed.Attrs.Canonical()
			})
		})
	}
}

// matchNote explains a phrase the parser did not apply.
func matchNote(note string) string {
	switch note {
	case "negated":
		return i18n.T("Negated")
	case "overridden":
		return i18n.T("Overridden by a later phrase")
	case "default":
		return i18n.T("A weak hint that a clearer phrase replaced")
	}
	return ""
}

// designPresets are the starting points.
func (a *app) designPresets() {
	c := ui.Current()
	t := curTheme(c)
	d := &a.design
	loc := i18n.Locale()
	caption(i18n.T("Or start from a preset:"))
	ui.Row().Key("design-presets").Style(style.Gap(px(t, sp1)), style.Wrap(true)).Children(func() {
		for _, p := range gallery.Presets() {
			on := d.preset == p.ID && d.attrs.Summary("en") == p.Attrs.Summary("en")
			b := chip(p.Name.In(loc), "", on).Tooltip(p.Description.In(loc))
			if !on {
				b.Style(style.Background(tok(t).Hover))
			}
			b.OnClick(func() {
				defer a.bump()
				if on = !on; on {
					a.applyPreset(p)
				} else {
					d.preset, d.attrs = "", vd.Attributes{}
					if d.description == p.Description.In(loc) {
						d.description = ""
					}
				}
			})
		}
	})
}

// designDetails are the attribute pickers and the seed.
func (a *app) designDetails() {
	c := ui.Current()
	t := curTheme(c)
	d := &a.design
	loc := i18n.Locale()
	summary := d.attrs.Summary(loc)
	{
		ui.Column().Key("design-details").Style(style.Gap(px(t, sp2))).Children(func() {
			caption(summary)
			for _, cat := range vd.Categories {
				info, _ := vd.Info(cat)
				if cat == vd.Style {
					ui.Text(info.Label.In(loc)).Style(style.FontSize(px(t, fsCaption)))
					ui.Row().Key("styles").Style(style.Gap(px(t, sp1)), style.Wrap(true)).Children(func() {
						for _, op := range info.Options {
							on := d.attrs.HasStyle(op.ID)
							chip(op.Label.In(loc), "", on).OnClick(func() {
								defer a.bump()
								if on = !on; on {
									a.designCleared(d.pick(vd.Style, op.ID))
								} else {
									d.attrs = d.attrs.Without(vd.Style, op.ID)
								}
							})
						}
					})
					continue
				}
				labels := []string{i18n.T("Auto")}
				ids := []string{""}
				for _, op := range info.Options {
					labels, ids = append(labels, op.Label.In(loc)), append(ids, op.ID)
				}
				cur := labels[max(slices.Index(ids, d.attrs.Value(cat)), 0)]
				ui.Row().Key("cat-"+string(cat)).Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
					ui.Text(info.Label.In(loc)).Style(style.FontSize(px(t, fsCaption)), style.Width(px(t, 110)), style.NoShrink(true))
					uiSelect(localPtr(&cur), labels).Key("pick-" + string(cat)).Label(info.Label.In(loc)).Style(style.Grow(1)).OnChange(func() {
						a.pullPtr(&cur)
						defer a.bump()
						if i := slices.Index(labels, cur); i >= 0 {
							a.designCleared(d.pick(cat, ids[i]))
						}
					})
				})
			}
			a.designSeed()
		})
	}
}

func (a *app) designCleared(cs []vd.Cleared) {
	if s := clearedText(cs); s != "" {
		a.toast(s)
	}
}

func (a *app) designSeed() {
	c := ui.Current()
	t := curTheme(c)
	d := &a.design
	ui.Row().Key("design-seed").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center), style.Width(px(t, 110)), style.NoShrink(true)).Children(func() {
			ui.Text(i18n.T("Seed")).Style(style.FontSize(px(t, fsCaption)))
			infoTip(i18n.T("The seed keeps the voice's identity while you change the details."))
		})
		numberInput(usePtr(a, &d.seed), 0, float64(vd.MaxSeed), 1, numOpts{Label: i18n.T("Seed"), Grow: true})
		iconButton(icons.Refresh, i18n.T("New seed")).Tooltip(i18n.T("Another voice with the same description")).OnClick(func() {
			defer a.bump()
			d.seed = float64(vd.NewSeed())
		})
	})
}

// designSavedVoices lists the saved designed voices: a click restores one.
func (a *app) designSavedVoices() {
	c := ui.Current()
	t := curTheme(c)
	d := &a.design
	var designed []*core.Voice
	for i := range a.voices {
		if a.voices[i].Kind == core.VoiceDesigned {
			designed = append(designed, &a.voices[i])
		}
	}
	if len(designed) == 0 {
		return
	}
	collapsible(i18n.N(len(designed), "%d saved design", "%d saved designs", len(designed)), usePtr(a, &d.savedOpen), nil, func() {
		ui.Column().Style(style.Gap(px(t, sp1))).Children(func() {
			for _, v := range designed {
				hover := ui.NewSignal(false)
				playing := a.voicePlaying(v)
				row := ui.Row().Key("saved-"+v.ID).Style(style.Gap(px(t, sp2)), style.Align(style.Center))
				row.OnHover(func(in bool) { hover.Set(in) })
				row.Children(func() {
					a.voiceOrb(voiceOrbOpts{ID: v.ID, Name: v.Name, Img: a.portrait(v), Size: listThumbD, Playing: playing, Hover: hover})
					truncText(v.Name).Style(style.Grow(1))
					label, ic := i18n.T("Preview"), icons.Play
					if playing {
						label, ic = i18n.T("Stop"), icons.Pause
					}
					iconButton(ic, label).OnClick(func() {
						defer a.bump()
						a.playVoice(v)
					})
					ghostButton(i18n.T("Open")).OnClick(func() {
						defer a.bump()
						a.openDesignFor(v)
					})
				})
			}
		})
	})
}

// designModelDefault picks the draft's model when it has none it can
// use: the recommended designer first (presets: Qwen3-TTS VoiceDesign).
// It reports whether any model can design.
func (a *app) designModelDefault() bool {
	d := &a.design
	ms := designModels()
	if len(ms) == 0 {
		return false
	}
	if !slices.ContainsFunc(ms, func(m catalog.Entry) bool { return m.Label == d.model }) {
		d.model = ms[0].Label
		for _, r := range voiceCatalog().Recommended(catalog.WorkflowDesign, i18n.Locale()) {
			if slices.ContainsFunc(ms, func(m catalog.Entry) bool { return m.ID == r.ID }) {
				d.model = r.Label
				break
			}
		}
	}
	return true
}

// designTarget is the model picker and what it will be sent.
func (a *app) designTarget() {
	c := ui.Current()
	t := curTheme(c)
	d := &a.design
	ms := designModels()
	if len(ms) == 0 {
		banner(icons.DangerTriangle, style.Palette.Warning, i18n.T("No model here can design voices. Download one that can, such as %s, in Settings → Models & network.", modelRefID(idVoiceDesign)), func() {
			uiButton(i18n.T("Models")).Key("design-models").OnClick(func() {
				defer a.bump()
				a.navigate("/models")
			})
		})
		return
	}
	a.designModelDefault()
	e, _ := voiceCatalog().ByLabel(d.model)
	ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
		ui.Text(i18n.T("Model")).Style(style.FontWeight(600))
		ui.Box().Style(style.Grow(1), style.Basis(px(t, 200)), style.MaxWidth(px(t, 360))).Children(func() {
			a.modelPicker("design-model", catalog.WorkflowDesign, e, d.useModel, pickerOpts{Only: ms, Langs: []string{d.speechLang()}, Uses: designUses(d)})
		})
		if !e.Licence.Commercial {
			nc := e.Licence.Name + " · " + i18n.T("non-commercial use only")
			statusMark(icons.DangerTriangle, style.Palette.Warning, nc).Tooltip(nc).Style(style.Shrink(1))
		}
	})
	a.designDialectNote(e, ms)
	low, err := vd.Lower(designTarget(e), d.recipe(), vd.Options{Lang: designTextLang(d.speechLang())})
	if err != nil {
		return
	}
	// What the model will hear, behind ⓘ; in view only what it can't
	// say (decision D5, thread #42).
	loc := i18n.Locale()
	voice := low.Voice
	if voice == "" {
		voice = i18n.T("(nothing: the model picks a voice)")
	}
	ui.Column().Key("design-lowered").Style(style.Gap(px(t, sp1))).Children(func() {
		if low.DescriptionDropped && d.description != "" {
			statusMark(icons.DangerTriangle, style.Palette.Warning, i18n.T("This model only understands the details, not the description as written."))
		}
		if len(low.Dropped) > 0 {
			var parts []string
			for _, x := range low.Dropped {
				if op, ok := vd.Lookup(x.Category, x.ID); ok {
					parts = append(parts, op.Label.In(loc))
				}
			}
			statusMark(icons.DangerTriangle, style.Palette.Warning, i18n.T("%s can't express: %s", modelRef(e), strings.Join(parts, ", ")))
		}
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
			caption(i18n.T("What %s will hear", modelRef(e))).Style(style.TextColor(tok(t).Text3), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			infoTip(i18n.T("Sent to %s", modelRef(e)) + ": " + voice)
		})
	})
}
