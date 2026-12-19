package main

// The Transcribe page's composer (a file, the recorder; the language,
// speakers and quality; the submit), the run and its error, and the list
// of transcripts (search, rows with ⋯); split from transcribe_view.go.

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dictation"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// trNeedNotice says the mode's model is not downloaded, with Download.
func (a *app) trNeedNotice() {
	e := a.trModel(a.trMode == 0)
	if ready, known := a.modelOnDisk(e); !known || ready {
		return
	}
	notice("tr-need-model", noticeWarn, i18n.T("Transcribing needs %s, which is not downloaded yet.", modelRef(e)), "", func() {
		m := a.model(e)
		label := i18n.T("Download")
		if m.downloading {
			label = i18n.T("Downloading…")
		}
		secondaryIconButton(icons.DownloadMinimalistic, label).Label(label).Disabled(m.downloading).OnClick(func() {
			defer a.bump()
			a.download(e)
		})
	}, nil)
}

// trComposer: the file (drop, Upload) or the recorder, then the
// language, speakers, quality and the submit.
func (a *app) trComposer() {
	c := ui.Current()
	t := c.Theme()
	busy := a.trJob != nil
	rec := a.trMic.phase != ""
	toolComposer("tr-composer", a.trComposerDrop, func() {
		switch {
		case rec:
			a.trRecorder(busy)
		case a.trPend != "":
			fileChip("tr-pend", icons.FileText, a.trPend, func() { a.trPend = "" })
		default:
			composerPrompt(transcribeIcon, i18n.T("Drop audio or video here"), i18n.T("WAV, MP3, M4A, FLAC, OGG, AAC — or a video"), a.toolCompact())
			ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true), style.Justify(style.Center)).Children(func() {
				ghostIconButton(icons.UploadMinimalistic, i18n.T("Upload")).Label(i18n.T("Choose a file")).OnClick(func() {
					defer a.bump()
					a.chooseTranscribeFile()
				})
				a.trRecordButtons(busy)
			})
			if a.toolCompact() {
				return
			}
		}
		if !rec && !a.toolCompact() {
			ui.Row().Key("tr-model-line").Style(style.Gap(px(t, 6)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				iconMark(icons.Box, tok(t).Text3, "")
				ui.Text(a.trModelLine()).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text3), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			})
		}
		if a.trMic.err != "" && !rec {
			caption(a.trMic.err).Style(style.TextColor(style.Palette.Danger), style.TextAlign(style.Center))
		}
	}, func() {
		a.trModelButton(busy)
		a.trLanguageButton(a.trModel(a.trMode == 0))
		a.trOutputFormatButton(busy)
		a.trSpeakersToggle(busy)
		ui.Spacer()
		a.trModeControl(busy)
		ready := a.trPend != "" && !busy
		submitButton(tip(i18n.T("Transcribe"), "↩"), ready).OnClick(func() {
			defer a.bump()
			path := a.trPend
			a.trPend = ""
			a.transcribeFile(path)
		})
	})
	if a.toolCompact() {
		return
	}
	hint := i18n.T("Turn on dictation in Settings → Dictation to dictate into any app.")
	if a.prefs.Dictation.Enabled { // off: its shortcut does nothing (the Mac check, #121)
		hint = i18n.T("Dictate into any app with %s: the text is typed where your cursor is. Set it up in Settings → Dictation.",
			dictation.GlyphsOf(a.prefs.Dictation.Shortcut))
	}
	caption(hint).Style(style.TextColor(tok(t).Text3))
}

// trComposerDrop holds the first audio or video file dropped.
func (a *app) trComposerDrop(paths []string) {
	for _, p := range paths {
		if trTakes(p) {
			a.trPend = p
			return
		}
	}
	a.toast(i18n.T("Drop an audio or video file."))
}

// trRecordButtons: Record, and the microphone's menu (its devices).
func (a *app) trRecordButtons(busy bool) {
	c := ui.Current()
	labels, ids := []string{i18n.T("System default")}, []string{""}
	for _, d := range a.clone.devices {
		labels, ids = append(labels, d.Name), append(ids, d.ID)
	}
	ghostIconButton(micIcon, i18n.T("Record")).Label(i18n.T("Record")).Disabled(busy).OnClick(func() {
		defer a.bump()
		a.trRecStart()
	})
	t := curTheme(c)
	k := tok(t)
	cur := max(slices.Index(ids, a.prefs.Transcribe.Device), 0)
	devBtn := ghostBase().Style(style.Height(controlH(t)), style.Padding(0, t.Space(2), 0, t.Space(2.5)), style.Gap(px(t, sp1)), style.Align(style.Center), style.MinWidth(0), style.Shrink(1), style.MaxWidth(px(t, 200))).Tooltip(i18n.T("Input device")).Label(i18n.T("Input device"))
	devBtn.Children(func() {
		ui.Text(labels[cur]).Style(style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
		ui.Icon(icons.AltArrowDown.Linear).Style(style.Width(px(t, 12)), style.Height(px(t, 12)), style.TextColor(k.Text3))
	})
	devBtn.Menu(func(m *ui.Menu) {
		for i, l := range labels {
			m.Item(l).Checked(i == cur).OnClick(func() {
				defer a.bump()
				id := ids[i]
				a.updateSettings(func(s *settings.Settings) { s.Transcribe.Device = id })
			})
		}
		m.Separator()
		// Shared by every recording (mic_aec.go); the hint is the tooltip
		// of the switch beside the Record button's other pickers.
		m.Item(i18n.T("Echo cancellation")).Checked(a.echoOn()).OnClick(func() {
			defer a.bump()
			a.setEcho(!a.echoOn())
		})
	})
}

// transcriptStatus shows why the last transcription failed, with its fix.
func (a *app) transcriptStatus() {
	c := ui.Current()
	t := c.Theme()
	if a.trErr == "" {
		return
	}
	card().Style(style.Gap(px(t, sp2)), style.Padding(px(t, sp3), px(t, sp4))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			iconMark(icons.DangerCircle, style.Palette.Danger, "")
			ui.Text(i18n.T("Transcription failed")).Style(style.FontWeight(600), style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
			iconButton(icons.Close, i18n.T("Dismiss")).OnClick(func() {
				defer a.bump()
				a.trErr, a.trRetry, a.trNeed = "", nil, nil
			})
		})
		caption(a.trErr).Style(style.TextColor(tok(t).Text)).Selectable()
		ui.Row().Style(style.Gap(px(t, sp2)), style.Wrap(true), style.Align(style.Center)).Children(func() {
			if a.trNeed == nil {
				a.reportLink(failure{key: "transcription", title: i18n.T("Transcription failed"), code: codeTranscribe, kind: kindTranscribe,
					where: "Speech to text", message: a.trErr})
			}
			if e := a.trNeed; e != nil {
				m := a.model(*e)
				label := i18n.T("Download %s", modelRef(*e))
				if m.downloading {
					label = i18n.T("Downloading…")
				}
				secondaryIconButton(icons.DownloadMinimalistic, label).Label(label).Disabled(m.downloading).OnClick(func() {
					defer a.bump()
					a.download(*e)
				})
			}
			if r := a.trRetry; r != nil {
				ghostIconButton(icons.Restart, i18n.T("Retry")).Label(i18n.T("Retry")).OnClick(func() {
					defer a.bump()
					a.queueTranscription(*r, true)
				})
			}
		})
	})
}

// trListView is the page (head on top: the composer, notices) and the
// transcripts (dictations too), the one being made on top; ghost rows
// when there are none. One ui.List: only the rows in view are built.
func (a *app) trListView(head func()) {
	list := a.shownTranscripts()
	narrow := a.toolNarrow()
	p := toolList{key: "transcribe-page", head: head, n: len(list),
		keyOf: func(i int) any { return list[i].ID },
		row:   func(i int) { a.trListRow(list[i], narrow) }}
	if len(a.trList) == 0 && a.trJob == nil {
		p.n = 0
	}
	p.lead = func() {
		switch {
		case len(a.trList) == 0 && a.trJob == nil:
			sub := i18n.T("Transcribe a file or a recording.")
			if a.prefs.Dictation.Enabled {
				sub = i18n.T("Transcribe a file or a recording, or dictate anywhere with %s.", dictation.GlyphsOf(a.prefs.Dictation.Shortcut))
			}
			ghostRows(4, transcribeIcon, i18n.T("No transcripts yet"), sub)
		case a.trJob != nil:
			a.trJobRow(narrow)
		case len(list) == 0:
			listNoMatch(i18n.T("No matching transcripts"))
		}
	}
	a.toolListPage(p)
}

// trJobRow is the transcription running: its title, stage and bar, and
// Cancel.
func (a *app) trJobRow(narrow bool) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	j := a.trJob
	a.afterSecond(j.started) // the elapsed time; the stage and bar come with the job's updates
	listRow(listRowSpec{key: "tr-job", label: i18n.T("Transcribing %s", j.title)}, func() {
		listThumb(transcribeIcon, nil)
		// The stage, the time and the bar are live (live.go).
		cur := func() *trJob {
			if a.trJob != nil {
				return a.trJob
			}
			return j
		}
		a.liveRegion(func() {
			j := cur()
			listTitle(j.title, j.stage+" · "+formatDuration(a.since(j.started).Seconds()))
		})
		if !narrow {
			metaCell(noIcon, i18n.T("Language"), langName(a.prefs.Transcribe.Language), 112)
			metaCell(icons.ClockCircle, i18n.T("Length"), "", 76)
		}
		a.liveRegion(func() { listStatus(i18n.T("Transcribing"), true, max(cur().fraction, 0), k.Text2, 120) })
	}, func() {
		iconButton(icons.CloseCircle, i18n.T("Cancel")).Disabled(j.cancelling).OnClick(func() {
			defer a.bump()
			a.cancelTranscription()
		})
	})
}

// trListRow is a transcript: title and first words, language, length,
// when, and ⋯ (Open, Export, Dub, Read in Text to speech, Delete).
func (a *app) trListRow(tr core.Transcript, narrow bool) {
	id := tr.ID
	ic := icons.FileText
	if tr.Source == core.SourceDictation {
		ic = micIcon
	}
	title := transcriptTitle(tr)
	del := func() {
		a.selectTranscript(id)
		a.trConfirm = id
	}
	menu := func(m *ui.Menu) {
		m.Item(i18n.T("Open")).OnClick(func() {
			defer a.bump()
			a.selectTranscript(id)
		})
		m.Item(i18n.T("Export")).OnClick(func() {
			defer a.bump()
			a.selectTranscript(id)
			a.trExport = true
		})
		m.Separator()
		m.Item(i18n.X("action", "Dub")).Disabled(a.trMediaOf(tr) == "").OnClick(func() {
			defer a.bump()
			a.trToDub(tr)
		})
		m.Item(i18n.T("Read it in Text to speech")).OnClick(func() {
			defer a.bump()
			a.trToStudio(id)
		})
		m.Separator()
		m.Item(i18n.T("Delete")).OnClick(func() {
			defer a.bump()
			del()
		})
	}
	listRow(listRowSpec{key: "tr-item-" + id, label: title, del: del, menu: menu, menuTip: i18n.T("Transcript actions"), onClick: func() {
		a.selectTranscript(id)
		a.bump()
	}}, func() {
		listThumb(ic, nil)
		listTitle(title, trSubtitle(tr))
		if !narrow {
			metaCell(noIcon, i18n.T("Language"), langName(tr.Language), 112)
			metaCell(icons.ClockCircle, i18n.T("Length"), clock(tr.Duration), 76)
		}
		a.agoCell(i18n.T("Created"), tr.CreatedAt, 120)
	}, nil)
}

// trSubtitle is a transcript row's subtitle: the start of its clean-up or
// its text (Text joins every segment: an hour of speech, each frame).
func trSubtitle(tr core.Transcript) string {
	if tr.Clean != "" {
		return textHead(strings.TrimSpace(tr.Clean), trSubBytes)
	}
	return textHead(tr.TextPrefix(trSubBytes), trSubBytes)
}

// trSubBytes is how much of a transcript its row's subtitle holds.
const trSubBytes = 300

// trMediaOf is the media a transcript was made of: the file picked if it
// is still there, else the audio kept with it ("" none).
func (a *app) trMediaOf(tr core.Transcript) string {
	if tr.SourcePath != "" && fileExists(tr.SourcePath) {
		return tr.SourcePath
	}
	if tr.Audio != "" && a.trSvc != nil {
		if p := a.trSvc.AudioPath(tr); fileExists(p) {
			return p
		}
	}
	return ""
}

// trToDub makes a dub of a transcript's media, started at once, and
// shows it in the Dub list.
func (a *app) trToDub(tr core.Transcript) {
	path := a.trMediaOf(tr)
	if path == "" {
		a.toast(i18n.T("The file this transcript was made of is gone."))
		return
	}
	a.navigate("/dub")
	a.dubStartFile(path) // dub_list.go
}

// trToStudio reads transcript id in Text to speech (its text becomes the
// script).
func (a *app) trToStudio(id string) {
	if a.trDetail != nil && a.trDetail.ID == id {
		a.reuseTranscript()
		return
	}
	for _, tr := range a.trList {
		if tr.ID == id {
			full := tr
			a.trDetail = &full
			a.reuseTranscript()
			a.trDetail = nil
			if a.trSel == id {
				a.trSel = ""
			}
			return
		}
	}
}

// trTakes reports whether the page takes a file (by its extension).
func trTakes(path string) bool {
	return slices.Contains(transcribeExts, strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")))
}

// trRecorder is the recorder while it records: the time and level, and
// Stop (mono, 16 kHz: what speech models take); a spinner while it starts
// or finishes.
func (a *app) trRecorder(busy bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	m := &a.trMic
	a.trRecEnded()
	switch m.phase {
	case "recording":
		a.refreshAfter(100 * time.Millisecond)
		ui.Text(clock(time.Since(m.started).Seconds())).Style(style.FontSize(px(t, fsTitle)), style.FontWeight(600), style.Font(monoFont))
		ui.Meter(float64(levelFraction(m.level)), 0, 1, nil).Style(style.Width(px(t, 180))).Label(i18n.T("Input level"))
		if inputDetected(m.level) {
			ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
				statusDot(k.Success)
				caption(i18n.T("Input detected"))
			})
		} else {
			caption(i18n.T("No input detected")).Style(style.TextColor(k.Text3))
		}
		recordButton(i18n.T("Stop recording")).OnClick(func() {
			defer a.bump()
			a.trRecStop()
		})
	case "starting", "stopping":
		ui.Spinner()
		label := i18n.T("Starting…")
		if m.phase == "stopping" {
			label = i18n.T("Finishing…")
		}
		caption(label)
	}
}
