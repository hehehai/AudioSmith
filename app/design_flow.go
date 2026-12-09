package main

// Design a voice as a guided page (0.5 F4; after ElevenLabs' Voice
// Design): 描述 — the prompt box with the presets as chips under it, the
// line to hear, 「生成候选」 → 挑选 — three candidates (the same
// description, three seeds) to hear and pick → 保存 — a name and
// 「保存音色」 → 完成: 「试听」, 「用于文字转语音」. The details (attributes,
// seed) and the model fold under 细节与模型; a saved design reopens
// with its own recipe (openDesignFor).

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/gallery"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	vd "github.com/hehehai/AudioSmith/internal/voicedesign"
)

// designCandidates is how many candidates 「生成候选」 makes.
const designCandidates = 3

// designCand is a candidate: its take's id (voiceJobs) and seed.
type designCand struct {
	takeID string
	seed   int64
}

// Design's steps (designStep).
const (
	designDescribeStep = iota
	designPickStep
	designSaveStep
	designDoneStep
)

// designStep is where the draft is: no candidates yet, candidates to
// pick from, one picked, saved.
func (a *app) designStep() int {
	d := &a.design
	switch {
	case d.savedID != "" && a.findVoice(d.savedID) != nil && d.linked == d.savedID:
		return designDoneStep
	case d.picked >= 0 && d.picked < len(d.cands):
		return designSaveStep
	case len(d.cands) > 0:
		return designPickStep
	}
	return designDescribeStep
}

// startDesign opens Design: the draft as it was, or a new one after a
// voice was saved from it.
func (a *app) startDesign() {
	if a.designStep() == designDoneStep {
		script := a.design.script
		a.design.reset()
		a.design.script = script
	}
	a.navigate("/voices/new/design")
}

// candJob is candidate i's job, nil before it was asked for.
func (a *app) candJob(i int) *voiceJob {
	d := &a.design
	if i < 0 || i >= len(d.cands) {
		return nil
	}
	return a.voiceJobs[d.cands[i].takeID]
}

// candsRunning reports whether a candidate is still being made.
func (a *app) candsRunning() bool {
	for i := range a.design.cands {
		if a.candJob(i).running() {
			return true
		}
	}
	return false
}

// designGenerateCandidates makes three candidates of the draft: its seed,
// then two new ones. Picking one makes its seed the draft's.
func (a *app) designGenerateCandidates() {
	d := &a.design
	e, ok := voiceCatalog().ByLabel(d.model)
	if !ok || !canDesign(e) || strings.TrimSpace(d.script) == "" {
		return
	}
	lang := d.speechLang()
	base := d.recipe()
	d.cands, d.picked, d.savedID = nil, -1, ""
	for i := range designCandidates {
		r := base
		if i > 0 {
			r.Seed = vd.NewSeed()
		}
		low, err := vd.Lower(designTarget(e), r, vd.Options{Lang: designTextLang(lang)})
		if err != nil {
			a.toastWarn(err.Error())
			return
		}
		tk := core.Take{Text: strings.TrimSpace(d.script), Model: e.Repo, Voice: low.Voice, Seed: low.Seed,
			Language: modelLanguage(e, lang), VoiceID: d.linked}
		id := a.voiceGenerate("candidate", "cand-"+itoa(i), tk, a.designGenerateCandidates)
		if id == "" {
			return // the licence dialog: it runs again once accepted
		}
		d.cands = append(d.cands, designCand{takeID: id, seed: r.Seed})
	}
}

// pickCandidate makes candidate i the draft's voice: its seed.
func (a *app) pickCandidate(i int) {
	d := &a.design
	if i < 0 || i >= len(d.cands) {
		return
	}
	d.picked, d.seed = i, float64(d.cands[i].seed)
	if strings.TrimSpace(d.saveName) == "" {
		d.saveName = designNameGuess(d)
	}
	a.bump()
}

// designNameGuess is a name for the draft: its preset's, or the start of
// its description.
func designNameGuess(d *designState) string {
	for _, p := range gallery.Presets() {
		if p.ID == d.preset {
			return p.Name.In(i18n.Locale())
		}
	}
	r := []rune(strings.TrimSpace(d.description))
	if len(r) > 16 {
		r = r[:16]
	}
	return string(r)
}

// designSample is the take to keep as the saved voice's sample: the
// picked candidate's (or a preview's) when it is of the draft as it is.
func (a *app) designSample() *core.Take {
	key := a.designKey()
	for i := range a.design.cands {
		if j := a.candJob(i); j != nil && j.take != nil && a.designTakeKey(j.take) == key {
			return j.take
		}
	}
	if j := a.voiceJob("design", ""); j != nil && j.take != nil && a.designTakeKey(j.take) == key {
		return j.take
	}
	return nil
}

// designPage is /voices/new/design.
func (a *app) designPage() {
	c := ui.Current()
	t := c.Theme()
	d := &a.design
	d.reparse()
	a.syncLinked()
	title := i18n.T("Design a voice")
	if v := a.findVoice(d.linked); v != nil && a.designStep() != designDoneStep {
		title = i18n.T("Design · %s", v.Name)
	}
	pageHeaderBar(pageHead{title: title, parent: i18n.T("New voice"), up: "/voices/new", tools: func(bool) {
		ghostIconButton(icons.AddCircle, i18n.T("New design")).Label(i18n.T("New design")).OnClick(func() {
			defer a.bump()
			script := d.script
			d.reset()
			d.script = script
		})
		iconButton(icons.Widget, i18n.T("Discover voices")).Tooltip(i18n.T("Start from a voice in Discover voices")).OnClick(func() {
			defer a.bump()
			a.navigate("/voices/discover")
		})
	}})
	step := a.designStep()
	ui.ScrollView().Key("design-main").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), s.Gap(px(t, sp4))).Children(func() {
			stepper("design-steps", []string{i18n.T("Describe"), i18n.T("Pick"), i18n.T("Save"), i18n.T("Done")}, step, nil)
			if !a.designModelDefault() {
				a.designTarget() // says no model can design, with Models
			}
			a.designDescribe()
			a.designPresets()
			a.designScript(step)
			if len(d.cands) > 0 {
				a.designCandidatesView()
			}
			switch step {
			case designSaveStep:
				a.designSaveForm()
			case designDoneStep:
				a.designDoneView()
			}
			a.designFolded()
		})
	})
}

// designFolded are the details (attributes, seed), the model and the
// saved designs, folded under 细节与模型.
func (a *app) designFolded() {
	c := ui.Current()
	d := &a.design
	summary := d.attrs.Summary(i18n.Locale())
	if e, ok := voiceCatalog().ByLabel(d.model); ok {
		summary += " · " + e.DisplayName()
	}
	collapsible(i18n.T("Details and model"), usePtr(a, &d.detailsOpen), func() {
		if !d.detailsOpen {
			truncText(summary).Style(s.FontSize(px(c.Theme(), fsCaption)), s.TextColor(tok(c.Theme()).Text2), s.MaxWidth(px(c.Theme(), 320)))
		}
	}, func() {
		ui.Column().Style(s.Gap(px(curTheme(c), sp3))).Children(func() {
			a.designTarget()
			a.designDetails()
			a.designSavedVoices()
		})
	})
}

// designScript is the line the candidates say, its language, and
// 「生成候选」 (the primary until there are candidates).
func (a *app) designScript(step int) {
	c := ui.Current()
	t := curTheme(c)
	d := &a.design
	ui.Field(i18n.T("Line to hear"), func() {
		ui.TextArea(usePtr(a, &d.script)).Lines(1, 4).Placeholder(i18n.T("What should this voice say?")).Key("design-script").Label(i18n.T("Script"))
	})
	ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		ui.Icon(icons.Global.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)), s.TextColor(tok(t).Text2))
		ui.Autocomplete(usePtr(a, &d.language), voiceLanguages()).Placeholder(i18n.T("Auto")).Key("design-language").Label(i18n.T("Language")).
			Tooltip(i18n.T("Language")).Style(s.Width(px(t, 140)), s.Shrink(1), s.MinWidth(px(t, 80)))
		ui.Spacer()
		_, ok := voiceCatalog().ByLabel(d.model)
		label := i18n.T("Generate candidates")
		var genBtn ui.Element
		if step == designDescribeStep {
			genBtn = primaryButton(label)
		} else {
			label = i18n.T("Generate again")
			genBtn = ui.Button(label)
		}
		genBtn.Key("design-generate").Disabled(!ok || a.candsRunning() || strings.TrimSpace(d.script) == "").
			Tooltip(i18n.T("Three takes of this description, each with its own seed")).OnClick(func() {
			defer a.bump()
			a.designGenerateCandidates()
		})
	})
}

// designCandidatesView lists the candidates: ▶, its seed and length, and
// 「选这个」 (a check once picked).
func (a *app) designCandidatesView() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	d := &a.design
	ui.Column().Key("design-cands").Style(s.Gap(px(t, sp1))).Children(func() {
		ui.Text(i18n.T("Candidates")).Style(s.FontWeight(600)).Role(ui.RoleHeading)
		caption(i18n.T("Listen, then pick the one you like."))
		for i := range d.cands {
			j := a.candJob(i)
			on := d.picked == i
			rowAttrs := []s.Attr{s.Gap(px(t, sp2)), s.Align(s.Center), s.Padding(px(t, sp2)), s.Radius(px(t, radiusCard)), s.BorderWidth(1), s.BorderColor(k.Line)}
			if on {
				rowAttrs = append(rowAttrs, s.Background(k.Selected), s.BorderColor(k.Accent))
			}
			row := ui.Row().Key("cand-" + itoa(i)).Style(rowAttrs...)
			row.Children(func() {
				name := i18n.T("Candidate %d", i+1)
				switch {
				case j == nil:
					return
				case j.running():
					ui.Spinner()
					ui.Text(name).Style(s.FontWeight(600))
					caption(j.status).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
				case j.err != "":
					ui.Icon(icons.DangerCircle.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)), s.TextColor(s.Palette.Danger), s.NoShrink(true))
					ui.Text(name).Style(s.FontWeight(600))
					ui.Text(j.err).Style(s.FontSize(px(t, fsCaption)), s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0), s.MaxLines(2), s.Ellipsis("…")).Tooltip(j.err)
					if j.needDownload != nil {
						dl := *j.needDownload
						secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Download")).Label(i18n.T("Download")).OnClick(func() {
							defer a.bump()
							a.download(dl)
						})
					}
				default:
					take := j.take
					playButton(a.pl.Playing(take.ID), true, 32).OnClick(func() {
						defer a.bump()
						a.play(take)
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
						ui.Text(name).Style(s.FontWeight(600))
						caption(i18n.T("%.1f s · seed %d", take.AudioSeconds, d.cands[i].seed))
					})
					if on {
						statusMark(icons.CheckCircle, k.AccentInk, i18n.T("Picked"))
					} else {
						idx := i
						ui.Button(i18n.T("Pick this one")).Key("pick").OnClick(func() {
							a.pickCandidate(idx)
							a.bump()
						})
					}
				}
			})
		}
	})
}

// designSaveForm is 保存: the name and 「保存音色」 (the primary).
func (a *app) designSaveForm() {
	c := ui.Current()
	t := curTheme(c)
	d := &a.design
	ui.Row().Key("design-save-row").Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.TextInput(usePtr(a, &d.saveName)).Placeholder(i18n.T("Name")).Key("design-name").Label(i18n.T("Profile name")).Style(s.Grow(1), s.Basis(px(t, 200)), s.MinWidth(0), s.MaxWidth(px(t, 360)))
		label := i18n.T("Save voice")
		if v := a.findVoice(d.linked); v != nil && v.Name == strings.TrimSpace(d.saveName) {
			label = i18n.T("Update voice")
		}
		primaryButton(label).Disabled(strings.TrimSpace(d.saveName) == "").OnClick(func() {
			defer a.bump()
			a.designSave()
		})
	})
}

// designDoneView is 完成: the voice saved, and the hand-offs.
func (a *app) designDoneView() {
	if v := a.findVoice(a.design.savedID); v != nil {
		a.savedVoiceCard("design-done", "design", v, nil)
	}
}
