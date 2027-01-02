package main

// A take's output panel (the Studio's latest take, the History's details):
// waveform with click-to-seek and a handle to drag the file out, file
// details, the render's warnings, Check audio (findings that seek when
// clicked), Export… (the Export audio dialog, export_dialog.go), Show in
// Finder.

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// takeBits is the bit depth of a take's file.
func takeBits(t *core.Take) int {
	if t.Render != nil && t.Render.Bits != 0 {
		return t.Render.Bits
	}
	return 16
}

// bitsLabel names a bit depth.
func bitsLabel(bits int) string {
	if bits == 32 {
		return i18n.T("32-bit float")
	}
	return i18n.T("%d-bit", bits)
}

// formatBytes formats a byte count with decimal units using the given GB/MB
// format verbs.
func formatBytes(n int64, gbFmt, mbFmt string) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf(gbFmt, float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf(mbFmt, float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	}
	return fmt.Sprintf("%d B", n)
}

// humanBytes formats a file size: "840 KB", "12.4 MB".
func humanBytes(n int64) string { return formatBytes(n, "%.1f GB", "%.1f MB") }

// fileDetails is "1.2 MB · 24 kHz · 16-bit · mono".
func fileDetails(t *core.Take) string {
	var parts []string
	if t.Render != nil && t.Render.Bytes > 0 {
		parts = append(parts, humanBytes(t.Render.Bytes))
	}
	if t.SampleRate > 0 {
		parts = append(parts, i18n.T("%s kHz", strings.TrimSuffix(fmt.Sprintf("%.1f", float64(t.SampleRate)/1000), ".0")))
	}
	parts = append(parts, bitsLabel(takeBits(t)))
	ch := 1
	if t.Render != nil && t.Render.Channels > 0 {
		ch = t.Render.Channels
	}
	if ch == 1 {
		parts = append(parts, i18n.T("mono"))
	} else {
		parts = append(parts, i18n.T("stereo"))
	}
	return strings.Join(parts, " · ")
}

// renderedIn is "5.1 s · rendered in 1.2 s".
func renderedIn(t *core.Take) string {
	s := i18n.T("%.1f s", t.AudioSeconds)
	if t.GenSeconds > 0 {
		s += " · " + i18n.T("rendered in %.1f s", t.GenSeconds)
	}
	return s
}

// seekTake plays a take from seconds in.
func (a *app) seekTake(t *core.Take, seconds float64) {
	if a.pl.Current() != t.ID || a.pl.Streaming(t.ID) {
		a.pl.Stop()
		a.play(t)
	}
	if t.AudioSeconds > 0 {
		a.pl.Seek(t.ID, float32(min(max(seconds/t.AudioSeconds, 0), 1)))
	}
}

// checkTake runs Check audio over a take in the background; the take
// comes back through TakeUpdated.
func (a *app) checkTake(t *core.Take) {
	id := t.ID
	a.checkOpen[id] = true
	if a.checking[id] {
		return
	}
	a.checking[id] = true
	svc := a.lib.svc.Render
	a.background(func() {
		_, err := svc.Check(context.Background(), id)
		a.post(func() {
			delete(a.checking, id)
			if err != nil {
				a.toastWarn(i18n.T("Could not check the audio: %v", err))
			}
		})
	})
}

// dragHandle lets the take's file be dragged to Finder or another app.
func (a *app) dragHandle(t *core.Take) {
	c := ui.Current()
	th := curTheme(c)
	path := a.takeStore.AudioPath(*t)
	h := ui.ButtonBase().Key("drag-out").Style(style.Width(px(th, 24)), style.Height(px(th, 28)), style.Align(style.Center), style.Justify(style.Center), style.Radius(px(th, radiusTag)), style.Cursor(style.CursorGrab)).Label(i18n.T("Drag the file")).
		Tooltip(i18n.T("Drag to Finder or another app"))
	h.DragDataFrom(func() transfer.Data {
		d, _ := transfer.FileData(path)
		return d
	})
	h.Style(style.Hover(style.Background(tok(th).Hover)))
	h.Children(func() {
		ui.Text("⠿").Style(style.TextColor(tok(th).Text3))
	})
}

// noticeMaxHeight caps a notice list inside a vertical scroll view: tight
// in Studio's footer card, and relaxed in History details only when very long.
func noticeMaxHeight(th *ui.Theme, studio bool, count int) float32 {
	if studio {
		return px(th, 112)
	}
	if count > 8 {
		return px(th, 220)
	}
	return 0
}

// noticeList shows notices; those with a place in the audio seek there.
func (a *app) noticeList(t *core.Take, key string, notices []core.TakeNotice, studio bool) {
	c := ui.Current()
	th := curTheme(c)
	build := func() {
		ui.Column().Key(key).Style(style.Gap(px(th, 2))).Children(func() {
			for i, n := range notices {
				color := style.Palette.Warning
				if n.Severity == "error" {
					color = style.Palette.Danger
				} else if n.Severity == "info" {
					color = style.Palette.TextMuted
				}
				row := ui.ButtonBase().Key(fmt.Sprintf("%s-%d", key, i)).Style(style.Padding(px(th, 3), px(th, 6)), style.Radius(px(th, radiusTag)), style.NoShrink(true)).Label(noticeText(n))
				seek := n.Start > 0 || n.End > 0
				if seek {
					row.Style(style.Hover(style.Background(tok(th).Hover)))
					row.OnClick(func() {
						defer a.bump()
						a.seekTake(t, n.Start)
					})
					row.Tooltip(i18n.T("Play from here"))
				}
				row.Children(func() {
					ui.Box().Style(style.Width(px(th, 6)), style.Height(px(th, 6)), style.Radius(px(th, 3)), style.Background(color), style.NoShrink(true))
					if seek {
						ui.Text(tlClock(n.Start)).Style(style.Font(monoFont), style.FontSize(px(th, fsMicro)), style.TextColor(tok(th).Text3), style.Width(px(th, 52)), style.NoShrink(true))
					}
					ui.Text(noticeText(n)).Style(style.FontSize(px(th, fsCaption)), style.Grow(1), style.MinWidth(0))
				})
			}
		})
	}
	if maxH := noticeMaxHeight(th, studio, len(notices)); maxH > 0 {
		scope := "detail"
		if studio {
			scope = "studio"
		}
		scrollView(a, scope+"-"+key+"-scroll").Style(style.MinHeight(0), style.MaxHeight(maxH)).Children(build)
		return
	}
	build()
}

// checkResults shows what Check audio found.
func (a *app) checkResults(t *core.Take, studio bool) {
	c := ui.Current()
	th := curTheme(c)
	switch {
	case a.checking[t.ID]:
		caption(i18n.T("Checking…"))
	case t.Render == nil || !t.Render.QCDone:
	case len(t.Render.Issues) == 0:
		ui.Row().Style(style.Gap(px(th, 6)), style.Align(style.Center)).Children(func() {
			ui.Icon(icons.CheckCircle.Linear).Style(style.Width(px(th, 14)), style.Height(px(th, 14)), style.TextColor(style.Palette.Success), style.NoShrink(true))
			ui.Text(i18n.T("No problems found: no clipping, silences or sudden jumps in loudness.")).Style(style.FontSize(px(th, fsCaption)), style.TextColor(style.Palette.Success))
		})
	default:
		ui.Text(i18n.N(len(t.Render.Issues), "Check audio found %d thing to look at:", "Check audio found %d things to look at:", len(t.Render.Issues))).
			Style(style.FontSize(px(th, fsCaption)), style.FontWeight(600))
		a.noticeList(t, "qc", t.Render.Issues, studio)
	}
}

func (a *app) takeAge(t *core.Take, credit string) *ui.Memo[string] {
	prefix := a.takeVoiceName(t) + " · " + i18n.T("%.1f s", t.AudioSeconds)
	return a.agoLabel(prefix, t.CreatedAt, credit)
}

// outputPanel is a take's panel: the Studio's latest take, or the
// History's selected one (detailed: the recipe follows). A flat card:
// play, the waveform, what the take is, and its actions as icons.
func (a *app) outputPanel(t *core.Take, latest bool) {
	a.takePanel(t, latest, false)
}

// takePanel is outputPanel; studio adds Text to speech's hand-offs (0.5
// F3): 「换个音色」 beside the actions, and the rest in ⋯ (takeHandoffs).
func (a *app) takePanel(t *core.Take, latest, studio bool) {
	if t.Origin == core.TakeMusic || t.Music != nil {
		studio = false
	}
	c := ui.Current()
	th := curTheme(c)
	k := tok(th)
	card().Style(style.Padding(px(th, sp3), px(th, sp4)), style.Gap(px(th, sp2))).Children(func() {
		ui.Row().Style(style.Gap(px(th, sp3)), style.Align(style.Center)).Children(func() {
			playing := a.pl.Playing(t.ID)
			label, ic := i18n.T("Play"), icons.Play
			if playing {
				label, ic = i18n.T("Pause"), icons.Pause
			}
			play := ui.ButtonBase().Key("play").Style(style.Width(px(th, 36)), style.Height(px(th, 36)), style.Radius(px(th, 18)), style.Align(style.Center), style.Justify(style.Center)).Label(label).Tooltip(label)
			play.Style(
				style.Background(k.Ink),
				style.Hover(style.Background(k.InkHover)),
				style.Pressed(style.Background(k.InkPressed)),
			)
			play.Children(func() {
				ui.Icon(ic.Bold).Style(style.Width(px(th, 16)), style.Height(px(th, 16)), style.TextColor(k.OnInk))
			})
			play.OnClick(func() {
				defer a.bump()
				a.play(t)
			})
			a.waveform(t)
			a.dragHandle(t)
		})
		ui.Row().Style(style.Gap(px(th, sp2)), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(th, 2))).Children(func() {
				title := t.Text
				if latest {
					title = i18n.T("Latest take")
				}
				ui.Text(title).Style(style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				var m ui.Element
				if studio {
					m = ui.Text(a.takeAge(t, "")).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0)).Tooltip(clipMeta(t) + "\n" + fileDetails(t))
				} else {
					meta := renderedIn(t)
					if latest {
						meta = clipMeta(t)
					}
					m = truncText(meta + " · " + fileDetails(t))
				}
				m.Style(style.FontSize(px(th, fsCaption)), style.TextColor(k.Text2))
			})
			if studio {
				ui.Dynamic(func() {
					narrow := a.studioNarrow()
					labelOrIcon(icons.UserSpeakRounded, i18n.T("Another voice"), narrow).
						Tooltip(i18n.T("Regenerate with another voice")).OnClick(func() {
						defer a.bump()
						a.revoice(t)
					})
				})
			}
			a.starButton(t)
			if t.Origin == core.TakeMusic || t.Music != nil {
				ui.Dynamic(func() {
					narrow := a.studioNarrow()
					labelOrIcon(icons.Tuning2, i18n.T("Enhance sound"), narrow).Key("music-enhance").Tooltip(i18n.T("Enhance sound")).OnClick(func() { a.openMusicPolish(t) })
				})
				if t.HasWords() || (t.Music != nil && !t.Music.Instrumental && strings.TrimSpace(t.Music.Lyrics) != "") {
					tk := t
					if tk.HasWords() {
						b := iconButton(icons.ClockCircle, i18n.T("Time preview")).Key("take-align-preview").
							Tooltip(i18n.T("Preview word-level highlights and export timestamps"))
						b.Style(style.Background(k.AccentSoft), style.TextColor(k.AccentInk))
						b.OnClick(func() {
							defer a.bump()
							a.openAlignForTake(tk)
						})
					} else {
						iconButton(icons.ClockCircle, i18n.T("Align timestamps")).Key("take-align-open").
							Tooltip(i18n.T("Open in Time alignment with this take's audio and text")).OnClick(func() {
							defer a.bump()
							a.openAlignForTake(tk)
						})
					}
				}
			} else {
				tk := t
				if tk.HasWords() {
					b := iconButton(icons.ClockCircle, i18n.T("Time preview")).Key("take-align-preview").
						Tooltip(i18n.T("Preview word-level highlights and export timestamps"))
					b.Style(style.Background(k.AccentSoft), style.TextColor(k.AccentInk))
					b.OnClick(func() {
						defer a.bump()
						a.openAlignForTake(tk)
					})
				} else {
					iconButton(icons.ClockCircle, i18n.T("Align timestamps")).Key("take-align-open").
						Tooltip(i18n.T("Open in Time alignment with this take's audio and text")).OnClick(func() {
						defer a.bump()
						a.openAlignForTake(tk)
					})
				}
				checked := t.Render != nil && t.Render.QCDone
				check := iconToggle(icons.Pulse2, a.checkOpen[t.ID] && checked, i18n.T("Check audio")).
					Tooltip(i18n.T("Look for clipping, silences and jumps in loudness"))
				check.OnClick(func() {
					defer a.bump()
					if checked {
						a.checkOpen[t.ID] = !a.checkOpen[t.ID]
					} else {
						a.checkTake(t)
					}
				})
			}
			iconButton(icons.Export, i18n.T("Export audio")).Tooltip(i18n.T("Export the audio: format, quality, loudness")).OnClick(func() {
				defer a.bump()
				a.openExport(t) // export_dialog.go
			})
			path := a.takeStore.AudioPath(*t)
			moreMenu("", func(m *ui.Menu) {
				if studio {
					a.takeHandoffs(m, t, false)
					return
				}
				m.Item(i18n.T("Show in Finder")).OnClick(func() {
					defer a.bump()
					mygo.Shell.ShowItemInFolder(path)
				})
			})
		})
		if t.Credit != "" {
			a.creditLine(t) // voicevox_view.go (thread #171)
		}
		if t.Render != nil && len(t.Render.Warnings) > 0 {
			a.noticeList(t, "warn", t.Render.Warnings, studio)
		}
		if a.checkOpen[t.ID] {
			a.checkResults(t, studio)
		}
	})
}

// starButton stars or unstars a take; starred takes are never pruned.
func (a *app) starButton(t *core.Take) {
	tip := i18n.T("Star: keep this take")
	if t.Starred {
		tip = i18n.T("Unstar")
	}
	iconToggle(icons.Star, t.Starred, tip).OnClick(func() {
		defer a.bump()
		a.setStarred(t, !t.Starred)
	})
}

// setStarred stars a take in the background (TakeUpdated follows).
func (a *app) setStarred(t *core.Take, on bool) {
	id := t.ID
	t.Starred = on // at once in the snapshot; the event confirms it
	svc := a.lib.svc.Takes
	a.background(func() {
		if err := svc.SetStarred(context.Background(), id, on); err != nil {
			a.post(func() { a.toastWarn(i18n.T("Could not star the take: %v", err)) })
		}
	})
}

// modelName names a take's model.
func modelName(repo string) string { return catalog.Builtin().DisplayName(repo) }
