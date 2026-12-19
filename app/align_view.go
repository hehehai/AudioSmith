package main

// The Time alignment workbench view (/align).

import (
	"fmt"
	"path/filepath"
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

// alignPage is /align: a compact single-screen alignment workbench.
func (a *app) alignPage() {
	c := ui.Current()
	t := c.Theme()
	pageHeaderBar(pageHead{
		title: pageTitle("/align"),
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

// alignInputCard is the audio selector (take dropdown or imported file,
// with whole-card drag-and-drop), transcript editor, language picker, and
// primary action button.
func (a *app) alignInputCard() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	busy := a.alJob != nil
	over := ui.NewSignal(false)

	box := card().Key("align-input-card").Style(
		s.Padding(px(t, sp4)), s.Gap(px(t, sp3)),
		s.Dynamic(func() s.Attr {
			if over.Get() {
				return s.Of(s.BorderColor(k.Accent), s.Background(k.AccentSoft))
			}
			return s.Of(s.BorderColor(k.Line))
		}),
	)
	box.OnFileDragOver(func(in bool) {
		over.Set(in && !busy)
	}).OnFileDrop(func(files []string) {
		over.Set(false)
		if !busy && len(files) > 0 {
			a.alignDropped(files)
			a.bump()
		}
	})
	box.Children(func() {
		a.alignAudioSection(busy)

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

// alignAudioSection renders the single-row Audio selector: either a bordered
// left-aligned generated-take dropdown + "Import audio", or the imported file
// box with a clear × button + "Change audio".
func (a *app) alignAudioSection(busy bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)

	ui.Column().Key("align-audio-wrap").Style(s.Gap(px(t, sp1))).Children(func() {
		ui.Text(i18n.T("Audio")).Style(s.FontWeight(600), s.SingleLine(true))
		ui.Row().Key("align-audio-row").Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			if a.alSource == alignSourceFile && a.alFile != "" {
				ui.Row().Key("align-file-box").Style(
					s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(px(t, sp2)),
					s.Background(k.Bg), s.BorderWidth(1), s.BorderColor(k.Line),
					s.Radius(px(t, radiusControl)),
					s.Padding(px(t, 2), px(t, 4), px(t, 2), px(t, sp3)),
					s.MinHeight(px(t, 32)),
				).Children(func() {
					ui.Icon(icons.Soundwave.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)), s.TextColor(k.Text2), s.NoShrink(true))
					ui.Text(filepath.Base(a.alFile)).Style(
						s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(k.Text), s.TextAlign(s.Start),
					).Tooltip(a.alFile)
					iconButton(icons.Close, i18n.T("Remove")).Key("align-clear-file").
						Style(s.Width(px(t, 26)), s.Height(px(t, 26))).Disabled(busy).OnClick(func() {
						defer a.bump()
						a.clearAlignFile()
					})
				})
				secondaryIconButton(icons.Import, i18n.T("Change audio")).Key("align-change-audio").
					Label(i18n.T("Change audio")).Disabled(busy).Style(s.NoShrink(true)).OnClick(func() {
					defer a.bump()
					a.chooseAlignAudio()
				})
				return
			}

			takes := a.alignTakes()
			cur := a.findTake(a.alTakeID)
			label := i18n.T("Choose a generated take")
			textCol := k.Text3
			if len(takes) == 0 {
				label = i18n.T("No generated takes yet — import an audio file or drop one here")
			} else if cur != nil {
				label = alignTakeSummary(cur)
				textCol = k.Text
			}
			pick := ui.ButtonBase().Key("align-take-picker").Label(i18n.T("Choose a generated take")).
				Disabled(busy || len(takes) == 0).
				Style(
					s.Grow(1), s.Shrink(1), s.MinWidth(0),
					s.Justify(s.Start), s.Align(s.Center), s.Gap(px(t, sp2)),
					s.Background(k.Bg), s.BorderWidth(1), s.BorderColor(k.Line),
					s.Radius(px(t, radiusControl)),
					s.Padding(px(t, 6), px(t, sp3)),
					s.MinHeight(px(t, 32)),
					s.Hover(s.Background(k.Hover)),
					s.Pressed(s.Background(k.Pressed)),
				)
			pick.Children(func() {
				ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(textCol), s.TextAlign(s.Start))
				ui.Icon(icons.AltArrowDown.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text3), s.NoShrink(true))
			})
			if len(takes) > 0 {
				pick.Menu(func(m *ui.Menu) {
					styleMenu(m)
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
			}
			secondaryIconButton(icons.Import, i18n.T("Import audio")).Key("align-import-audio").
				Label(i18n.T("Import audio")).Disabled(busy).Style(s.NoShrink(true)).OnClick(func() {
				defer a.bump()
				a.chooseAlignAudio()
			})
		})
		caption(i18n.T("Drop WAV, MP3, M4A, FLAC, OGG, or MP4 anywhere on this card")).
			Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3))
	})
}

func alignTakeSummary(t *core.Take) string {
	sum := scriptStart(t.Text)
	if sum == "" {
		sum = t.ID
	}
	if t.AudioSeconds > 0 {
		return fmt.Sprintf("%s · %s", sum, clock(t.AudioSeconds))
	}
	return sum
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
	posSig := a.alignPosSig()
	ui.Effect(func() {
		_ = posSig.Get()
		if !a.pl.Playing(id) || a.alScrubbing {
			return
		}
		// Refresh live word highlight while playing; paused/hidden auto-gates.
		if !a.pauseTimer(c, refreshAll) {
			ui.OnCleanup(c.After(100*time.Millisecond, a.bumpAlignPos))
		}
	})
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

		// Playback transport + waveform scrubber + view switcher.
		ui.Row().Key("align-transport").Style(
			s.Gap(px(t, sp3)), s.Align(s.Center), s.Wrap(true),
			s.Padding(px(t, sp2), px(t, sp3)), s.Radius(px(t, radiusControl)), s.Background(k.Subtle),
		).Children(func() {
			playButtonReactive(func() bool {
				_ = posSig.Get()
				return a.pl.Playing(id)
			}, false, 36).Key("align-play").Disabled(a.alAudioPath == "").OnClick(func() {
				a.alignTogglePlay()
				a.bumpAlignPos()
			})
			a.alignWaveform(id, dur)
			ui.Text(func() string {
				_ = posSig.Get()
				return clock(max(a.alignPosition(), 0)) + " / " + clock(dur)
			}).Style(s.FontSize(px(t, fsMicro)), s.Font(monoFont), s.TextColor(k.Text2), s.SingleLine(true), s.NoShrink(true))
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
			a.alignTimelineView(res, posSig)
		} else {
			a.alignFollowView(res, posSig)
		}
	})
}

// alignFollowView renders interactive word-by-word read-along highlighting.
// All word buttons stay mounted across 100ms playback ticks and keep identical
// typography metrics across unread/active/read states to avoid layout shift.
func (a *app) alignFollowView(res *services.AlignOutput, posSig *ui.Signal[int]) {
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
		a.alignTimelineView(res, posSig)
		return
	}

	posMemo := ui.NewMemo(func() float64 {
		_ = posSig.Get()
		return a.alignPosition()
	})
	limit := max(a.alWordLimit, alignWordPage)
	shown := 0
	ui.Column().Key("align-follow-view").Style(s.Gap(px(t, sp2))).Children(func() {
		for gi, g := range groups {
			if shown >= limit {
				break
			}
			words := g.words
			visible := min(len(words), limit-shown)
			segMin, segMax := alignWordsBounds(words)
			curIdxMemo := ui.NewMemo(func() int {
				p := posMemo.Get()
				if p < 0 || p < segMin || p > segMax {
					return -1
				}
				return activeWordIndex(words, p)
			})
			ui.Row().Key("af-seg-"+strconv.Itoa(gi)).Style(s.Wrap(true), s.GapX(0), s.GapY(px(t, 4))).Children(func() {
				for bStart := 0; bStart < visible; bStart += alignFollowBlockSize {
					bEnd := min(bStart+alignFollowBlockSize, visible)
					block := words[bStart:bEnd]
					bOffset := bStart
					bMin, bMax := alignWordsBounds(block)
					blockMemo := ui.NewMemo(func() alignBlockState {
						return evalAlignBlockState(block, bOffset, posMemo.Get(), curIdxMemo.Get(), bMin, bMax)
					})
					for bi, w := range block {
						wi := bStart + bi
						shown++
						gap := float32(0)
						if wi+1 < len(words) && spaceBetween(w.Text, words[wi+1].Text) {
							gap = px(t, 4)
						}
						pad := px(t, 2)
						if text.IsUnspaced(firstRune(w.Text)) {
							pad = px(t, 1)
						}
						localIdx, start := bi, w.Start
						ui.ButtonBase().Key("af-w-"+strconv.Itoa(gi)+"-"+strconv.Itoa(wi)).Label(w.Text).
							Tooltip(formatAlignRange(w.Start, w.End)).
							Style(s.Radius(px(t, 4)), s.Padding(px(t, 1), pad), s.Margin(0, gap, 0, 0),
								s.Background(func() s.Color { return ifColor(blockMemo.Get().wordState(localIdx) == 1, k.AccentSoft, s.Transparent) }),
								s.Hover(s.Background(k.Hover))).
							Children(func() {
								ui.Text(w.Text).Style(s.TextColor(func() s.Color {
									switch blockMemo.Get().wordState(localIdx) {
									case 1:
										return k.AccentInk
									case 2:
										return k.Text3
									default:
										return k.Text
									}
								}), s.FontSize(px(t, 15)), s.FontWeight(400))
							}).OnClick(func() { a.alignSeek(start); a.bumpAlignPos() })
					}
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

// alignTimelinePage bounds how many segments alignTimelineView mounts per page.
var alignTimelinePage = alignWordPage

// alignTimelineView renders segments with start–end timestamps; clicking
// any row seeks and plays from that segment.
func (a *app) alignTimelineView(res *services.AlignOutput, posSig *ui.Signal[int]) {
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
	posMemo := ui.NewMemo(func() float64 {
		_ = posSig.Get()
		return a.alignPosition()
	})
	limit := max(a.alWordLimit, alignTimelinePage)
	visible := segs
	if len(visible) > limit {
		visible = visible[:limit]
	}
	activeSegMemo := ui.NewMemo(func() int {
		return activeSegmentIndex(visible, posMemo.Get())
	})
	activeSel := ui.NewSelector(activeSegMemo)
	ui.Column().Key("align-timeline-view").Style(s.Gap(px(t, 2))).Children(func() {
		for i, seg := range visible {
			idx, start := i, seg.Start
			row := ui.ButtonBase().Key("at-seg-"+strconv.Itoa(i)).
				Label(formatAlignRange(seg.Start, seg.End)+" "+seg.Text).Tooltip(i18n.T("Play from here")).
				Style(s.Padding(px(t, 6), px(t, sp2)), s.Radius(px(t, radiusControl)), s.Gap(px(t, sp3)), s.Align(s.Start),
					s.Background(func() s.Color { return ifColor(activeSel.Is(idx), k.AccentSoft, s.Transparent) }),
					s.Hover(s.Background(k.Hover))).
				OnClick(func() { a.alignSeek(start); a.bumpAlignPos() })
			row.Children(func() {
				ui.Text(formatAlignRange(seg.Start, seg.End)).Style(s.Font(monoFont), s.FontSize(px(t, fsMicro)),
					s.TextColor(func() s.Color { return ifColor(activeSel.Is(idx), k.AccentInk, k.Text3) }),
					s.NoShrink(true), s.Width(px(t, 128)))
				ui.Text(seg.Text).Style(s.FontSize(px(t, 14)), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0))
			})
		}
		if len(visible) < len(segs) {
			ui.Row().Style(s.Justify(s.Center), s.Padding(px(t, sp2), 0, 0)).Children(func() {
				ghostButton(i18n.T("Show more")).Key("align-timeline-more").OnClick(func() {
					defer a.bump()
					a.alWordLimit += alignTimelinePage
				})
			})
		}
	})
}
