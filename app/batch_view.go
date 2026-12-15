package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/store"
)

// batchPage is /batch: the setup (videos, languages, voice) beside the
// queue, or above it when the window is narrow.
func (a *app) batchPage() {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	b := &a.batch
	if len(b.jobs) > 0 {
		a.everySecond() // the queue's progress is live (live.go)
	}
	side := px(t, inspectorWidth+40)
	stacked := a.pageWidth()-side < px(t, 440)
	pageHeader(i18n.T("Batch dubbing"), func() {
		label := i18n.T("Dub page")
		var btn ui.Element
		if stacked {
			btn = iconButton(dubIcon, label)
		} else {
			btn = ghostIconButton(dubIcon, label).Label(label)
		}
		btn.OnClick(func() {
			defer a.bump()
			a.navigate("/dub")
		})
	})
	right := px(t, sp5) // before the line beside the queue
	if stacked {
		right = gutterR(t)
	}
	setup := func() {
		// On the page's left gutter, in the column or stacked.
		ui.Column().Style(style.Padding(bodyTop(t), right, px(t, sp5), gutterL(t)), style.Gap(px(t, sp3))).Children(func() {
			a.batchSetup()
			ui.Box().Style(style.Height(1), style.Background(k.Line))
			a.batchWatchPanel()
		})
	}
	if stacked {
		scrollView(a, "batch-stack").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			setup()
			ui.Column().Style(style.Padding(bodyTop(t), gutterR(t), px(t, sp5), gutterL(t)), style.Gap(px(t, sp2)), style.MinHeight(px(t, 240))).Children(func() {
				a.batchQueue(true)
			})
		})
	} else {
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			scrollView(a, "batch-side").Style(style.Width(side), style.NoShrink(true)).Children(setup)
			ui.Box().Style(style.Width(1), style.Background(k.Line))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(bodyTop(t), gutterR(t), px(t, sp4), px(t, sp6)), style.Gap(px(t, sp3))).Children(func() {
				a.batchQueue(false)
			})
		})
	}
	a.batchConfirm()
}

// batchSetup: the videos to add and the batch settings.
func (a *app) batchSetup() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := &a.batch
	s := &b.settings
	sectionHeading(i18n.T("Videos"))
	a.batchFilesZone()
	a.batchLangs(s)
	a.batchVoiceFields(s)
	dubSwitch("batch-bg", i18n.T("Keep background (music and effects)"), "", s.KeepBackground, false, func(v bool) {
		a.batchSetSettings(func(s *services.BatchSettings) { s.KeepBackground = v })
		a.bump()
	})
	if es := dubDialogueEntries(); len(es) > 0 { // thread #89: on unless turned off, as a new dub
		on := s.Dialogue != dub.DialogueOff
		info := i18n.T("Conversations in Chinese and English tracks are recorded together by %s, each line hearing the one before it (slower); other lines line by line.", modelRef(es[0]))
		dubSwitch("batch-dialogue", i18n.T("Multi-speaker dialogue"), info, on, false, func(val bool) {
			v := dub.DialogueOff
			if val {
				v = ""
			}
			a.batchSetSettings(func(s *services.BatchSettings) { s.Dialogue = v })
			a.bump()
		})
	}
	if ok, name := a.dubTranslatorReady(dub.Settings{Translator: s.Translator}); ok {
		caption(i18n.T("Translator: %s", name)).Style(style.TextColor(k.Text3))
	} else {
		a.translatorNeededCard("batch-needs", "batch-llm")
	}
	n, m := len(b.files), len(s.Targets)
	ui.Column().Style(style.Gap(px(t, sp2)), style.Margin(px(t, sp1), 0, 0, 0)).Children(func() {
		caption(i18n.N(n, "%d video", "%d videos", n) + " × " + i18n.N(m, "%d language", "%d languages", m) + " = " + i18n.N(n*m, "%d dub", "%d dubs", n*m))
		primaryButton(i18n.T("Add to queue")).Disabled(n == 0 || m == 0).OnClick(func() {
			defer a.bump()
			a.batchEnqueue()
		})
	})
	for _, e := range b.errs {
		ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
			iconMark(icons.DangerCircle, style.Palette.Danger, "")
			caption(e).Style(style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
		})
	}
}

// batchFilesZone is the drop zone with the videos to add.
func (a *app) batchFilesZone() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := &a.batch
	dropZone(t, ui.Column().Key("batch-drop").Style(style.Padding(px(t, sp2)), style.Gap(px(t, 2)), style.Radius(px(t, radiusCard))), a.batchDropped).Children(func() {
		if len(b.files) == 0 {
			caption(i18n.T("Drop videos here to dub them in a batch.")).Style(style.TextAlign(style.Center), style.Padding(px(t, sp2)))
		}
		for _, f := range b.files {
			ff := f
			ui.Row().Key("file-"+f).Style(style.Gap(px(t, 6)), style.Align(style.Center), style.Padding(0, 0, 0, px(t, sp2))).Children(func() {
				iconMark(dubIcon, k.Text2, "")
				truncText(filepath.Base(ff)).Style(style.FontSize(px(t, fsCaption)), style.Grow(1))
				iconButton(icons.Close, i18n.T("Remove %s", filepath.Base(ff))).OnClick(func() {
					defer a.bump()
					b.files = slices.DeleteFunc(b.files, func(x string) bool { return x == ff })
				})
			})
		}
		ui.Row().Style(style.Justify(style.Center)).Children(func() {
			ghostIconButton(icons.AddCircle, i18n.T("Add videos")).Label(i18n.T("Add videos")).OnClick(func() {
				defer a.bump()
				a.batchAddFiles()
			})
		})
	})
}

// batchLangs are the target languages, with Add.
func (a *app) batchLangs(s *services.BatchSettings) {
	c := ui.Current()
	t := curTheme(c)
	ui.Text(i18n.T("Dub into"))
	ui.Row().Key("batch-langs").Style(style.Gap(px(t, 4)), style.Wrap(true), style.Align(style.Center)).Children(func() {
		for _, l := range s.Targets {
			ll := l
			langChip("lang-"+l, l, false, func() {
				a.batchSetSettings(func(s *services.BatchSettings) {
					s.Targets, s.TargetsAuto = slices.DeleteFunc(s.Targets, func(x string) bool { return x == ll }), false
				})
			})
		}
		dropButton(icons.AddCircle, i18n.T("Add")).Style(style.NoShrink(true)).Menu(func(m *ui.Menu) {
			for _, l := range dubTargetLangs {
				if !slices.Contains(s.Targets, l) {
					ll := l
					m.Item(dubLangName(l)).OnClick(func() {
						a.batchSetSettings(func(s *services.BatchSettings) { s.Targets, s.TargetsAuto = append(s.Targets, ll), false })
						a.bump()
					})
				}
			}
		})
	})
	if s.TargetsAuto {
		caption(dubAutoTargetHint()).Style(style.TextColor(tok(t).Text3))
	}
}

// batchVoiceFields are the voice and the voice model.
func (a *app) batchVoiceFields(s *services.BatchSettings) {
	// Voice.
	choices := []dubVoiceChoice{{"", i18n.T("Auto · each speaker's own voice"), ""}, {dub.VoiceDefault, i18n.T("Default voice"), ""}}
	model := firstOf(s.Model, a.dubDefaultModel())
	e := entryFor(model)
	for i := range a.voices {
		v := &a.voices[i]
		if ok, _ := voiceUsable(v, e); ok {
			choices = append(choices, dubVoiceChoice{v.ID, v.Name, i18n.T("Saved voices")})
		}
	}
	for _, pr := range dubPresets() {
		choices = append(choices, dubVoiceChoice{dub.PresetPrefix + pr.ID, pr.Name.In(i18n.Locale()), i18n.T("Design presets")})
	}
	// A preset no longer offered (thread #94) that the settings still name.
	if id, ok := strings.CutPrefix(s.Voice, dub.PresetPrefix); ok && !slices.ContainsFunc(choices, func(ch dubVoiceChoice) bool { return ch.ref == s.Voice }) {
		if pr, ok := dubPreset(id); ok {
			choices = append(choices, dubVoiceChoice{s.Voice, pr.Name.In(i18n.Locale()), i18n.T("Design presets")})
		}
	}
	labels := make([]string, len(choices))
	refs := make([]string, len(choices))
	for i, ch := range choices {
		labels[i], refs[i] = ch.label, ch.ref
		if ch.group != "" {
			labels[i] = ch.group + " · " + ch.label
		}
	}
	cur := labels[max(slices.Index(refs, s.Voice), 0)]
	ui.Field(i18n.T("Voice"), func() {
		ui.Select(localPtr(&cur), labels).Key("batch-voice").Label(i18n.T("Voice")).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			ref := refs[slices.Index(labels, cur)]
			a.batchSetSettings(func(s *services.BatchSettings) { s.Voice = ref })
		})
	})
	models := dubTTSModels()
	mnames := []string{i18n.T("Automatic")}
	mrepos := []string{""}
	for _, e := range models {
		mnames = append(mnames, e.DisplayName())
		mrepos = append(mrepos, e.Repo)
	}
	mcur := mnames[max(slices.Index(mrepos, s.Model), 0)]
	ui.Field(i18n.T("Voice model"), func() {
		ui.Select(localPtr(&mcur), mnames).Key("batch-model").Label(i18n.T("Voice model")).OnChange(func() {
			a.pullPtr(&mcur)
			defer a.bump()
			repo := mrepos[slices.Index(mnames, mcur)]
			a.batchSetSettings(func(s *services.BatchSettings) { s.Model = repo })
		})
	})
}

// batchWatchPanel is the watch folder.
func (a *app) batchWatchPanel() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	w := a.batch.watch
	ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
		sectionHeading(i18n.T("Watch folder"))
		infoTip(i18n.T("New videos dropped into the folder join the queue with the settings above (checked every 5 s, once a file stops growing). Files already there are left alone."))
	})
	if !w.Active {
		ui.Row().Children(func() {
			ghostIconButton(icons.FolderOpen, i18n.T("Watch a folder")).Label(i18n.T("Watch a folder")).Disabled(len(a.batch.settings.Targets) == 0).OnClick(func() {
				defer a.bump()
				a.batchWatchChoose()
			})
		})
		return
	}
	fillCard().Style(style.Gap(px(t, 4)), style.Padding(px(t, sp3))).Children(func() {
		state := i18n.T("Watching")
		col := k.Success
		if w.Paused {
			state, col = i18n.T("Paused"), k.G[5]
		}
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
			statusDot(col)
			truncText(state+" · "+shortPath(w.Dir)).Style(style.FontSize(px(t, fsCaption)), style.Grow(1))
		})
		caption(i18n.N(w.Added, "%d video added", "%d videos added", w.Added))
		if w.Err != "" {
			caption(w.Err).Style(style.TextColor(style.Palette.Danger))
		}
		ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
			if w.Paused {
				ui.Button(i18n.T("Resume watching")).Key("watch-resume").OnClick(func() {
					defer a.bump()
					a.batchWatchPause(false)
				})
			} else {
				ui.Button(i18n.T("Pause")).Key("watch-pause").OnClick(func() {
					a.batchWatchPause(true)
					a.bump()
				})
			}
			ghostButton(i18n.T("Stop")).OnClick(func() {
				defer a.bump()
				a.batchWatchStop()
			})
		})
	})
}

// batchQueue is the tabs (a segmented control) and the job cards;
// stacked, the page scrolls as a whole.
func (a *app) batchQueue(stacked bool) {
	c := ui.Current()
	t := curTheme(c)
	b := &a.batch
	var tabs [3][]store.DubRecord
	for _, r := range b.items {
		switch a.batchStatus(r.ID) {
		case "active":
			tabs[0] = append(tabs[0], r)
		case "done":
			tabs[1] = append(tabs[1], r)
		default:
			tabs[2] = append(tabs[2], r)
		}
	}
	ui.Row().Children(func() {
		segmentedTabs("batch-tabs", usePtr(a, &b.tab), i18n.T("Active (%d)", len(tabs[0])), i18n.T("Completed (%d)", len(tabs[1])), i18n.T("Failed (%d)", len(tabs[2]))).
			Label(i18n.T("Queue")).Style(style.Shrink(1), style.MinWidth(0))
	})
	tabIdx := min(max(b.tab, 0), 2)
	list := tabs[tabIdx]
	if len(list) == 0 {
		empty := []string{i18n.T("No active dubs. Add videos on the left."), i18n.T("Nothing has completed yet."), i18n.T("No failed dubs.")}[tabIdx]
		animatedTabContent("batch-queue", tabIdx, func() {
			emptyState(batchIcon, empty, "", nil).Style(style.MinHeight(px(t, 160)))
		})
		return
	}
	cards := func() {
		animatedTabContent("batch-queue", tabIdx, func() {
			ui.Column().Style(style.Gap(px(t, sp2))).Children(func() {
				for _, r := range list {
					a.batchCard(r)
				}
			})
		})
	}
	if stacked {
		cards()
		return
	}
	scrollView(a, "batch-list").Style(style.Grow(1)).Children(cards)
}

// batchCard is one video of the queue: a flat card with its title,
// languages and state, Export ▾ / Retry, Open, and ⋯ (Delete).
func (a *app) batchCard(r store.DubRecord) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := &a.batch
	p := b.docs[r.ID]
	id := r.ID
	status := a.batchStatus(id)
	menu := func(m *ui.Menu) {
		styleMenu(m)
		m.Item(i18n.T("Open in the Dub page")).OnClick(func() {
			defer a.bump()
			a.openDubAny(id)
		})
		m.Separator()
		m.Item(i18n.T("Delete")).OnClick(func() {
			defer a.bump()
			b.confirm = id
		})
	}
	cd := card().Style(style.Padding(px(t, sp3), px(t, sp4)), style.Gap(px(t, 6)))
	cd.ContextMenu(menu) // the ⋯'s items on a secondary click too
	cd.Children(func() {
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
			iconMark(dubIcon, k.Text2, "")
			ui.Text(firstOf(r.Title, filepath.Base(r.Source))).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
			for _, l := range r.Languages {
				tagChip(l)
			}
			moreMenu(i18n.T("Dub actions"), menu)
		})
		meta := []string{i18n.DateTime(r.CreatedAt)}
		if r.Duration > 0 {
			meta = append(meta, tlClock(r.Duration))
		}
		caption(strings.Join(meta, " · ")).Style(style.SingleLine(true), style.Ellipsis("…"))
		switch status {
		case "active":
			ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
				// The stage and the bar are live (live.go); Cancel stays.
				a.liveRegion(func() {
					j := batchRunning(b.jobs[id])
					stage := i18n.T("Queued")
					if j.ID != "" && j.State == jobs.StateRunning {
						stage = dubStageName(dubStageOfKind(j.Kind))
						var pp dubJobParams
						dubJSON(j.Params, &pp)
						if pp.Lang != "" {
							stage = dubLangName(pp.Lang) + " · " + stage
						}
						if j.Progress.Message != "" && strings.Contains(j.Progress.Message, "/") {
							stage += " " + j.Progress.Message
						}
					}
					if j.ID != "" && j.State == jobs.StateRunning {
						ui.Spinner()
					} else {
						statusDot(k.G[5])
					}
					ui.Text(stage).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
					if j.Progress.Fraction > 0 {
						ui.ProgressBar(j.Progress.Fraction).Style(style.Width(px(t, 120)), style.Shrink(1))
					}
				})
				ghostButton(i18n.T("Cancel")).OnClick(func() {
					defer a.bump()
					a.batchCancel(id)
				})
			})
		case "done":
			ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
				iconMark(icons.CheckCircle, k.Success, "")
				caption(i18n.T("Done")).Style(style.Grow(1))
				if p != nil {
					dropButton(icons.Export, i18n.T("Export")).Style(style.NoShrink(true)).Menu(func(m *ui.Menu) {
						for _, l := range p.Targets {
							ll := l
							m.Item(i18n.T("Export %s", dubLangName(ll))).Disabled(p.Track(ll).File == "").OnClick(func() {
								defer a.bump()
								a.batchExport(id, ll)
							})
						}
					})
				}
			})
		default:
			why := i18n.T("Stopped before it finished.")
			if p != nil {
				for _, k := range p.Failed() {
					st := p.Stages[k]
					why = fmt.Sprintf("%s: %s", dubStageName(dubStageOfKind("dub."+strings.Split(k, ":")[0])), dubErrorText(&jobs.Error{Code: st.Code, Message: st.Message}))
					break
				}
			}
			ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
				iconMark(icons.DangerCircle, style.Palette.Danger, "")
				caption(why).Style(style.TextColor(style.Palette.Danger), style.MaxLines(3), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0)).Tooltip(why)
				ui.Button(i18n.T("Retry")).Key("retry").OnClick(func() {
					defer a.bump()
					a.batchRetry(id)
				})
			})
		}
	})
}

// batchRunning is the running (else the oldest) job of a project.
func batchRunning(m map[string]jobs.Job) jobs.Job {
	var best jobs.Job
	for _, j := range m {
		if j.State == jobs.StateRunning {
			return j
		}
		if best.ID == "" || j.Created.Before(best.Created) {
			best = j
		}
	}
	return best
}

// openDubAny opens a project (the batch's too) on the Dub page.
func (a *app) openDubAny(id string) { a.openDub(id) }

// batchConfirm asks before deleting a queued video's dub.
func (a *app) batchConfirm() {
	b := &a.batch
	if b.confirm == "" {
		return
	}
	openSig := ui.NewSignal(true)
	ui.Watch(openSig.Get, func(v, _ bool) {
		if !v && b.confirm != "" {
			b.confirm = ""
			a.bump()
		}
	})
	ui.AlertDialog(openSig, i18n.T("Delete this dub?"), i18n.T("The project and every file made for it are deleted. The source file is kept."),
		ui.AlertButton{Label: i18n.T("Delete"), Destructive: true, OnClick: func() {
			id := b.confirm
			b.confirm = ""
			a.deleteDub(id)
			a.bump()
		}},
		ui.AlertButton{Label: i18n.T("Cancel"), OnClick: func() {
			b.confirm = ""
			a.bump()
		}},
	)
}
