package main

// The Transcribe page's open transcript: header and exports, the player
// and the clean-up; split from transcribe_view.go.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// transcriptDetail is the transcript shown: its title and actions (Copy,
// Export ▾, Reuse as script, ⋯ Delete), the player, the clean-up and the
// segments.
func (a *app) transcriptDetail() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	tr := a.trDetail
	if tr == nil {
		ui.Row().Style(s.Gap(px(t, sp2))).Children(func() {
			ui.Spinner()
			caption(i18n.T("Reading the transcript…"))
		})
		return
	}
	ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Gap(px(t, 2)), s.Grow(1), s.MinWidth(0)).Children(func() {
			meta := []string{i18n.DateTime(tr.CreatedAt), langName(tr.Language), clock(tr.Duration), catalog.Builtin().DisplayName(tr.Model)}
			if tr.Mode == settings.TranscribeFast {
				meta = append(meta, i18n.T("Fast"))
			}
			if tr.App != "" {
				meta = append(meta, tr.App)
			}
			truncText(strings.Join(meta, " · ")).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2))
		})
		iconButton(icons.Copy, i18n.T("Copy")).OnClick(func() {
			defer a.bump()
			mygoClipboard(services.PlainText(*tr))
			a.toast(i18n.T("Copied to the clipboard"))
		})
		var exp ui.Element
		if a.trNarrow {
			exp = iconButton(icons.Export, i18n.T("Export"))
		} else {
			exp = dropButton(icons.Export, i18n.T("Export")).Style(s.NoShrink(true))
		}
		exp.OnClick(func() {
			defer a.bump()
			a.trExport = !a.trExport
		})
		ui.Popover(exp, usePtr(a, &a.trExport), func(panel ui.Element) {
			panel.Style(popoverMotion())
			ui.Column().Key("tr-export-menu").Style(s.Padding(px(t, sp1)), s.Gap(px(t, 2)), s.Width(px(t, 240))).Children(func() {
				for _, f := range services.ExportFormats {
					b := ui.ButtonBase().Key("tr-export-"+f).Style(s.Padding(px(t, 6), px(t, sp2)), s.Radius(px(t, radiusControl))).Label(exportLabel(f))
					b.Style(s.Hover(s.Background(k.Hover)))
					b.Children(func() { ui.Text(exportLabel(f)).Style(s.SingleLine(true)) }).OnClick(func() {
						defer a.bump()
						a.exportTranscript(f)
					})
				}
			})
		})
		// The hand-offs: a dub of the same media, the text read aloud.
		dubLabel := i18n.X("action", "Dub")
		var db ui.Element
		if a.trTight {
			db = iconButton(dubIcon, dubLabel)
		} else {
			db = ghostIconButton(dubIcon, dubLabel).Label(dubLabel).Style(s.NoShrink(true))
		}
		db.Tooltip(i18n.T("Dub the same media into another language")).Label(i18n.T("Dub the same media into another language")).Disabled(a.trMediaOf(*tr) == "").OnClick(func() {
			defer a.bump()
			a.trToDub(*tr)
		})
		reuse := i18n.T("Read it in Text to speech")
		var rb ui.Element
		if a.trTight {
			rb = iconButton(icons.Soundwave, reuse)
		} else {
			rb = ghostIconButton(icons.Soundwave, reuse).Label(reuse).Style(s.NoShrink(true))
		}
		rb.Tooltip(i18n.T("Open the text in the Studio")).OnClick(func() {
			defer a.bump()
			a.reuseTranscript()
		})
		moreMenu(i18n.T("Transcript actions"), func(m *ui.Menu) {
			m.Item(i18n.T("Delete")).OnClick(func() {
				defer a.bump()
				a.trConfirm = tr.ID
			})
		})
	})
	if a.trConfirm == tr.ID {
		notice("tr-delete-ask", noticeWarn, i18n.T("Delete this transcript?"), "", func() {
			ghostButton(i18n.T("Keep")).OnClick(func() {
				defer a.bump()
				a.trConfirm = ""
			})
			recordButton(i18n.T("Delete")).OnClick(func() {
				defer a.bump()
				a.deleteTranscript(tr.ID)
			})
		}, nil)
	}
	if a.trWarn != "" {
		notice("tr-warn", noticeWarn, a.trWarn, "", nil, nil)
	}
	a.transcriptPlayer(tr)
	a.transcriptCleanup(tr)
	a.transcriptSegments(tr)
}

func exportLabel(f string) string {
	switch f {
	case services.ExportTXT:
		return i18n.T("Text (.txt)")
	case services.ExportSRT:
		return i18n.T("Subtitles (.srt)")
	case services.ExportVTT:
		return i18n.T("Web subtitles (.vtt)")
	case services.ExportJSON:
		return i18n.T("JSON with word timings (.json)")
	}
	return f
}

// transcriptPlayer plays the audio kept with the transcript.
func (a *app) transcriptPlayer(tr *core.Transcript) {
	c := ui.Current()
	t := curTheme(c)
	if tr.Audio == "" || tr.Duration <= 0 {
		return
	}
	id := trPlayID(tr.ID)
	pos := max(a.trPosition(), 0)
	card().Style(s.Direction(s.Horizontal), s.Gap(px(t, sp3)), s.Align(s.Center), s.Padding(px(t, sp2), px(t, sp3))).Children(func() {
		playButton(a.pl.Playing(id), false, 36).OnClick(func() {
			defer a.bump()
			a.toggleTranscriptPlayback()
		})
		seek := pos
		seekSig := localPtr(&seek)
		ui.Slider(seekSig, 0, tr.Duration).Key("tr-seek").Style(s.Grow(1), s.MinWidth(0)).Label(i18n.T("Position")).OnChange(func() {
			a.playTranscriptAt(seekSig.Peek())
		})
		ui.Text(func() string { return clock(seekSig.Get()) + " / " + clock(tr.Duration) }).Style(s.FontSize(px(t, fsMicro)), s.Font(monoFont), s.TextColor(tok(t).Text2), s.SingleLine(true), s.NoShrink(true))
	})
}

// transcriptCleanup: the clean-up, its original, and the buttons that make it.
func (a *app) transcriptCleanup(tr *core.Transcript) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	cleaning := a.trClean != nil && a.trClean.id == tr.ID
	ui.Row().Key("tr-clean-bar").Style(s.Gap(px(t, sp1)), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ghostIconButton(icons.PenNewRound, i18n.T("Polish")).Label(i18n.T("Polish")).Disabled(cleaning).
			Tooltip(i18n.T("Remove fillers, fix spacing, capitals and punctuation, without a language model")).OnClick(func() {
			defer a.bump()
			a.polishTranscript()
		})
		avail, who := a.llmAvailable()
		clean := ghostIconButton(icons.MagicStick3, i18n.T("Clean up")).Label(i18n.T("Clean up")).Disabled(cleaning || !avail)
		if avail {
			clean.Tooltip(i18n.T("Remove fillers and apply self-corrections with %s", who))
		} else {
			clean.Tooltip(i18n.T("Set up a language model in Settings → Writing help"))
		}
		clean.OnClick(func() {
			defer a.bump()
			a.cleanTranscript()
		})
		if cleaning {
			ui.Spinner()
			caption(i18n.T("Cleaning up…"))
			ghostButton(i18n.T("Stop")).OnClick(func() {
				defer a.bump()
				a.trClean.cancel()
			})
		}
	})
	if tr.Clean == "" {
		return
	}
	by := i18n.T("Polished")
	if tr.CleanBy != "polish" && tr.CleanBy != "" {
		by = i18n.T("Cleaned up by %s", tr.CleanBy)
	}
	fillCard().Style(s.Gap(px(t, sp2))).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center)).Children(func() {
			ui.Text(by).Style(s.FontSize(px(t, fsCaption)), s.FontWeight(600), s.TextColor(k.Text2), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
			if !cleaning {
				ghostButton(i18n.T("Remove the clean-up")).OnClick(func() {
					a.dropClean()
					a.bump()
				})
			}
		})
		ui.Text(tr.Clean).Selectable()
		label := i18n.T("Show the original transcript")
		if a.trOrig {
			label = i18n.T("Hide the original transcript")
		}
		ui.Row().Children(func() {
			ic := icons.AltArrowDown
			if a.trOrig {
				ic = icons.AltArrowUp
			}
			ghostIconButton(ic, label).Label(label).OnClick(func() {
				defer a.bump()
				a.trOrig = !a.trOrig
			})
		})
		if a.trOrig {
			caption(tr.Text()).Selectable()
		}
	})
}
