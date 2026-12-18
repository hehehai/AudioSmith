package main

// The Time alignment workbench view (/align) and the shared
// "Transcribe | Time alignment" header switcher (used by /transcripts and
// /align).

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/lang"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/text"
)

// speechAlignTabs is the shared segmented tab bar in pageHead.center on
// /transcripts (active=0) and /align (active=1). Same-group routing in
// shell_routes.go switches in place without sliding.
func (a *app) speechAlignTabs(active int) func() {
	return func() {
		t := curTheme(ui.Current())
		sel := ui.NewSignal(active)
		tabs := segmentedTabs("speech-align-tab", sel,
			i18n.X("speech tab", "Transcribe"),
			i18n.T("Time alignment"),
		).Label(i18n.T("Speech and alignment")).Style(s.NoShrink(true), s.Height(headerControlH(t)))
		tabs.OnChange(func() {
			if sel.Peek() == 0 {
				a.navigate("/transcripts")
			} else {
				a.navigate("/align")
			}
		})
	}
}

// alignPage is /align: a compact single-screen alignment workbench.
func (a *app) alignPage() {
	c := ui.Current()
	t := c.Theme()
	pageHeaderBar(pageHead{
		title:  pageTitle("/align"),
		center: a.speechAlignTabs(1),
	})
	scrollView(a, "align-main").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), s.Gap(px(t, sp4)), s.MaxWidth(px(t, 920))).Children(func() {
			a.alignNeedNotice()
			a.alignInputCard()
			a.alignErrorCard()
			if a.alResult != nil {
				a.alignPreviewCard()
			}
		})
	})
}

// alignNeedNotice warns when the default forced aligner model is not yet
// downloaded, with a one-click Download button.
func (a *app) alignNeedNotice() {
	e := a.alignerEntry()
	if ready, known := a.modelOnDisk(e); !known || ready {
		return
	}
	notice("align-need-model", noticeWarn,
		i18n.T("Time alignment needs %s, which is not downloaded yet.", modelRef(e)), "", func() {
			m := a.model(e)
			label := i18n.T("Download model")
			if m.downloading {
				label = i18n.T("Downloading…")
			}
			secondaryIconButton(icons.DownloadMinimalistic, label).Key("align-download-model").Label(label).Disabled(m.downloading).OnClick(func() {
				defer a.bump()
				a.download(e)
			})
		}, nil)
}

// alignInputCard is the source selector (take or file), transcript editor,
// language picker, and primary action button.
func (a *app) alignInputCard() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	busy := a.alJob != nil

	card().Key("align-input-card").Style(s.Padding(px(t, sp4)), s.Gap(px(t, sp3))).Children(func() {
		// Audio source switcher.
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(i18n.T("Audio source")).Style(s.FontWeight(600), s.SingleLine(true))
			ui.Spacer()
			srcSig := usePtr(a, &a.alSource)
			segmentedTabs("align-source", srcSig,
				i18n.T("Generated takes"),
				i18n.T("Import audio"),
			).Label(i18n.T("Audio source")).Disabled(busy).Style(s.NoShrink(true)).OnChange(func() {
				a.alSource = srcSig.Peek()
				a.bump()
			})
		})

		if a.alSource == alignSourceTake {
			a.alignTakePicker(busy)
		} else {
			a.alignFilePicker(busy)
		}

		// Transcript editor.
		ui.Column().Key("align-text-wrap").Style(s.Gap(px(t, sp1))).Children(func() {
			ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
				ui.Text(i18n.T("Transcript")).Style(s.FontWeight(600), s.SingleLine(true))
				ui.Spacer()
				ghostIconButton(icons.Import, i18n.T("Import text")).Key("align-import-text").Label(i18n.T("Import text")).
					Tooltip(i18n.T("Import a .txt or .md file")).Disabled(busy).OnClick(func() {
					defer a.bump()
					a.chooseAlignText()
				})
				ghostButton(i18n.T("Clear")).Key("align-clear-text").Label(i18n.T("Clear")).
					Disabled(busy || a.alText == "").OnClick(func() {
					defer a.bump()
					a.alText = ""
				})
			})
			uiTextArea(usePtr(a, &a.alText)).Lines(4, 10).
				Placeholder(i18n.T("Type or paste the text to align")).
				Key("align-text").Label(i18n.T("Transcript")).Disabled(busy)
		})

		// Action bar: language + primary button (or running progress).
		ui.Row().Key("align-actions").Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
			a.alignLanguageButton(busy)
			ui.Spacer()
			if j := a.alJob; j != nil {
				ui.Row().Key("align-running").Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
					ui.Spinner().Label(j.stage)
					label := j.stage
					if j.fraction >= 0 {
						label = fmt.Sprintf("%s %.0f%%", j.stage, j.fraction*100)
					}
					ui.Text(label).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.SingleLine(true))
					ghostButton(i18n.T("Cancel")).Key("align-cancel").Disabled(j.cancelling).OnClick(func() {
						defer a.bump()
						a.cancelAlign()
					})
				})
			} else {
				btnLabel := i18n.T("Start alignment")
				if a.alResult != nil {
					btnLabel = i18n.T("Re-align")
				}
				primaryButton(btnLabel).Key("align-start").Disabled(!a.canStartAlign()).OnClick(func() {
					defer a.bump()
					a.startAlign()
				})
			}
		})
	})
}

// alignTakePicker selects an existing speech take.
func (a *app) alignTakePicker(busy bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	takes := a.alignTakes()
	if len(takes) == 0 {
		ui.Row().Key("align-no-takes").Style(
			s.Padding(px(t, sp3)), s.Radius(px(t, radiusControl)),
			s.Background(k.Subtle), s.Gap(px(t, sp2)), s.Align(s.Center),
		).Children(func() {
			iconMark(icons.Soundwave, k.Text3, "")
			ui.Text(i18n.T("No speech takes yet. Generate speech in Text to speech or import an audio file.")).
				Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.Grow(1), s.MinWidth(0))
		})
		return
	}
	cur := a.findTake(a.alTakeID)
	label := i18n.T("Choose a generated take")
	if cur != nil {
		label = alignTakeSummary(cur)
	}
	ui.Row().Key("align-take-row").Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		dropText(label, false).Key("align-take-picker").Label(i18n.T("Choose a generated take")).
			Disabled(busy).Style(s.Grow(1), s.MinWidth(0)).Menu(func(m *ui.Menu) {
			for _, tk := range takes {
				tk := tk
				itemLabel := alignTakeSummary(tk)
				if tk.HasWords() {
					itemLabel += " · " + i18n.T("Aligned")
				}
				m.Item(itemLabel).Checked(tk.ID == a.alTakeID).OnClick(func() {
					defer a.bump()
					a.selectAlignTake(tk)
				})
			}
		})
		if cur != nil && cur.HasWords() {
			tagChip(i18n.T("Aligned")).Style(s.TextColor(k.AccentInk), s.Background(k.AccentSoft))
		}
	})
}

func alignTakeSummary(t *core.Take) string {
	sum := scriptStart(t.Text)
	if sum == "" {
		sum = t.ID
	}
	if t.AudioSeconds > 0 {
		return fmt.Sprintf("%s (%s)", sum, clock(t.AudioSeconds))
	}
	return sum
}

// alignFilePicker lets the user drop or browse for an audio/video file.
func (a *app) alignFilePicker(busy bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	zone := ui.Column().Key("align-drop-zone").Style(
		s.Padding(px(t, sp3), px(t, sp4)),
		s.Radius(px(t, radiusControl)),
		s.Gap(px(t, sp2)),
		s.Align(s.Center),
		s.Justify(s.Center),
	)
	dropZone(t, zone, func(paths []string) {
		if !busy {
			a.alignDropped(paths)
			a.bump()
		}
	})
	zone.Children(func() {
		if a.alFile != "" {
			ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
				fileChip("align-file-chip", icons.Soundwave, a.alFile, func() {
					a.selectAlignFile("")
				})
				ghostButton(i18n.T("Change file")).Key("align-change-file").Disabled(busy).OnClick(func() {
					defer a.bump()
					a.chooseAlignAudio()
				})
			})
			return
		}
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true), s.Justify(s.Center)).Children(func() {
			iconMark(icons.UploadMinimalistic, k.Text3, "")
			ui.Text(i18n.T("Drop an audio or video file here")).Style(s.FontWeight(500), s.TextColor(k.Text))
			ghostButton(i18n.T("Choose a file")).Key("align-choose-file").Disabled(busy).OnClick(func() {
				defer a.bump()
				a.chooseAlignAudio()
			})
		})
		caption("WAV, MP3, M4A, FLAC, OGG, OPUS, MP4, MOV").Style(s.TextColor(k.Text3))
	})
}

// alignLanguageButton picks the alignment language (default auto-detect).
func (a *app) alignLanguageButton(busy bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	btn := dropButton(icons.Global, langName(a.alLang)).Key("align-lang-btn").
		Tooltip(i18n.T("Language of the audio")).Disabled(busy).Style(s.MaxWidth(px(t, 200)))
	btn.OnClick(func() {
		defer a.bump()
		a.alLangOpen = !a.alLangOpen
	})
	ui.Popover(btn, usePtr(a, &a.alLangOpen), func(panel ui.Element) {
		panel.Style(popoverMotion())
		langs := lang.All()
		if q := strings.TrimSpace(a.alLangQ); q != "" {
			langs = lang.Search(q)
		}
		choose := func(code string) {
			a.alLang = code
			a.alLangOpen = false
		}
		ui.Column().Key("align-lang-picker").Style(s.Width(px(t, 280)), s.Gap(px(t, sp1)), s.Padding(px(t, sp1))).Children(func() {
			uiTextInput(usePtr(a, &a.alLangQ)).Placeholder(i18n.T("Search 650 languages")).Key("align-lang-search").
				Label(i18n.T("Search languages")).Style(searchInputRadius(t))
			auto := ui.ButtonBase().Key("align-lang-auto").Style(
				s.Padding(px(t, 5), px(t, sp2)), s.Radius(px(t, radiusControl)), s.Gap(px(t, sp2)), s.Align(s.Center),
				s.Hover(s.Background(k.Hover)),
			).Label(i18n.T("Auto-detect")).OnClick(func() {
				defer a.bump()
				choose("")
			})
			auto.Children(func() {
				ui.Text(i18n.T("Auto-detect")).Style(s.Grow(1), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
				if a.alLang == "" {
					iconMark(icons.Check, k.AccentInk, "")
				}
			})
			indices := make([]int, len(langs))
			for i := range indices {
				indices[i] = i
			}
			ui.List(indices, func(i int) string { return langs[i].Code }, func(i int, _ ui.ListRow) {
				l := langs[i]
				code := l.Code
				row := ui.ButtonBase().Key("align-lang-"+code).Style(
					s.Padding(px(t, 4), px(t, sp2)), s.Radius(px(t, radiusControl)), s.Gap(px(t, 6)), s.Align(s.Center),
					s.Hover(s.Background(k.Hover)),
				).Label(l.NameIn(i18n.Locale())).OnClick(func() {
					choose(code)
					a.bump()
				})
				row.Children(func() {
					ui.Text(l.Flag()).Style(s.Width(px(t, 22)))
					ui.Text(l.NameIn(i18n.Locale())).Style(s.Grow(1), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
					if code == a.alLang {
						iconMark(icons.Check, k.AccentInk, "")
					}
					ui.Text(code).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3))
				})
			}).Key("align-lang-list").Style(s.Height(func() float32 { return min(px(t, 260), c.Size().Get().Height*0.45) }))
		})
	})
}

func (a *app) alignErrorCard() {
	if a.alErr == "" {
		return
	}
	c := ui.Current()
	t := curTheme(c)
	card().Key("align-error-card").Style(s.Gap(px(t, sp2)), s.Padding(px(t, sp3), px(t, sp4))).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			iconMark(icons.DangerCircle, s.Palette.Danger, "")
			ui.Text(i18n.T("Alignment failed")).Style(s.FontWeight(600), s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0))
			iconButton(icons.Close, i18n.T("Dismiss")).OnClick(func() {
				defer a.bump()
				a.alErr, a.alNeed = "", nil
			})
		})
		caption(a.alErr).Style(s.TextColor(tok(t).Text)).Selectable()
		if a.alNeed != nil {
			e := *a.alNeed
			m := a.model(e)
			label := i18n.T("Download model")
			if m.downloading {
				label = i18n.T("Downloading…")
			}
			ui.Row().Children(func() {
				secondaryIconButton(icons.DownloadMinimalistic, label).Label(label).Disabled(m.downloading).OnClick(func() {
					defer a.bump()
					a.download(e)
				})
			})
		}
	})
}

// alignPreviewCard displays synchronized playback, live word highlighting
// or timeline list view, and export/copy controls.
func (a *app) alignPreviewCard() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	res := a.alResult
	dur := a.alignDuration()
	id := a.alignPlayID()
	playing := a.pl.Playing(id)
	pos := a.alignPosition()
	if playing {
		// Refresh live word highlight while playing; paused/hidden auto-gates.
		a.refreshAfter(100 * time.Millisecond)
	}
	a.syncAlignExportLabel()

	card().Key("align-preview-card").Style(s.Padding(px(t, sp4)), s.Gap(px(t, sp3))).Children(func() {
		// Header + Export controls.
		ui.Row().Key("align-preview-head").Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(px(t, 2)), s.Grow(1), s.MinWidth(px(t, 160))).Children(func() {
				ui.Text(i18n.T("Alignment preview")).Style(s.FontWeight(600))
				meta := []string{
					i18n.N(len(res.Words), "%d word", "%d words", len(res.Words)),
					clock(dur),
				}
				if res.Language != "" {
					meta = append(meta, langName(res.Language))
				}
				caption(strings.Join(meta, " · ")).Style(s.TextColor(k.Text2))
			})
			fmtSig := usePtr(a, &a.alExportLabel)
			uiSelect(fmtSig, alignFormatLabels()).Key("align-export-format").Label(i18n.T("Export format")).
				Style(s.Width(px(t, 210)), s.NoShrink(true)).OnChange(func() {
				a.alExportLabel = fmtSig.Peek()
				a.alExportFmt = alignFormatKey(a.alExportLabel)
				a.bump()
			})
			secondaryIconButton(icons.Export, i18n.T("Export file")).Key("align-export-btn").Label(i18n.T("Export file")).
				OnClick(func() {
					defer a.bump()
					a.exportAlignFile()
				})
			ghostIconButton(icons.Copy, i18n.T("Copy")).Key("align-copy-btn").Label(i18n.T("Copy")).
				OnClick(func() {
					defer a.bump()
					a.copyAlignOutput()
				})
		})

		// Playback transport + view switcher.
		ui.Row().Key("align-transport").Style(
			s.Gap(px(t, sp3)), s.Align(s.Center), s.Wrap(true),
			s.Padding(px(t, sp2), px(t, sp3)), s.Radius(px(t, radiusControl)), s.Background(k.Subtle),
		).Children(func() {
			playButton(playing, false, 36).Key("align-play").Disabled(a.alAudioPath == "").OnClick(func() {
				defer a.bump()
				a.alignTogglePlay()
			})
			seek := max(pos, 0)
			seekSig := localPtr(&seek)
			ui.Slider(seekSig, 0, max(dur, 0.01)).Key("align-seek").Style(s.Grow(1), s.MinWidth(px(t, 120))).
				Label(i18n.T("Position")).Disabled(a.alAudioPath == "" || dur <= 0).OnChange(func() {
				a.alignSeek(seekSig.Peek())
				a.bump()
			})
			ui.Text(func() string { return clock(seekSig.Get()) + " / " + clock(dur) }).
				Style(s.FontSize(px(t, fsMicro)), s.Font(monoFont), s.TextColor(k.Text2), s.SingleLine(true), s.NoShrink(true))
			viewSig := usePtr(a, &a.alViewMode)
			segmentedTabs("align-view-mode", viewSig,
				i18n.T("Follow along"),
				i18n.T("Timeline"),
			).Label(i18n.T("Preview view")).Style(s.NoShrink(true)).OnChange(func() {
				a.alViewMode = viewSig.Peek()
				a.bump()
			})
		})

		ui.Divider()

		if a.alViewMode == alignViewTimeline {
			a.alignTimelineView(res, pos)
		} else {
			a.alignFollowView(res, pos)
		}
	})
}

// alignFollowView renders interactive word-by-word read-along highlighting.
func (a *app) alignFollowView(res *services.AlignOutput, pos float64) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)

	// Build display groups (one paragraph per segment, or all words if no segments).
	type wordGroup struct {
		words []core.Word
	}
	var groups []wordGroup
	totalWords := 0
	for _, seg := range res.Segments {
		if len(seg.Words) > 0 {
			groups = append(groups, wordGroup{words: seg.Words})
			totalWords += len(seg.Words)
		}
	}
	if totalWords == 0 && len(res.Words) > 0 {
		groups = []wordGroup{{words: res.Words}}
		totalWords = len(res.Words)
	}
	if totalWords == 0 {
		a.alignTimelineView(res, pos)
		return
	}

	limit := max(a.alWordLimit, alignWordPage)
	shown := 0
	ui.Column().Key("align-follow-view").Style(s.Gap(px(t, sp2))).Children(func() {
		for gi, g := range groups {
			if shown >= limit {
				break
			}
			curIdx := activeWordIndex(g.words, pos)
			ui.Row().Key("af-seg-"+strconv.Itoa(gi)).Style(s.Wrap(true), s.GapX(0), s.GapY(px(t, 4))).Children(func() {
				for wi, w := range g.words {
					if shown >= limit {
						break
					}
					shown++
					gap := float32(0)
					if wi+1 < len(g.words) && spaceBetween(w.Text, g.words[wi+1].Text) {
						gap = px(t, 4)
					}
					pad := px(t, 2)
					if text.IsUnspaced(firstRune(w.Text)) {
						pad = px(t, 1)
					}
					color := k.Text
					bg := s.Transparent
					weight := 400
					switch {
					case wi == curIdx:
						bg = k.AccentSoft
						color = k.AccentInk
						weight = 600
					case pos >= 0 && pos >= w.End:
						color = k.Text3
					}
					start := w.Start
					ui.ButtonBase().Key("af-w-"+strconv.Itoa(gi)+"-"+strconv.Itoa(wi)).Label(w.Text).
						Tooltip(formatAlignRange(w.Start, w.End)).
						Style(s.Radius(px(t, 4)), s.Padding(px(t, 1), pad), s.Margin(0, gap, 0, 0), s.Background(bg), s.Hover(s.Background(k.Hover))).
						Children(func() {
							ui.Text(w.Text).Style(s.TextColor(color), s.FontSize(px(t, 15)), s.FontWeight(weight))
						}).OnClick(func() {
						defer a.bump()
						a.alignSeek(start)
					})
				}
			})
		}
		if shown < totalWords {
			ui.Row().Style(s.Justify(s.Center), s.Padding(px(t, sp2), 0, 0)).Children(func() {
				ghostButton(i18n.T("Show more")).Key("align-show-more").OnClick(func() {
					defer a.bump()
					a.alWordLimit += alignWordPage
				})
			})
		}
	})
}

// alignTimelineView renders segments with start–end timestamps; clicking
// any row seeks and plays from that segment.
func (a *app) alignTimelineView(res *services.AlignOutput, pos float64) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	segs := res.Segments
	if len(segs) == 0 && len(res.Words) > 0 {
		segs = []core.Segment{{
			Start: res.Words[0].Start,
			End:   res.Words[len(res.Words)-1].End,
			Text:  res.Text,
			Words: res.Words,
		}}
	}
	if len(segs) == 0 {
		caption(i18n.T("No aligned segments yet.")).Style(s.TextColor(k.Text3))
		return
	}
	ui.Column().Key("align-timeline-view").Style(s.Gap(px(t, 2))).Children(func() {
		for i, seg := range segs {
			active := pos >= 0 && pos >= seg.Start && pos < seg.End
			bg := s.Transparent
			timeColor := k.Text3
			if active {
				bg = k.AccentSoft
				timeColor = k.AccentInk
			}
			start := seg.Start
			row := ui.ButtonBase().Key("at-seg-"+strconv.Itoa(i)).
				Label(formatAlignRange(seg.Start, seg.End)+" "+seg.Text).Tooltip(i18n.T("Play from here")).
				Style(s.Padding(px(t, 6), px(t, sp2)), s.Radius(px(t, radiusControl)), s.Gap(px(t, sp3)), s.Align(s.Start), s.Background(bg), s.Hover(s.Background(k.Hover))).
				OnClick(func() {
					defer a.bump()
					a.alignSeek(start)
				})
			row.Children(func() {
				ui.Text(formatAlignRange(seg.Start, seg.End)).Style(s.Font(monoFont), s.FontSize(px(t, fsMicro)), s.TextColor(timeColor), s.NoShrink(true), s.Width(px(t, 128)))
				ui.Text(seg.Text).Style(s.FontSize(px(t, 14)), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0))
			})
		}
	})
}
