package main

// The Transcribe page's segments (editable sentences, words that seek)
// and the speakers bar; split from transcribe_view.go.

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// transcriptSegments lists the sentences: time (click to play from
// there), speaker, text (click to edit), and the timed words of the
// sentence playing (click one to play from it).
func (a *app) transcriptSegments(tr *core.Transcript, posSig *ui.Signal[int], bumpPos func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	pos := a.trPosition()
	posMemo := ui.NewMemo(func() float64 {
		_ = posSig.Get()
		return a.trPosition()
	})
	labels := transcriptSpeakers(*tr)
	ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Margin(px(t, sp2), 0, 0, 0)).Children(func() {
		sectionHeading(i18n.N(len(tr.Segments), "%d segment", "%d segments", len(tr.Segments))).Style(style.Grow(1))
		if len(labels) == 0 && len(tr.Segments) > 0 {
			ui.Text(i18n.T("No speaker labels")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.SingleLine(true)).
				Tooltip(i18n.T("Turn on Speakers in the toolbar before transcribing to tell who says what."))
		}
	})
	if len(labels) > 0 {
		a.trSpeakersBar(tr, labels)
	}
	if len(tr.Segments) == 0 {
		caption(i18n.T("No speech was found."))
		return
	}
	shown := max(a.trShown, trPage)
	// The sentence playing shows, however far it is.
	for i, s := range tr.Segments {
		if pos >= s.Start && pos < s.End && i >= shown {
			shown = (i/trPage + 1) * trPage
		}
	}
	ui.Watch(posSig.Get, func(_, _ int) {
		p := a.trPosition()
		if p < 0 {
			return
		}
		for i, seg := range tr.Segments {
			if p >= seg.Start && p < seg.End && i >= shown {
				a.trShown = (i/trPage + 1) * trPage
				a.bump()
				return
			}
		}
	})
	ui.Column().Style(style.Gap(px(t, 2))).Children(func() {
		for i, s := range tr.Segments {
			if i >= shown {
				rest := len(tr.Segments) - shown
				ghostButton(i18n.N(min(rest, trPage), "Show %d more segment", "Show %d more segments", min(rest, trPage))).OnClick(func() {
					defer a.bump()
					a.trShown = shown + trPage
				})
				break
			}
			segStart, segEnd := s.Start, s.End
			activeMemo := ui.NewMemo(func() bool {
				p := posMemo.Get()
				return p >= 0 && p >= segStart && p < segEnd
			})
			row := ui.Row().Key(fmt.Sprintf("tr-seg-%d", i)).Style(
				style.Gap(px(t, sp2)),
				style.Align(style.Start),
				style.Padding(px(t, 4), px(t, 4)),
				style.Radius(px(t, radiusControl)),
				style.Background(func() style.Color { return ifColor(activeMemo.Get(), k.AccentSoft, style.Transparent) }),
			)
			row.Children(func() {
				tb := ui.ButtonBase().Key("time").Style(style.Padding(px(t, 3), px(t, 6)), style.Radius(px(t, radiusTag)), style.NoShrink(true)).Label(clock(s.Start)).Tooltip(i18n.T("Play from here"))
				tb.Style(style.Hover(style.Background(k.Hover)))
				tb.OnClick(func() {
					a.playTranscriptAt(segStart)
					bumpPos()
				})
				tb.Children(func() {
					ui.Text(clock(s.Start)).Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(k.AccentInk))
				})
				if len(labels) > 0 {
					// One column for the speakers, so the text lines up.
					ui.Row().Style(style.Width(px(t, 72)), style.NoShrink(true), style.Align(style.Start)).Children(func() {
						if s.Speaker != "" {
							name := speakerLabel(*tr, s.Speaker)
							tagChip(name).Style(style.Margin(px(t, 2), 0, 0, 0), style.MaxWidth(px(t, 72)), style.Ellipsis("…")).Tooltip(name)
						}
					})
				}
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 6))).Children(func() {
					if a.trEdit == i {
						uiTextArea(usePtr(a, &a.trEditBuf)).Lines(1, 6).Key("edit").Label(i18n.T("Segment text")).AutoFocus().
							OnShortcut(0, ui.KeyEscape, func() {
								a.trEdit = -1
								a.bump()
							}).
							OnShortcut(ui.Cmd, ui.KeyEnter, func() {
								a.saveSegmentEdit()
								a.bump()
							})
						ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
							uiButton(i18n.T("Save")).Key("edit-save").Tooltip("⌘↩").OnClick(func() {
								defer a.bump()
								a.saveSegmentEdit()
							})
							ghostButton(i18n.T("Cancel")).Tooltip("Esc").OnClick(func() {
								defer a.bump()
								a.trEdit = -1
							})
						})
						return
					}
					txt := ui.ButtonBase().Key("text").Label(s.Text).Tooltip(i18n.T("Click to edit")).Style(
						style.Padding(px(t, 2), px(t, 4)),
						style.Radius(px(t, radiusTag)),
						style.Gap(px(t, sp2)),
						style.Cursor(style.CursorText),
						style.Hover(style.Background(k.Hover)),
					)
					txt.OnClick(func() {
						defer a.bump()
						a.editSegment(i)
					})
					txt.Children(func() {
						ui.Text(s.Text).Style(style.Grow(1), style.MinWidth(0))
						if s.Edited {
							tagChip(i18n.T("edited"))
						}
					})
					if len(s.Words) > 0 && !s.Edited {
						words := s.Words
						ui.Show(activeMemo, func() {
							ui.Row().Key("words").Style(style.Gap(px(t, 4)), style.Wrap(true)).Children(func() {
								for wi, w := range words {
									wStart, wEnd := w.Start, w.End
									wActive := ui.NewMemo(func() bool {
										p := posMemo.Get()
										return p >= wStart && p < wEnd
									})
									b := ui.ButtonBase().Key(wi).Style(
										style.Padding(px(t, 1), px(t, 4)),
										style.Radius(px(t, radiusTag)),
										style.Background(func() style.Color { return ifColor(wActive.Get(), style.Palette.Selection, style.Transparent) }),
										style.Hover(style.Background(k.Hover)),
									).Label(w.Text)
									b.OnClick(func() {
										a.playTranscriptAt(wStart)
										bumpPos()
									})
									b.Children(func() { ui.Text(w.Text).Style(style.FontSize(px(t, fsCaption))) })
								}
							})
						})
					}
				})
			})
		}
	})
}

// transcriptSpeakers are a transcript's speaker labels in order of
// appearance.
func transcriptSpeakers(t core.Transcript) []string {
	var out []string
	for _, s := range t.Segments {
		if s.Speaker != "" && !slices.Contains(out, s.Speaker) {
			out = append(out, s.Speaker)
		}
	}
	return out
}

// trSpeakersBar lists the transcript's speakers with their lines; a
// click renames one (the name shows on its segments and in exports).
func (a *app) trSpeakersBar(tr *core.Transcript, labels []string) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("tr-speakers-bar").Style(style.Gap(px(t, sp1)), style.Align(style.Center), style.Wrap(true)).Children(func() {
		ui.Icon(icons.UsersGroupRounded.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(k.Text3), style.Margin(0, px(t, 2), 0, 0))
		for _, l := range labels {
			n := 0
			for _, s := range tr.Segments {
				if s.Speaker == l {
					n++
				}
			}
			name := speakerLabel(*tr, l)
			rename := i18n.T("Rename %s", name)
			b := chip(name, strconv.Itoa(n), a.trRename == l && a.trRenOpen).Label(rename).Tooltip(rename)
			b.OnClick(func() {
				defer a.bump()
				a.trRename, a.trRenBuf, a.trRenOpen = l, tr.Speakers[l], true
			})
			spk := l
			openSig := ui.NewSignal(a.trRename == spk && a.trRenOpen)
			ui.Watch(openSig.Get, func(v, _ bool) {
				if !v && a.trRename == spk && a.trRenOpen {
					a.trRenOpen = false
					a.bump()
				}
			})
			ui.Popover(b, openSig, func(panel ui.Element) {
				panel.Style(popoverMotion())
				ui.Column().Key("tr-spk-rename").Style(style.Width(px(t, 240)), style.Gap(px(t, sp2)), style.Padding(px(t, sp2))).Children(func() {
					ui.Text(i18n.T("Name of %s", spk)).Style(style.FontSize(px(t, fsCaption)), style.FontWeight(600))
					uiTextInput(usePtr(a, &a.trRenBuf)).Placeholder(spk).OnSubmit(func() {
						a.renameSpeaker(spk, a.trRenBuf)
						a.bump()
					}).Key("tr-spk-name").Label(i18n.T("Name of %s", spk)).AutoFocus()
					ui.Row().Style(style.Gap(px(t, 6)), style.Justify(style.End)).Children(func() {
						ghostButton(i18n.T("Cancel")).OnClick(func() {
							a.trRename, a.trRenOpen = "", false
							openSig.Set(false)
							a.bump()
						})
						uiButton(i18n.T("Save")).Key("tr-spk-save").OnClick(func() {
							a.renameSpeaker(spk, a.trRenBuf)
							openSig.Set(false)
							a.bump()
						})
					})
				})
			})
		}
	})
}

// speakerLabel is a speaker's name, or its label.
func speakerLabel(t core.Transcript, label string) string {
	if n := t.Speakers[label]; n != "" {
		return n
	}
	return label
}
