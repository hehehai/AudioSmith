package main

// The longform render bar: status, the chapter tracker and interrupted
// renders; split from longform_view.go.

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// lfRenderPanel is the render bar and the outputs, scrolling when they
// would take more than half the page.
func (a *app) lfRenderPanel(p *lfPage) {
	c := ui.Current()
	t := curTheme(c)
	scrollView(a, "lf-panel").Style(style.MaxHeight(style.Percent(55)), style.NoShrink(true)).Children(func() {
		ui.Column().Style(style.Gap(px(t, sp3))).Children(func() {
			a.lfRenderBar(p)
			a.lfOutputs(p)
		})
	})
}

// lfRenderBar is Generate / Stop, the reason it can't, and the progress.
func (a *app) lfRenderBar(p *lfPage) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	r := a.lfRenders[p.render]
	running := r != nil && r.rec.State == core.RenderRunning
	blocker := a.lfBlocker(p)
	ui.Column().Key("lf-render").Style(style.Gap(px(t, sp2))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.MinHeight(px(t, 32))).Children(func() {
			label := i18n.T("Generate")
			if p.kind == core.ProjectAudiobook {
				label = i18n.T("Create audiobook")
			}
			switch {
			case running:
				ui.Spinner()
				renderID := r.rec.ID
				ui.Text(func() string {
					a.liveTick()
					cur := a.lfRenders[renderID]
					if cur == nil {
						cur = r
					}
					return a.renderStatus(cur)
				}).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
				secondaryIconButton(icons.Stop, i18n.T("Stop")).Label(i18n.T("Stop")).Disabled(r.body.Stopping).OnClick(func() {
					defer a.bump()
					a.stopLf(p)
				})
			default:
				msg := blocker
				if msg == "" {
					msg = a.lfReadyLine(p)
				}
				if blocker != "" {
					iconMark(icons.DangerTriangle, style.Palette.Warning, "")
				}
				txt := caption(msg).Style(style.Grow(1), style.MinWidth(0))
				if blocker != "" {
					txt.Style(style.TextColor(style.Palette.Warning))
				}
				if r != nil && (r.rec.State == core.RenderFailed || r.rec.State == core.RenderStopped) {
					uiButton(i18n.X("render", "Resume")).Key("lf-resume").Tooltip(i18n.T("Render what is missing: finished chapters are kept")).
						Disabled(a.activeRender() != nil).OnClick(func() {
						defer a.bump()
						a.resumeLf(p, r.rec.ID)
					})
				}
				// Clear: start over with other text (Undo brings it back).
				if p.kind == core.ProjectStory && len(p.doc.Lines) > 0 {
					ghostIconButton(icons.TrashBinMinimalistic, i18n.X("story", "Clear")).
						Tooltip(i18n.T("Remove every line to start again; the cast stays")).OnClick(func() {
						defer a.bump()
						a.clearLfUndo(p)
					})
				}
				primaryButton(label).Disabled(blocker != "").OnClick(func() {
					defer a.bump()
					a.startLf(p, "")
				})
			}
		})
		if r == nil {
			return
		}
		switch {
		case running:
			a.chapterTracker(r)
		case r.rec.State == core.RenderFailed:
			n := r.body.Failed()
			msg := renderErrorText(&r.body)
			if n > 0 {
				msg = i18n.N(n, "%d chapter failed: Resume retries just that one.", "%d chapters failed: Resume retries just those.", n) + " " + msg
			}
			ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
				iconMark(icons.DangerCircle, style.Palette.Danger, "")
				caption(msg).Style(style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0)).Selectable()
				where := "Stories › Render"
				if p.kind == core.ProjectAudiobook {
					where = "Audiobook › Render"
				}
				a.reportLink(failure{key: r.rec.ID, title: i18n.T("The render failed"), code: codeAudiobook, kind: kindRender,
					where: where, message: renderErrorText(&r.body)})
			})
			a.chapterTracker(r)
		case r.rec.State == core.RenderStopped:
			caption(i18n.T("Stopped: finished chapters are kept; Resume goes on from them.")).Style(style.TextColor(k.Text2))
		}
	})
	a.interruptedRenders(p)
}

// lfReadyLine says what Generate will make.
func (a *app) lfReadyLine(p *lfPage) string {
	st := p.stats
	if st.Chapters == 0 || p.kind == core.ProjectAudiobook { // the Audiobook's stats show above its manuscript
		return ""
	}
	return i18n.N(st.Chapters, "%d chapter", "%d chapters", st.Chapters) + " · " + i18n.T("≈ %s", formatDuration(st.Seconds))
}

// renderStatus is a running render's one line.
func (a *app) renderStatus(r *lfRender) string {
	b := &r.body
	if b.Stopping {
		return i18n.T("Stopping…")
	}
	if b.Assembling {
		if b.Assembled > 0 {
			return i18n.T("Assembling the audiobook… %d%%", int(b.Assembled*100))
		}
		return i18n.T("Assembling the audiobook…")
	}
	cur := 0
	for i, c := range b.Chapters {
		if c.State == services.ChapterRendering {
			cur = i + 1
		}
	}
	if cur == 0 {
		return i18n.T("Waiting for the engine…")
	}
	return i18n.T("Synthesizing chapter %d of %d", cur, len(b.Chapters))
}

// renderFraction returns the overall progress fraction (0..1) for r.
func renderFraction(r *lfRender) float64 {
	if r == nil {
		return 0
	}
	b := &r.body
	total, done := 0.0, 0.0
	for _, ch := range b.Chapters {
		total += float64(ch.Chars)
		switch ch.State {
		case services.ChapterDone, services.ChapterCached:
			done += float64(ch.Chars)
		case services.ChapterRendering:
			done += float64(ch.Chars) * ch.Fraction
		}
	}
	frac := 0.0
	if total > 0 {
		frac = done / total
	}
	if b.Assembling || r.rec.State == core.RenderDone {
		frac = 1
	}
	return frac
}

// chapterTracker: elapsed, ETA, a bar, and every chapter's state.
func (a *app) chapterTracker(r *lfRender) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	renderID := r.rec.ID
	curRender := func() *lfRender {
		if cur := a.lfRenders[renderID]; cur != nil {
			return cur
		}
		return r
	}
	if r.rec.State == core.RenderRunning {
		a.everySecond() // the clock, a live part (live.go)
	}
	fillCard().Style(style.Padding(px(t, sp3)), style.Gap(px(t, sp2))).Children(func() {
		ui.ProgressBar(func() float64 {
			a.liveTick()
			return renderFraction(curRender())
		}).Label(i18n.T("Render progress"))
		ui.Text(func() string {
			a.liveTick()
			cur := curRender()
			b := &cur.body
			now := a.now()
			info := i18n.T("%d of %d chapters", b.Done(), len(b.Chapters))
			if !b.Started.IsZero() && cur.rec.State == core.RenderRunning {
				info += " · " + i18n.T("elapsed %s", lfClock(now.Sub(b.Started)))
				if eta, ok := services.ETA(b, now); ok && !b.Assembling {
					info += " · " + i18n.T("~%s left", lfClock(eta))
				}
			}
			return info
		}).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
		ui.ScrollView().Key("lf-chapters").Style(style.MaxHeight(px(t, 200))).Children(func() {
			ui.Column().Style(style.Gap(px(t, 2))).Children(func() {
				for i, ch := range r.body.Chapters {
					idx := i
					title := ch.Title
					if title == "" {
						title = i18n.T("Chapter %d", i+1)
					}
					chapterText := func() string {
						cur := ch
						if cr := curRender(); idx < len(cr.body.Chapters) {
							cur = cr.body.Chapters[idx]
						}
						extra := ""
						switch cur.State {
						case services.ChapterRendering:
							extra = " · " + strconv.Itoa(int(cur.Fraction*100)) + "%"
						case services.ChapterCached:
							extra = " · " + i18n.T("cached")
						case services.ChapterFailed:
							extra = " · " + i18n.T("failed: %s", jobErrorText(cur.Error))
						case services.ChapterStopped:
							extra = " · " + i18n.T("stopped")
						}
						return title + extra
					}
					ui.Row().Key("ch-"+strconv.Itoa(i)).Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.MinHeight(px(t, 22))).Children(func() {
						ui.Box().Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
							switch ch.State {
							case services.ChapterRendering:
								statusDot(k.Accent)
							case services.ChapterDone:
								iconMark(icons.CheckCircle, style.Palette.Success, "")
							case services.ChapterCached:
								iconMark(icons.CheckCircle, k.Text2, "")
							case services.ChapterFailed:
								iconMark(icons.CloseCircle, style.Palette.Danger, "")
							case services.ChapterStopped:
								iconMark(icons.Stop, k.Text3, "")
							default:
								statusDot(k.G[5])
							}
						})
						if ch.State == services.ChapterRendering {
							ui.Text(func() string {
								a.liveTick()
								return chapterText()
							}).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.FontSize(px(t, fsCaption)), style.Grow(1))
						} else {
							truncText(chapterText()).Style(style.FontSize(px(t, fsCaption)), style.Grow(1))
						}
					})
				}
			})
		})
	})
}

// lfClock is "M:SS" or "H:MM:SS".
func lfClock(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// interruptedRenders lists this page's renders that stopped or failed
// (other than the one shown), with Resume.
func (a *app) interruptedRenders(p *lfPage) {
	c := ui.Current()
	t := curTheme(c)
	var list []*lfRender
	for _, id := range a.lfRecent {
		r := a.lfRenders[id]
		if r == nil || r.rec.Kind != p.kind || id == p.render {
			continue
		}
		if r.rec.State == core.RenderFailed || r.rec.State == core.RenderStopped {
			list = append(list, r)
		}
		if len(list) == 3 {
			break
		}
	}
	for _, r := range list {
		ui.Row().Key("int-"+r.rec.ID).Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Padding(px(t, sp2), px(t, sp2), px(t, sp2), px(t, sp3)), style.Radius(px(t, radiusControl)), style.BorderWidth(1), style.BorderColor(tok(t).Line)).Children(func() {
			iconMark(icons.Stop, tok(t).Text3, "")
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				truncText(i18n.T("Interrupted: %s", r.rec.Title))
				ui.Text(i18n.T("%d of %d chapters are made", r.body.Done(), len(r.body.Chapters))).Style(style.FontSize(px(t, fsMicro)), style.TextColor(tok(t).Text2))
			})
			ghostButton(i18n.T("Show")).OnClick(func() {
				defer a.bump()
				p.render = r.rec.ID
			})
			uiButton(i18n.X("render", "Resume")).Key("resume").Disabled(a.activeRender() != nil).OnClick(func() {
				defer a.bump()
				a.resumeLf(p, r.rec.ID)
			})
		})
	}
}
