package main

// The longform outputs: the finished render's files, the loudness report,
// and saving audio and chapters; split from longform_view.go.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// lfOutputs shows a finished render as a flat card like the Studio's
// take: play, what it is, Save ▾ (the book, chapters, cue sheet, stems)
// and ⋯ (Show in Finder); then the loudness checks and (Audiobook) the
// read-along player.
func (a *app) lfOutputs(p *lfPage) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	r := a.lfRenders[p.render]
	if r == nil || r.rec.State != core.RenderDone || r.body.Output == nil {
		return
	}
	out := r.body.Output
	id := "book:" + r.rec.ID
	posSig := ui.NewSignal(0)
	progSig := ui.NewSignal(float64(a.pl.Progress(id)))
	bumpPos := func() {
		posSig.Set(posSig.Peek() + 1)
		progSig.Set(float64(a.pl.Progress(id)))
	}
	ui.Effect(func() {
		_ = posSig.Get()
		if !a.pl.Playing(id) {
			return
		}
		if !a.pauseTimer(c, refreshAll) {
			ui.OnCleanup(c.After(200*time.Millisecond, bumpPos))
		}
	})
	card().Style(style.Padding(px(t, sp3), px(t, sp4))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp3)), style.Align(style.Center)).Children(func() {
			playButtonReactive(func() bool {
				_ = posSig.Get()
				return a.pl.Playing(id)
			}, false, 36).Key("lf-out-play").OnClick(func() {
				if err := a.pl.Toggle(id, out.Book); err != nil {
					a.toastWarn(i18n.T("Can't play: %v", err))
					return
				}
				bumpPos()
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2))).Children(func() {
				title := i18n.T("Story ready")
				if r.rec.Kind == core.ProjectAudiobook {
					title = i18n.T("Audiobook ready")
				}
				ui.Text(title).Style(style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				meta := lfClock(time.Duration(out.Seconds*float64(time.Second))) + " · " + humanBytes(out.Bytes)
				if n := doneCached(&r.body); n > 0 {
					meta += " · " + i18n.N(n, "Reused %d already-rendered chapter.", "Reused %d already-rendered chapters.", n)
				}
				truncText(meta).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
			})
			hasWords := services.RenderHasWords(r.body)
			if hasWords {
				rr := r
				b := iconButton(icons.ClockCircle, i18n.T("Time preview")).Key("lf-align-preview").
					Tooltip(i18n.T("Preview word-level highlights and export timestamps"))
				b.Style(style.Background(k.AccentSoft), style.TextColor(k.AccentInk))
				b.OnClick(func() {
					defer a.bump()
					a.openAlignOutput(out.Book, rr.rec.Title, rr.body.Spec.Lang, services.RenderAlignment(rr.rec, rr.body))
				})
			}
			dropButton(icons.Export, i18n.T("Save")).Style(style.NoShrink(true)).Menu(func(m *ui.Menu) {
				m.Submenu(i18n.T("Whole book"), func(m *ui.Menu) {
					if out.Encoded != "" {
						enc := out.Encoded
						m.Item(i18n.T("M4B audiobook")).OnClick(func() {
							defer a.bump()
							a.saveOutput(r, "book", enc, "m4b", 0)
						})
					}
					for _, bits := range bitDepths {
						m.Item(i18n.T("WAV, %s", bitsLabel(bits))).OnClick(func() {
							defer a.bump()
							a.saveOutput(r, "book", out.Book, "wav", bits)
						})
					}
					a.ffmpegBookItems(m, r) // M7a: MP3/Opus with chapters (ffmpeg_formats.go)
				})
				m.Item(i18n.T("One WAV per chapter")).OnClick(func() {
					defer a.bump()
					a.saveChapters(r)
				})
				m.Item(i18n.T("Chapter times (.txt)")).OnClick(func() {
					defer a.bump()
					a.saveOutput(r, "cues", out.Cues, "txt", 0)
				})
				if hasWords {
					rr := r
					m.Submenu(i18n.T("Timestamps and subtitles"), func(m *ui.Menu) {
						for _, item := range []struct {
							fmtID, label string
						}{
							{services.AlignFormatSRT, i18n.T("Subtitles (.srt)")},
							{services.AlignFormatVTT, i18n.T("WebVTT subtitles (.vtt)")},
							{services.AlignFormatASS, i18n.T("ASS karaoke subtitles (.ass)")},
							{services.AlignFormatLRC, i18n.T("Synchronised lyrics (.lrc)")},
							{services.AlignFormatJSON, i18n.T("Word timestamps (.json)")},
						} {
							fmtID := item.fmtID
							m.Item(item.label).OnClick(func() {
								defer a.bump()
								a.saveRenderAlignment(rr, fmtID)
							})
						}
					})
				}
				if len(out.Stems) > 0 {
					m.Submenu(i18n.T("Stems"), func(m *ui.Menu) {
						for _, s := range out.Stems {
							name := s.Character
							if name == "" {
								name = i18n.T("Narrator")
							}
							m.Item(name).OnClick(func() {
								defer a.bump()
								a.saveOutput(r, "stem", s.File, "wav", 0)
							})
							a.ffmpegStemItems(m, r, s, name) // M7a: ffmpeg_formats.go
						}
					})
				}
			})
			moreMenu("", func(m *ui.Menu) {
				m.Item(i18n.T("Show in Finder")).OnClick(func() {
					defer a.bump()
					mygo.Shell.ShowItemInFolder(out.Book)
				})
			})
		})
		ui.Show(func() bool {
			_ = posSig.Get()
			return a.pl.Current() == id
		}, func() {
			ui.Slider(progSig, 0, 1).Key("out-seek").Label(i18n.T("Position")).OnChange(func() {
				a.pl.Seek(id, float32(progSig.Peek()))
			})
		})
		if out.EncodeError != "" {
			ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
				iconMark(icons.DangerTriangle, style.Palette.Warning, "")
				caption(i18n.T("No M4B: %s", out.EncodeError)).Style(style.TextColor(style.Palette.Warning), style.Grow(1), style.MinWidth(0))
			})
		}
		if warn := lfAlignWarningText(r.body); warn != "" {
			ui.Row().Key("lf-align-warn").Style(style.Gap(px(t, 6))).Children(func() {
				iconMark(icons.DangerTriangle, style.Palette.Warning, "")
				caption(warn).Style(style.TextColor(style.Palette.Warning), style.Grow(1), style.MinWidth(0))
			})
		}
		a.loudnessReport(p, r)
		a.renderCredits(r.body.Summary.Credits) // voicevox_longform.go (thread #171)
		if r.rec.Kind == core.ProjectAudiobook {
			a.readAlongView(p, r)
		}
	})
}

// doneCached counts the chapters a render reused.
func doneCached(b *services.RenderBody) int {
	n := 0
	for _, c := range b.Chapters {
		if c.State == services.ChapterCached {
			n++
		}
	}
	return n
}

// loudnessReport shows the book's loudness against its target and each
// chapter's checks.
func (a *app) loudnessReport(p *lfPage, r *lfRender) {
	c := ui.Current()
	t := curTheme(c)
	out := r.body.Output
	rep := out.Loudness
	line := i18n.T("%.1f LUFS · peak %.1f dBTP · LRA %.1f LU", rep.Integrated, rep.TruePeak, rep.Range)
	if rep.Target == "" {
		caption(line)
		return
	}
	failed := 0
	for _, ch := range out.Chapters {
		if !ch.Report.Compliant {
			failed++
		}
	}
	openSig := ui.NewSignal(p.open["loudness"])
	ui.Watch(openSig.Get, func(v, _ bool) { p.open["loudness"] = v })
	head := i18n.T("%s: every chapter passes", strings.ToUpper(rep.Target))
	if failed > 0 {
		head = i18n.N(failed, "%[2]s: %[1]d chapter fails a check", "%[2]s: %[1]d chapters fail a check", failed, strings.ToUpper(rep.Target))
	}
	var summary func()
	if !p.narrow {
		summary = func() {
			caption(line).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1)).Tooltip(line)
		}
	}
	collapsible(head, openSig, summary, func() {
		ui.Column().Style(style.Gap(px(t, 4))).Children(func() {
			if p.narrow {
				caption(line)
			}
			for i, ch := range out.Chapters {
				title := ch.Title
				if title == "" {
					title = i18n.T("Chapter %d", i+1)
				}
				var bad []string
				for _, k := range ch.Report.Checks {
					if !k.OK {
						bad = append(bad, checkText(k.Code))
					}
				}
				floor := fmt.Sprintf("%.0f dB", ch.Report.NoiseFloor)
				if ch.Report.NoiseFloor <= -119 {
					floor = i18n.T("digital silence")
				}
				text := fmt.Sprintf("%s · %.1f LUFS · %.1f dBTP · RMS %.1f dB · %s %s", title, ch.Report.Integrated, ch.Report.TruePeak, ch.Report.RMS, i18n.T("floor"), floor)
				if len(bad) > 0 {
					text += " · " + strings.Join(bad, ", ")
				}
				ui.Row().Key("loud-" + strconv.Itoa(i)).Style(style.Gap(px(t, sp2))).Children(func() {
					if ch.Report.Compliant {
						iconMark(icons.CheckCircle, style.Palette.Success, "")
					} else {
						iconMark(icons.CloseCircle, style.Palette.Danger, "")
					}
					ui.Text(text).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2), style.Grow(1), style.MinWidth(0))
				})
			}
		})
	})
}

// checkText names a loudness check.
func checkText(code string) string {
	switch code {
	case "integrated":
		return i18n.T("loudness out of range")
	case "true_peak":
		return i18n.T("peaks too high")
	case "rms":
		return i18n.T("RMS out of range")
	case "noise_floor":
		return i18n.T("noise floor too high")
	case "silent":
		return i18n.T("silent")
	}
	return code
}

// saveOutput asks where to save one of a render's files, writes it (a WAV
// at bits, 0 = as it is) and records the export.
func (a *app) saveOutput(r *lfRender, kind, src, ext string, bits int) {
	name := services.SafeFileName(r.rec.Title, "audiobook")
	switch kind {
	case "cues":
		name += " cues"
	case "stem":
		name += " " + strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	}
	rec, lib := r.rec, a.lib.svc.Library
	a.saveFile(mygo.SaveDialogOptions{Title: i18n.T("Save as"), DefaultPath: name + "." + ext,
		Filters: fileTypes(strings.ToUpper(ext), ext)}, func(dst string) {
		if filepath.Ext(dst) == "" {
			dst += "." + ext
		}
		a.background(func() { a.writeOutput(lib, rec, kind, src, dst, ext, bits) })
	})
}

// writeOutput copies (or converts) src to dst and records the export.
func (a *app) writeOutput(lib *services.Library, rec core.Render, kind, src, dst, ext string, bits int) {
	err := writeRenderFile(context.Background(), lib, rec, kind, src, dst, ext, bits)
	a.post(func() {
		if err != nil {
			a.toastWarn(i18n.T("Export failed: %v", err))
		} else {
			a.toast(i18n.T("Saved %s", filepath.Base(dst)))
		}
	})
}

// saveChapters copies every chapter's WAV into a folder.
func (a *app) saveChapters(r *lfRender) {
	rec, chs, lib := r.rec, slices.Clone(r.body.Output.Chapters), a.lib.svc.Library
	credits := slices.Clone(r.body.Summary.Credits)
	a.openFile(mygo.OpenDialogOptions{Title: i18n.T("Save chapters"), Directory: true,
		ButtonLabel: i18n.T("Save here")}, func(dir string) {
		a.background(func() { a.writeChapters(lib, rec, chs, dir, credits) })
	})
}

func (a *app) writeChapters(lib *services.Library, rec core.Render, chs []services.BookChapter, dir string, credits []string) {
	_, err := writeRenderChapters(context.Background(), lib, rec, chs, dir, credits)
	a.post(func() {
		if err != nil {
			a.toastWarn(i18n.T("Export failed: %v", err))
		} else {
			a.toast(i18n.N(len(chs), "Saved %d chapter", "Saved %d chapters", len(chs)))
		}
	})
}

// writeRenderFile copies (or converts to a WAV of bits; 0 = as it is) a
// render's file src to dst and records the export (Save and the API's
// export_longform).
func writeRenderFile(ctx context.Context, lib *services.Library, rec core.Render, kind, src, dst, ext string, bits int) error {
	var err error
	if bits > 0 {
		err = services.ConvertWAV(ctx, src, dst, bits)
	} else {
		err = services.CopyFile(ctx, src, dst)
	}
	if err == nil {
		_, err = lib.RecordExport(ctx, core.Export{Kind: kind, SourceID: rec.ID, ProjectID: rec.ProjectID, Title: rec.Title, Path: dst, Format: ext})
	}
	return err
}

// writeRenderChapters copies every chapter's WAV into dir as "NN Title.wav"
// and records each export; it returns the files written.
//
// credits, when there are any, go beside them as credits.txt (thread
// #171).
func writeRenderChapters(ctx context.Context, lib *services.Library, rec core.Render, chs []services.BookChapter, dir string, credits []string) ([]string, error) {
	var files []string
	if err := services.WriteCredits(dir, credits); err != nil {
		return files, err
	}
	if len(credits) > 0 {
		files = append(files, filepath.Join(dir, services.CreditsFile))
	}
	for i, ch := range chs {
		title := ch.Title
		if title == "" {
			title = services.Untitled(i + 1)
		}
		dst := filepath.Join(dir, fmt.Sprintf("%02d %s.wav", i+1, services.SafeFileName(title, "chapter")))
		if err := services.CopyFile(ctx, ch.File, dst); err != nil {
			return files, err
		}
		files = append(files, dst)
		lib.RecordExport(ctx, core.Export{Kind: "chapter", SourceID: rec.ID, ProjectID: rec.ProjectID, Title: rec.Title + " · " + title, Path: dst, Format: "wav"})
	}
	return files, nil
}
