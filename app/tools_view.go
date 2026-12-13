package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/llm"
	"github.com/hehehai/AudioSmith/internal/translate"
)

// toolsBody is the tools (A/B voices, Convert, Rate fit, Direction, File
// probe, Watermark): Developers' Tools tab (developers_view.go). Too
// narrow for the six tabs, they are a menu.
func (a *app) toolsBody() {
	c := ui.Current()
	t := curTheme(c)
	tabs := []string{i18n.T("A/B voices"), i18n.T("Convert"), i18n.T("Rate fit"), i18n.T("Direction"), i18n.T("File probe"), i18n.T("Watermark")}
	narrow := a.pageWidth() < px(t, 720)
	ui.Row().Children(func() {
		if narrow {
			dropButton(icons.RulerCrossPen, tabs[min(a.toolTab, len(tabs)-1)]).Label(i18n.T("Tool")).Style(s.NoShrink(true)).Menu(func(m *ui.Menu) {
				for i, l := range tabs {
					m.Item(l).Checked(i == a.toolTab).OnClick(func() {
						defer a.bump()
						a.toolTab = i
					})
				}
			})
			return
		}
		segmentedStyle(usePtr(a, &a.toolTab), tabs...).Key("tools-tab").Label(i18n.T("Tool"))
	})
	switch a.toolTab {
	case 0:
		a.abTool()
	case 1:
		a.convertTool()
	case 2:
		a.rateFitTool()
	case 3:
		a.directionTool()
	case 5:
		a.watermarkTool() // watermark_app.go (thread #14)
	default:
		a.probeTool()
	}
}

func toolIntro(text string) {
	caption(text).Style(s.Wrap(true))
}

// toolFile is a tool's chosen file: its name (or none) and Choose….
func toolFile(key, name string, busy bool, onChoose func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	fillCard().Key(key).Style(s.Padding(px(t, sp2), px(t, sp2), px(t, sp2), px(t, sp3))).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.FileText.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)), s.TextColor(k.Text2), s.NoShrink(true))
			truncText(name).Style(s.Grow(1))
			secondaryIconButton(icons.FolderOpen, i18n.T("Choose")).Label(i18n.T("Choose")).Disabled(busy).OnClick(func() {
				if onChoose != nil {
					onChoose()
				}
			})
		})
	})
}

// runRow shows a preview's state and its Play button.
func (a *app) runRow(key, title string, run *toolRun) {
	c := ui.Current()
	t := curTheme(c)
	card().Style(s.Padding(px(t, sp3))).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp3)), s.Align(s.Center)).Children(func() {
			if run != nil && run.busy {
				ui.Column().Style(s.Width(px(t, 32)), s.Height(px(t, 32)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() { ui.Spinner() })
			} else {
				playButton(run != nil && a.pl.Playing(run.key), true, 32).Disabled(run == nil || run.output == "").OnClick(func() {
					defer a.bump()
					a.playRun(run)
				})
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 2))).Children(func() {
				truncText(title).Style(s.FontWeight(600))
				switch {
				case run == nil:
					caption(i18n.T("Not made yet"))
				case run.busy:
					caption(i18n.T("Generating with %s…", run.model))
				case run.err != "":
					ui.Text(run.err).Style(s.FontSize(px(t, fsCaption)), s.TextColor(s.Palette.Danger))
				default:
					truncText(run.model).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2))
				}
			})
		})
	})
}

func (a *app) abTool() {
	c := ui.Current()
	t := curTheme(c)
	toolIntro(i18n.T("The same phrase in two voices, to compare them. Nothing is kept in the History."))
	abText := usePtr(a, &a.ab.text)
	ui.Field(i18n.T("Phrase"), func() {
		keepTextAreaCaret(a, &a.ab.text, ui.TextArea(abText)).Key("ab-text").Style(s.Height(px(t, 64))).Label(i18n.T("Phrase"))
	})
	labels := toolLabels(a.toolChoices())
	if a.ab.a == "" || !contains(labels, a.ab.a) {
		a.ab.a = labels[0]
	}
	if a.ab.b == "" || !contains(labels, a.ab.b) {
		a.ab.b = labels[min(1, len(labels)-1)]
	}
	ui.Row().Style(s.Gap(px(t, sp3)), s.Wrap(true)).Children(func() {
		ui.Field(i18n.T("Voice A"), func() {
			ui.Select(usePtr(a, &a.ab.a), labels).Key("ab-a").Label(i18n.T("Voice A")).Style(s.Width(px(t, 240))).OnChange(a.bump)
		})
		ui.Field(i18n.T("Voice B"), func() {
			ui.Select(usePtr(a, &a.ab.b), labels).Key("ab-b").Label(i18n.T("Voice B")).Style(s.Width(px(t, 240))).OnChange(a.bump)
		})
	})
	busy := a.ab.runs[0] != nil && a.ab.runs[0].busy || a.ab.runs[1] != nil && a.ab.runs[1].busy
	ui.Row().Children(func() {
		primaryButton(i18n.T("Compare")).Disabled(func() bool { return busy || strings.TrimSpace(abText.Get()) == "" }).OnClick(func() {
			defer a.bump()
			a.runAB()
		})
	})
	ui.Row().Style(s.Gap(px(t, sp3)), s.Wrap(true)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(px(t, 240)), s.MinWidth(0)).Children(func() { a.runRow("ab-0", "A · "+a.ab.a, a.ab.runs[0]) })
		ui.Column().Style(s.Grow(1), s.Basis(px(t, 240)), s.MinWidth(0)).Children(func() { a.runRow("ab-1", "B · "+a.ab.b, a.ab.runs[1]) })
	})
}

func (a *app) convertTool() {
	c := ui.Current()
	t := curTheme(c)
	cv := &a.cv
	toolIntro(i18n.T("Say it in another voice: AudioSmith listens to a recording, then speaks what it heard in a saved voice. The take lands in the History."))
	name := cv.name
	if name == "" {
		name = i18n.T("No recording chosen")
	} else if cv.duration > 0 {
		name += " · " + fmt.Sprintf("%.1f s", cv.duration)
	}
	toolFile("cv-file", name, cv.stage != "", a.chooseConvertFile)
	labels := toolLabels(a.toolChoices())
	if cv.voice == "" || !contains(labels, cv.voice) {
		cv.voice = labels[0]
	}
	ui.Field(i18n.T("Voice"), func() {
		ui.Select(usePtr(a, &cv.voice), labels).Key("cv-voice").Label(i18n.T("Voice")).Style(s.Width(px(t, 280)), s.Shrink(1), s.MinWidth(0)).OnChange(a.bump)
	})
	settingRow("cv-match", i18n.T("Match the recording's length"), i18n.T("%s aims at the length as it speaks; other models' takes are time-stretched to it, at the same pitch (up to twice as fast or slow).", modelRefID(idOmniVoice)), func() {
		ui.Switch(usePtr(a, &cv.match), "").Key("cv-match-switch").Label(i18n.T("Match the recording's length"))
	})
	ui.Row().Style(s.Gap(px(t, 8)), s.Align(s.Center)).Children(func() {
		primaryButton(i18n.T("Convert")).Disabled(cv.file == "" || cv.stage != "").OnClick(func() {
			defer a.bump()
			a.runConvert()
		})
		if cv.stage != "" {
			ui.Spinner()
			caption(cv.stage)
		}
	})
	if cv.err != "" {
		statusMark(icons.DangerCircle, s.Palette.Danger, cv.err).Tooltip(cv.err)
	}
	if cv.heard == "" && cv.note == "" && cv.take == nil {
		return
	}
	card().Children(func() {
		if cv.heard != "" {
			sectionTitle(i18n.T("What it heard"))
			ui.Text(cv.heard).Key("cv-heard").Selectable()
		}
		if cv.note != "" {
			banner(icons.InfoCircle, tok(t).Text2, cv.note, nil)
		}
		if tk := cv.take; tk != nil {
			ui.Row().Key("cv-take").Style(s.Gap(px(t, sp3)), s.Align(s.Center)).Children(func() {
				playButton(a.pl.Playing(tk.ID), true, 32).OnClick(func() {
					defer a.bump()
					a.play(tk)
				})
				ui.Text(i18n.T("Take ready · %.1f s", tk.AudioSeconds)).Style(s.Grow(1), s.MinWidth(0))
				ghostIconButton(icons.History, i18n.T("Open History")).Label(i18n.T("Open History")).OnClick(func() {
					defer a.bump()
					a.navigate("/history")
				})
			})
		}
	})
}

func (a *app) rateFitTool() {
	c := ui.Current()
	t := curTheme(c)
	rf := &a.rf
	toolIntro(i18n.T("Will a line fit its slot when spoken? A prediction from the language's speaking rate; a language model can propose a shorter version."))
	ui.Field(i18n.T("Line"), func() {
		keepTextAreaCaret(a, &rf.text, ui.TextArea(usePtr(a, &rf.text))).Key("rf-text").Style(s.Height(px(t, 64))).Label(i18n.T("Line")).OnChange(a.bump)
	})
	labels, _ := rateFitLangs()
	if rf.lang == "" {
		rf.lang = rateLangDefault()
	}
	ui.Row().Style(s.Gap(px(t, sp3)), s.Align(s.End), s.Wrap(true)).Children(func() {
		ui.Field(i18n.T("Language"), func() {
			ui.Select(usePtr(a, &rf.lang), labels).Key("rf-lang").Label(i18n.T("Language")).Style(s.Width(px(t, 200))).OnChange(a.bump)
		})
		ui.Field(i18n.T("Slot (seconds)"), func() {
			numberInput(usePtr(a, &rf.slot), 0.1, 600, 0.1, numOpts{Label: i18n.T("Slot (seconds)")})
		})
		ui.Field(i18n.T("Speed"), func() {
			numberInput(usePtr(a, &rf.speed), 0.5, 2, 0.05, numOpts{Label: i18n.T("Speed")})
		})
	})
	canRewrite := a.llmCan(llm.SkillFitRewrite)
	desc := i18n.T("Asks the writing-help model for a version that fits, when the line overflows.")
	if !canRewrite {
		desc = i18n.T("Set up a language model in Settings → Writing help to get shorter versions.")
	}
	settingRowNote("rf-rewrite", i18n.T("Suggest a shorter version"), desc, func() {
		ui.Switch(usePtr(a, &rf.rewrite), "").Key("rf-rewrite-switch").Disabled(!canRewrite).Label(i18n.T("Suggest a shorter version"))
	})
	ui.Row().Style(s.Gap(px(t, 8)), s.Align(s.Center)).Children(func() {
		primaryButton(i18n.T("Check")).Disabled(rf.busy || strings.TrimSpace(rf.text) == "" || rf.slot <= 0).OnClick(func() {
			defer a.bump()
			a.runRateFit()
		})
		if rf.busy {
			ui.Spinner()
		}
	})
	if rf.err != "" {
		statusMark(icons.DangerCircle, s.Palette.Danger, rf.err).Tooltip(rf.err)
	}
	if res := rf.res; res != nil {
		card().Children(func() {
			fitRow("rf-fit", i18n.T("As written"), res.Fit)
			if res.Rewrite != "" {
				ui.Box().Style(s.Height(1), s.Background(tok(t).Line))
				ui.Text(res.Rewrite).Key("rf-rw").Selectable()
				if res.RewriteFit != nil {
					fitRow("rf-rw-fit", i18n.T("Shorter version"), *res.RewriteFit)
				}
			}
		})
	}
}

// fitRow shows a prediction.
func fitRow(key, title string, f translate.Fit) {
	c := ui.Current()
	t := curTheme(c)
	col, verdict, ic := s.Palette.Success, i18n.T("Fits"), icons.CheckCircle
	switch f.Verdict {
	case translate.FitTight:
		col, verdict, ic = s.Palette.Warning, i18n.T("Tight"), icons.DangerTriangle
	case translate.FitOverflow:
		col, verdict, ic = s.Palette.Danger, i18n.T("Too long"), icons.CloseCircle
	}
	ui.Row().Key(key).Style(s.Gap(px(t, sp3)), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Text(title).Style(s.FontWeight(600), s.Width(px(t, 120)))
		statusMark(ic, col, verdict).Style(s.Width(px(t, 90)))
		caption(i18n.T("%.1f s spoken for a %.1f s slot (%.0f%%)", f.Predicted, f.Slot, f.Ratio*100)).Style(s.Grow(1), s.Basis(px(t, 180)))
	})
}

func (a *app) directionTool() {
	c := ui.Current()
	t := curTheme(c)
	d := &a.dir
	toolIntro(i18n.T("Direct a line as you would an actor: “more urgent, a little scared”. AudioSmith turns the note into emotions, an instruction for models that take one, and rate, pitch and energy."))
	dirNote := usePtr(a, &d.note)
	ui.Field(i18n.T("Note"), func() {
		keepTextInputCaret(a, &d.note, ui.TextInput(dirNote).Placeholder(i18n.T("warm and slow, like a bedtime story"))).Key("dir-note").Label(i18n.T("Note"))
	})
	if strings.TrimSpace(d.note) != "" {
		a.warmLocalLLM(llm.SkillDirectionParse) // a note is being written: load the model meanwhile (local_llm_warm.go)
	}
	ui.Row().Style(s.Gap(px(t, 8)), s.Align(s.Center)).Children(func() {
		primaryButton(i18n.T("Read the note")).Disabled(func() bool { return d.busy || strings.TrimSpace(dirNote.Get()) == "" }).OnClick(func() {
			defer a.bump()
			a.runDirection()
		})
		if d.busy {
			ui.Spinner()
			switch {
			case d.waiting:
				caption(i18n.T("Waiting for the current job to finish…"))
			case d.warming:
				caption(i18n.T("Loading model…"))
			}
		}
		via := i18n.T("Keywords (set up a language model in Settings → Writing help for finer readings)")
		if a.llmCan(llm.SkillDirectionParse) {
			via = i18n.T("With the writing-help language model")
		}
		infoTip(via)
	})
	res := d.res
	if res == nil {
		return
	}
	if res.Fallback == coachFallbackBusy {
		caption(i18n.T("The engine was busy with another job, so the note was read by keywords."))
	}
	card().Style(s.Gap(px(t, 6))).Children(func() {
		row := func(k, label, value string) {
			ui.Row().Key(k).Style(s.Gap(px(t, sp3))).Children(func() {
				ui.Text(label).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2), s.Width(px(t, 120)), s.NoShrink(true))
				ui.Text(value).Style(s.Grow(1), s.MinWidth(0)).Selectable()
			})
		}
		row("emo", i18n.T("Emotions"), orDash(strings.Join(res.Emotions, ", ")))
		row("ins", i18n.T("Instruction"), orDash(res.Instruct))
		row("rate", i18n.T("Rate"), fmt.Sprintf("%+.0f%%", res.Rate*100))
		row("pitch", i18n.T("Pitch"), fmt.Sprintf("%+.1f st", res.Pitch))
		row("energy", i18n.T("Energy"), fmt.Sprintf("%+.2f", res.Energy))
		if res.TranslateHint != "" {
			row("hint", i18n.T("For translators"), res.TranslateHint)
		}
	})
	e := directionModel(a.preset())
	ui.Row().Style(s.Gap(px(t, 8)), s.Align(s.Center)).Children(func() {
		secondaryIconButton(icons.Play, i18n.T("Hear it")).Label(i18n.T("Hear it")).Disabled(d.preview != nil && d.preview.busy || res.Instruct == "").OnClick(func() {
			defer a.bump()
			a.previewDirection()
		})
		caption(i18n.T("A sample line with %s", modelRef(e))).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
	})
	if d.preview != nil {
		a.runRow("dir-run-row", i18n.T("Sample"), d.preview)
	}
}

func (a *app) probeTool() {
	p := &a.prb
	toolIntro(i18n.T("What a media file holds: container, codec, sample rate, channels, length, video. Read by the engine's media worker."))
	name := p.file
	if name == "" {
		name = i18n.T("No file chosen")
	}
	toolFile("prb-file", name, p.busy, a.chooseProbeFile)
	if p.busy {
		ui.Spinner()
	}
	if p.err != "" {
		statusMark(icons.DangerCircle, s.Palette.Danger, p.err).Tooltip(p.err)
	}
	if p.out != "" {
		a.codeBlock("probe", integBlock{Title: i18n.T("Result"), Lang: "json", Code: p.out})
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
