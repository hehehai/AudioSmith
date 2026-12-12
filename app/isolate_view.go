package main

// The Voice isolator's pages: /isolate (the composer, a note when its
// models are missing, the list) and /isolate/{id} (the stems: play,
// save; hand-offs to Speech to text and Dub).

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
)

// isolatePage is /isolate.
func (a *app) isolatePage() {
	head := pageHead{title: pageTitle("/isolate"), count: listCount(len(a.isoList), a.isoLoaded)}
	if len(a.isoList) > 0 {
		head.search = &headSearch{key: "iso-search", value: &a.isoQuery, placeholder: i18n.T("Search isolations")}
	}
	pageHeaderBar(head)
	a.isoListView(func() {
		a.isoNeedNotice()
		a.isoComposer()
		if a.isoErr != "" {
			notice("iso-err", noticeError, a.isoErr, "", nil, func() { a.isoErr = "" })
		}
	})
	a.isoConfirmDialog()
}

// isoNeedNotice: 「需要下载 X（size）」 with Download, while a model the
// isolator uses is missing.
func (a *app) isoNeedNotice() {
	missing, blocked := a.isoMissing()
	if len(missing) == 0 {
		return
	}
	var names []string
	var size int64
	downloading := false
	for _, e := range missing {
		names = append(names, modelRef(e)+" ("+humanBytes(e.Size)+")")
		size += e.Size
		downloading = downloading || a.model(e).downloading
	}
	text := i18n.T("Needs %s: download it to isolate voices.", strings.Join(names, ", "))
	if !blocked {
		text = i18n.T("Needs %s to denoise the voices; without it the voices are only separated.", strings.Join(names, ", "))
	}
	kind := noticeWarn
	if !blocked {
		kind = noticeInfo
	}
	notice("iso-need", kind, text, "", func() {
		label := i18n.T("Download (%s)", humanBytes(size))
		if downloading {
			label = i18n.T("Downloading…")
		}
		secondaryIconButton(icons.DownloadMinimalistic, label).Label(label).Disabled(downloading).OnClick(func() {
			defer a.bump()
			for _, e := range missing {
				a.download(e)
			}
		})
	}, nil)
}

// isoComposer: the file (drop, choose) and the submit.
func (a *app) isoComposer() {
	_, blocked := a.isoMissing()
	toolComposer("iso-composer", a.isoDropped, func() {
		if a.isoPend != "" {
			fileChip("iso-pend", icons.FileText, a.isoPend, func() { a.isoPend = "" })
			return
		}
		composerPrompt(isolateIcon, i18n.T("Drop audio or video here"), i18n.T("Get the voices alone, the music and effects, and the voices denoised."), a.toolCompact())
		ghostIconButton(icons.UploadMinimalistic, i18n.T("Upload")).Label(i18n.T("Choose a file")).OnClick(func() {
			defer a.bump()
			a.isoChoose()
		})
	}, func() {
		caption(i18n.T("On this Mac, with the models dubbing uses.")).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		ui.Spacer()
		submitButton(tip(i18n.T("Isolate voices"), "↩"), a.isoPend != "" && !blocked).OnClick(func() {
			defer a.bump()
			a.isoSubmit()
		})
	})
}

// isoListView is the page (head on top: the composer, notices) and the
// isolations searched; ghost rows when none. One ui.List: only the rows
// in view are built (perf review 11-02 H2).
func (a *app) isoListView(head func()) {
	narrow := a.toolNarrow()
	q := strings.ToLower(strings.TrimSpace(a.isoQuery))
	var rows []services.Isolation
	for _, x := range a.isoList {
		if q == "" || strings.Contains(strings.ToLower(x.Title), q) {
			rows = append(rows, x)
		}
	}
	a.toolListPage(toolList{key: "iso-page", head: head, n: len(rows),
		lead: func() {
			switch {
			case len(a.isoList) == 0:
				ghostRows(4, isolateIcon, i18n.T("No isolations yet"), i18n.T("Drop a song, a video or a noisy recording above: its stems show here."))
			case len(rows) == 0:
				listNoMatch(i18n.T("Nothing matches."))
			}
		},
		keyOf: func(i int) any { return rows[i].ID },
		row:   func(i int) { a.isoRow(rows[i], narrow) }})
}

// isoStatus is how far x is: its text, whether it runs, the bar's
// fraction (-1 none) and whether it failed.
func (a *app) isoStatus(x services.Isolation) (text string, running bool, frac float64, failed bool) {
	j := a.isoJob(x.ID)
	switch {
	case j.ID != "" && j.State == jobs.StateRunning:
		return isoStageText(j.Progress.Stage), true, max(determinate(j), 0), false
	case j.ID != "", x.State == services.IsolateQueued, x.State == services.IsolateRunning:
		return i18n.T("Waiting"), true, -1, false
	case x.State == services.IsolateDone:
		return i18n.T("Done"), false, -1, false
	case x.ErrorCode == jobs.CodeCancelled:
		return i18n.T("Stopped"), false, -1, false
	}
	return i18n.T("Failed"), false, -1, true
}

// isoStageText names an isolation's stage.
func isoStageText(stage string) string {
	switch stage {
	case "decoding":
		return i18n.T("Reading the file…")
	case "separating":
		return i18n.T("Separating voices and music…")
	case "denoising":
		return i18n.T("Removing noise…")
	}
	return i18n.T("Working…")
}

// isoRow is an isolation: its title and file, length, when, status, ⋯.
func (a *app) isoRow(x services.Isolation, narrow bool) {
	c := ui.Current()
	k := tok(c.Theme())
	id := x.ID
	ic := icons.Soundwave
	if x.Video {
		ic = dubIcon
	}
	del := func() { a.isoConfirm, a.isoConfirmOpen = id, true }
	menu := func(m *ui.Menu) {
		m.Item(i18n.T("Open")).OnClick(func() {
			defer a.bump()
			a.navigate("/isolate/" + id)
		})
		done := x.State == services.IsolateDone
		m.Item(i18n.T("Send to Speech to text")).Disabled(!done).OnClick(func() {
			defer a.bump()
			a.isoToTranscribe(x)
		})
		m.Item(i18n.T("Send to Dub")).OnClick(func() {
			defer a.bump()
			a.isoToDub(x)
		})
		m.Separator()
		m.Item(i18n.T("Delete")).OnClick(func() {
			defer a.bump()
			del()
		})
	}
	listRow(listRowSpec{key: "iso-row-" + id, label: x.Title, del: del, menu: menu, menuTip: i18n.T("Isolation actions"), onClick: func() {
		a.navigate("/isolate/" + id)
	}}, func() {
		listThumb(ic, nil)
		listTitle(x.Title, filepath.Base(x.Input))
		if !narrow {
			d := ""
			if x.Duration > 0 {
				d = clock(x.Duration)
			}
			metaCell(icons.ClockCircle, i18n.T("Length"), d, 76)
			metaCell(icons.CalendarMinimalistic, i18n.T("Created"), ago(x.CreatedAt), 120)
		}
		// Live (live.go): the running job's stage and bar follow its progress.
		a.liveRegion(func() {
			status, running, frac, failed := a.isoStatus(x)
			col := k.Text2
			if failed {
				col = k.Danger
			}
			listStatus(status, running, frac, col, 130)
		})
	}, nil)
}

// isoConfirmDialog asks before an isolation is deleted.
func (a *app) isoConfirmDialog() {
	if !a.isoConfirmOpen {
		return
	}
	ui.AlertDialog(usePtr(a, &a.isoConfirmOpen), i18n.T("Delete this isolation?"), i18n.T("Its stems are deleted. The file you dropped is kept."),
		ui.AlertButton{Label: i18n.T("Delete"), Destructive: true, OnClick: func() {
			a.isoConfirmOpen = false
			a.isoDelete(a.isoConfirm, true)
			a.bump()
		}},
		ui.AlertButton{Label: i18n.T("Cancel"), OnClick: func() {
			a.isoConfirmOpen = false
			a.bump()
		}},
	)
}

// isolationPage is /isolate/{id}: its stems with play and save, or how
// far it is, and the hand-offs.
func (a *app) isolationPage(id string) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	x, ok := a.isoByID(id)
	title := x.Title
	if !ok {
		title = a.isoTitleOf(id)
	}
	pageHeaderBar(pageHead{title: title, parent: pageTitle("/isolate"), up: "/isolate", tools: func(bool) {
		if !ok {
			return
		}
		moreMenu(i18n.T("Isolation actions"), func(m *ui.Menu) {
			m.Item(i18n.T("Delete")).OnClick(func() {
				defer a.bump()
				a.isoConfirm, a.isoConfirmOpen = id, true
			})
		})
	}})
	a.isoConfirmDialog()
	if !ok {
		if a.isoLoaded {
			emptyState(isolateIcon, i18n.T("This isolation is gone."), "", nil)
		}
		return
	}
	ui.ScrollView().Key("iso-detail").Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t))).Children(func() {
			ui.Column().Style(style.Gap(px(t, sp3))).Children(func() {
				ui.Column().Style(style.Gap(px(t, 2))).Children(func() {
					meta := []string{filepath.Base(x.Input)}
					if x.Duration > 0 {
						meta = append(meta, tlClock(x.Duration))
					}
					meta = append(meta, i18n.DateTime(x.CreatedAt))
					truncText(strings.Join(meta, " · ")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
				})
				a.isoDetailBody(x)
			})
		})
	})
}

// isoDetailBody: the run, its failure, or the stems and the hand-offs.
func (a *app) isoDetailBody(x services.Isolation) {
	c := ui.Current()
	t := curTheme(c)
	_, running, _, failed := a.isoStatus(x)
	switch {
	case running:
		// Live (live.go): the stage and the bar follow the job's progress.
		fillCard().Style(style.Gap(px(t, sp2))).Children(func() {
			a.liveRegion(func() {
				status, _, frac, _ := a.isoStatus(x)
				ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
					ui.Spinner()
					ui.Text(status).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
				})
				if frac >= 0 {
					ui.ProgressBar(frac).Label(status)
				}
			})
		})
		return
	case x.State != services.IsolateDone:
		text := orDash(x.Error)
		if x.ErrorCode == core.CodeDiskFull {
			text = diskFullText(nil)
		}
		if !failed {
			text = i18n.T("Stopped before it finished.")
		}
		notice("iso-failed", noticeError, text, "", func() {
			ui.Button(i18n.T("Retry")).Key("iso-retry").OnClick(func() {
				defer a.bump()
				a.isoRetry(x)
				a.navigate("/isolate")
			})
		}, nil)
		return
	}
	for _, s := range isoStems(x) {
		a.isoStemRow(x, s)
	}
	for _, w := range x.Warnings {
		if w == services.WarnNoDenoise {
			caption(i18n.T("The voices were not denoised: %s is not downloaded.", modelRef(isoDenoiser())))
		}
	}
	ui.Row().Key("iso-handoffs").Style(style.Gap(px(t, sp2)), style.Wrap(true), style.Margin(px(t, sp2), 0, 0)).Children(func() {
		ghostIconButton(transcribeIcon, i18n.T("Send to Speech to text")).Label(i18n.T("Send to Speech to text")).OnClick(func() {
			defer a.bump()
			a.isoToTranscribe(x)
		})
		ghostIconButton(dubIcon, i18n.T("Send to Dub")).Label(i18n.T("Send to Dub")).OnClick(func() {
			defer a.bump()
			a.isoToDub(x)
		})
	})
}

// isoStemRow is a stem: play, its name and what it is, Save.
func (a *app) isoStemRow(x services.Isolation, s isoStem) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	pid := "iso:" + x.ID + ":" + s.key
	card().Style(style.Direction(style.Horizontal), style.Gap(px(t, sp3)), style.Align(style.Center), style.Padding(px(t, sp2), px(t, sp3))).Children(func() {
		if a.pl.Playing(pid) {
			afterShown(200*time.Millisecond, a.bump)
		}
		playButton(a.pl.Playing(pid), false, 36).Label(i18n.T("Play %s", s.name)).OnClick(func() {
			defer a.bump()
			if err := a.pl.Toggle(pid, a.isoSvc.Path(x.ID, s.file)); err != nil {
				a.toastWarn(i18n.T("Can't play: %v", err))
			}
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2))).Children(func() {
			ui.Text(s.name).Style(style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"))
			ui.Text(s.about).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"))
		})
		save := i18n.T("Download")
		ghostIconButton(icons.DownloadMinimalistic, save).Label(i18n.T("Download %s", s.name)).Tooltip(i18n.T("Save a copy (WAV)")).OnClick(func() {
			defer a.bump()
			a.isoSaveStem(x, s)
		})
	})
}
