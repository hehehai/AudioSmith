package main

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// studioPage is Text to speech (0.5 F3, after ElevenLabs): on the left
// the script — its toolbar, the editor, example chips while it is empty,
// then the latest take and the generate bar at the foot; on the right the
// panel, 设置 | 历史 (studio_panel.go). Its header: the title, ‹ ›, and
// the panel's toggle.
func (a *app) studioPage() {
	c := ui.Current()
	t := c.Theme()
	inline, shown := a.studioInspectorShown()
	ui.Shortcut(ui.Alt, ui.KeySlash, func // wherever the focus is, the script editor's too
	() {
		a.composer.insertOpen = !a.composer.insertOpen
		a.bump()
	})
	if msg := a.composer.undoToast; msg != "" {
		a.composer.undoToast = ""
		c.ToastAction(msg, i18n.T("Undo"), a.undoScript)
	}
	if strings.TrimSpace(a.text) == "" {
		a.ttsUI.use = "" // an example's use lasts as long as its text
	}
	pageHeaderBar(pageHead{title: pageTitle("/studio"), tools: func(bool) {
		tip := i18n.T("Show settings and history")
		if shown {
			tip = i18n.T("Hide settings and history")
		}
		panelToggle(icons.PanelRight, shown, tip).OnClick(func() {
			a.composer.panel, a.composer.panelSet = !shown, true
			a.bump()
		})
	}})
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		a.scriptColumn(shown)
		// In its lane beside the script, or, too narrow for both, over it.
		a.floating(floatPanel{key: "studio-panel", label: i18n.T("Text to speech panel"), w: px(t, studioPanelWidth),
			lane: inline, fill: true, close: func() { a.composer.panel, a.composer.panelSet = false, true; a.bump() }},
			shown, func() { a.studioPanel(!inline) })
	})
	// After the inputs above applied this frame's edits.
	a.autosaveStudio()
}

// scriptColumn is the left column: toolbar, script (and chips), then the
// latest take, what keeps Generate back or the job's progress, and the bar.
func (a *app) scriptColumn(panelShown bool) {
	c := ui.Current()
	t := curTheme(c)
	inline, _ := a.studioInspectorShown()
	right := gutterRBeside(t, px(t, studioPanelWidth), inline && panelShown)
	ui.Column().Key("script-column").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
		ui.Column().Style(style.Padding(bodyTop(t), right, 0, gutterL(t)), style.NoShrink(true)).Children(func() {
			a.composerToolbar()
		})
		sc := scrollView(a, "composer-scroll").Style(style.Grow(1), style.MinHeight(func() float32 {
			return min(px(t, 120), max(c.Size().Get().Height*0.25, px(t, 72)))
		}))
		// The script fills what the scroll shows; the column scrolls when
		// the chips leave it too little.
		fillSig := ui.NewSignal(a.ttsUI.scriptFill)
		sc.Children(func() {
			ui.Column().Style(style.MinHeight(func() float32 { return fillSig.Get() }), style.Padding(0, right, px(t, sp3), gutterL(t)), style.Gap(px(t, sp4))).Children(func() {
				a.scriptView()
				ui.Show(a.scriptEmptySig(), func() {
					a.exampleChips()
				})
			})
		})
		c.Post(func() {
			if h := sc.Bounds().H; h > 0 && h != fillSig.Peek() {
				a.ttsUI.scriptFill = h
				fillSig.Set(h)
			}
		})
		hasStaticFoot := a.lastClip() != nil || a.job != nil || a.jobError != ""
		ui.Column().Key("script-foot").Style(style.Padding(0, right, px(t, sp4), gutterL(t)), style.MinHeight(0)).Children(func() {
			scrollView(a, "script-foot-scroll").Style(
				style.MinHeight(0),
				style.MaxHeight(func() float32 {
					return max(px(t, 120), c.Size().Get().Height*0.42)
				}),
			).Children(func() {
				col := ui.Column().Style(style.Gap(px(t, sp3)))
				if hasStaticFoot {
					col.Style(style.Padding(0, 0, px(t, sp3), 0))
				}
				col.Children(func() {
					if cl := a.lastClip(); cl != nil {
						a.takePanel(cl, true, true)
					}
					if a.job != nil {
						a.jobStatus()
					} else if a.jobError != "" {
						a.jobProblem()
					}
					ui.Dynamic(func() {
						_ = a.scriptRevSig().Get()
						a.readinessLine(a.scriptStats(), !hasStaticFoot)
					})
				})
			})
			ui.Dynamic(func() {
				_ = a.scriptRevSig().Get()
				a.generateBar(a.scriptStats(), panelShown)
			})
		})
	})
}

// studioInspectorShown says whether the panel shows, and whether beside
// the script (inline) or over it: beside when the page leaves the script
// room, which the toggle can change.
func (a *app) studioInspectorShown() (inline, shown bool) {
	c := ui.Current()
	t := c.Theme()
	w := c.Size().Get().Width
	side := a.sideW
	if a.railMode() {
		side = px(t, railWidth)
	}
	inline = w-side-px(t, studioPanelWidth) >= px(t, 440)
	shown = inline
	if a.composer.panelSet {
		shown = a.composer.panel
	}
	return inline, shown
}

// studioNarrow is true when the script column is narrow: its toolbar
// shows icons without their labels.
func (a *app) studioNarrow() bool {
	c := ui.Current()
	t := curTheme(c)
	w := c.Size().Get().Width
	side := a.sideW
	if a.railMode() {
		side = px(t, railWidth)
	}
	inline, shown := a.studioInspectorShown()
	if shown && inline {
		w -= laneWidth(t, px(t, studioPanelWidth))
	}
	return w-side < px(t, 500)
}

// composerToolbar: insert menu, import, pronunciation (the panel's
// toggle is in the page's header).
func (a *app) composerToolbar() {
	c := ui.Current()
	t := curTheme(c)
	ui.Dynamic(func() {
		narrow := a.studioNarrow()
		ui.Row().Key("script-toolbar").Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
			a.insertMenu(narrow)
			imp := i18n.T("Import script")
			labelOrIcon(icons.Import, imp, narrow).Tooltip(i18n.T("TXT, Markdown, DOCX, EPUB, SRT or VTT, inserted at the caret")).OnClick(func() {
				defer a.bump()
				a.importScript()
			})
			pron := i18n.T("Pronunciation")
			labelOrIcon(icons.TextSquare, pron, narrow).Tooltip(i18n.T("How words are said: your pronunciation dictionary")).OnClick(func() {
				defer a.bump()
				a.navigate("/settings/pronunciation")
			})
		})
	})
}

// afterSecond makes the live parts again (live.go) each time the time
// elapsed since start reaches a whole second, for a clock counting in
// seconds, while the view that asked shows and the window does.
func (a *app) afterSecond(start time.Time) {
	c := ui.Current()
	ui.Effect(func() {
		a.liveTick() // armed again after each live bump
		if a.pauseTimer(c, refreshLive) {
			return
		}
		cancel := c.After(time.Second-a.since(start)%time.Second, func() {
			now := c.Now()
			if now == a.lastTimerAt {
				return
			}
			a.lastTimerAt = now
			a.bumpLive()
		})
		ui.OnCleanup(cancel)
	})
}

// everySecond makes the live parts again every second while the view that
// asked shows and the window does (the activity cards' times, a render's
// clock).
func (a *app) everySecond() {
	c := ui.Current()
	ui.Effect(func() {
		a.liveTick()
		if a.pauseTimer(c, refreshLive) {
			return
		}
		cancel := c.After(time.Second, func() {
			now := c.Now()
			if now == a.lastTimerAt {
				return
			}
			a.lastTimerAt = now
			a.bumpLive()
		})
		ui.OnCleanup(cancel)
	})
}

// now is the time for the jobs' clocks (a.clock, else time.Now).
func (a *app) now() time.Time {
	if a.clock != nil {
		return a.clock()
	}
	return time.Now()
}

// since is the time elapsed since t on a's clock.
func (a *app) since(t time.Time) time.Duration { return a.now().Sub(t) }

// formatDuration is "45 s", "3 min 20 s", "1 h 05 min".
func formatDuration(seconds float64) string {
	s := int(math.Round(seconds))
	switch {
	case s < 60:
		return i18n.T("%d s", s)
	case s < 3600:
		if s%60 == 0 {
			return i18n.T("%d min", s/60)
		}
		return i18n.T("%d min %d s", s/60, s%60)
	}
	return i18n.T("%d h %02d min", s/3600, (s%3600)/60)
}

// typicalRTF is about how many seconds of audio a model makes per second
// on an M-series Mac, for the slow-generation warning.
func typicalRTF(family string) float64 {
	switch family {
	case "neutts_mini":
		return 25
	case "kokoro":
		return 20
	case "omnivoice":
		return 3
	}
	return 2
}

// statsText is the bar's caption: characters, estimated length, chunks.
func (a *app) statsText(st scriptStats) (string, float64) {
	speed := 1.0
	if a.preset().Has(catalog.CapSpeed) && a.speed > 0 {
		speed = a.speed
	}
	seconds := st.seconds / speed
	if a.preset().Has(catalog.CapDuration) && a.duration > 0 {
		seconds = a.duration
	}
	parts := i18n.T("%d characters", st.chars)
	if st.chunks > 0 {
		parts += " · " + i18n.T("≈ %s of audio", formatDuration(seconds))
	}
	if st.chunks > 1 {
		parts += " · " + i18n.N(st.chunks, "%d chunk", "%d chunks", st.chunks)
	}
	return parts, seconds
}

// readinessLine says what keeps Generate back (with Download when the
// model is missing), or warns of a long render. When padBottom is true,
// any emitted line adds bottom padding so an empty state takes zero height.
func (a *app) readinessLine(st scriptStats, padBottom bool) {
	c := ui.Current()
	t := curTheme(c)
	pad := func(el ui.Element) {
		if padBottom {
			el.Style(style.Padding(0, 0, px(t, sp3), 0))
		}
	}
	if msg, warn := a.readiness(st); msg != "" {
		if st.chars == 0 && !warn {
			return // the empty script's placeholder and chips say it
		}
		color := tok(t).Text2
		if warn {
			color = style.Palette.Warning
		}
		row := ui.Row().Key("readiness").Style(style.Gap(px(t, sp2)), style.Align(style.Center))
		pad(row)
		row.Children(func() {
			ui.Text(msg).Style(style.FontSize(px(t, fsCaption)), style.TextColor(color), style.Grow(1), style.MinWidth(0), style.MaxLines(3), style.Ellipsis("…"))
			e := a.preset()
			if m := a.model(e); e.ID != "custom" && m.known && m.local.State != hub.Downloaded && !m.downloading && a.needDownload == nil {
				secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Download")).Label(i18n.T("Download")).Tooltip(e.Repo).Style(style.NoShrink(true)).OnClick(func() {
					defer a.bump()
					a.download(e)
				})
			}
		})
		return
	}
	_, seconds := a.statsText(st)
	if rtf := typicalRTF(a.preset().Family); seconds/rtf > 90 {
		txt := ui.Text(i18n.T("A long render: about %s of audio may take %s or more. It plays from the first chunk while the rest renders.",
			formatDuration(seconds), formatDuration(seconds/rtf))).Key("slow").
			Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2), style.MaxLines(3), style.Ellipsis("…"))
		pad(txt)
	}
}

// readiness says what keeps Generate from working, or "" when nothing
// does; warn is true for a problem (not just the engine starting).
func (a *app) readiness(st scriptStats) (msg string, warn bool) {
	p := a.preset()
	switch {
	case needsMLXEngine(p) && a.engState == engineStarting:
		return i18n.T("The engine is starting…"), false
	case needsMLXEngine(p) && a.engState == engineFailed:
		return i18n.T("The engine is not running. Restart it on the Engine page."), true
	case p.Repo == "":
		return i18n.T("Type the Hugging Face repo of the model to use."), true
	case st.chars == 0:
		return i18n.T("Type, paste or import a script."), false
	case st.chunks == 0:
		return i18n.T("The script has nothing to say: only markup."), true
	}
	if m := a.model(p); p.ID != "custom" && m.known && m.local.State != hub.Downloaded && a.needDownload == nil {
		return i18n.T("%s is not downloaded yet.", modelRef(p)), true
	}
	if a.studioMissingReference() {
		return studioNeedsReferenceText(p), true
	}
	if a.studioDefaultVoice() {
		return i18n.T("No reference clip: the model speaks in its default voice."), false
	}
	return "", false
}

// studioNeedsReferenceText says what the Studio needs before model e
// (which only clones voices) can generate.
func studioNeedsReferenceText(e catalog.Entry) string {
	return i18n.T("%s only clones voices: under Voice in Settings, pick a saved voice or a clip to clone.", modelRef(e))
}

// generateBar is the script's foot: the stats on the left (and, while
// the panel is hidden, the model and voice that will speak), Generate on
// the right.
func (a *app) generateBar(st scriptStats, panelShown bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("generate-bar").Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.BorderColor(k.Line), style.BorderWidth(1, 0, 0, 0), style.Padding(px(t, sp3), 0, 0), style.NoShrink(true)).
		Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2)), style.Align(style.Start)).Children(func() {
				ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
					text, _ := a.statsText(st)
					ui.Text(text).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					if len(st.diags) > 0 {
						a.markupNotes(st)
					}
				})
				if !panelShown {
					a.studioSummary()
				}
			})
			if a.job != nil {
				uiButton(i18n.T("Cancel")).Key("cancel").OnClick(func() {
					defer a.bump()
					a.cancel()
				})
			}
			label := i18n.T("Generate")
			if a.job != nil && a.job.kind == "synthesize" {
				label = i18n.T("Generating…")
			}
			tip := i18n.T("Generate speech (⌘↩)")
			if a.studioMissingReference() {
				tip = studioNeedsReferenceText(a.preset())
			}
			primaryButton(label).
				Disabled(!a.canGenerate()).
				Tooltip(tip).
				OnClick(func() {
					defer a.bump()
					a.generate()
				})
		})
}

// jobProblem shows why the last job failed or did not start, with a
// Download button when the model is missing.
func (a *app) jobProblem() {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Key("job-problem").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		ui.Icon(icons.DangerCircle.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(style.Palette.Danger), style.NoShrink(true))
		scrollView(a, "job-error-scroll").Style(style.Grow(1), style.MinWidth(0), style.MaxHeight(px(t, 96))).Children(func() {
			ui.Text(a.jobError).Style(style.TextColor(style.Palette.Danger), style.FontSize(px(t, fsCaption)), style.MinWidth(0)).Selectable()
		})
		e := a.needDownload
		downloading := e != nil && a.model(*e).downloading
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			switch {
			case e == nil:
				a.reportLink(failure{key: "studio", title: i18n.T("The take failed"), code: codeSpeech, kind: kindSpeech,
					where: "Text to speech › Generate", message: a.jobError})
			case downloading:
				m := a.model(*e)
				// Live (live.go): the percent follows the download.
				ui.Text(func() string {
					a.liveTick()
					if m.progress.TotalBytes > 0 {
						return i18n.T("Downloading %s · %d%%", modelRef(*e), int(100*m.progress.Bytes/m.progress.TotalBytes))
					}
					return i18n.T("Downloading %s", modelRef(*e))
				}).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2))
				uiButton(i18n.T("Cancel")).Key("dl-cancel").OnClick(func() {
					defer a.bump()
					a.cancelDownload(*e)
				})
			default:
				secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Download")).Label(i18n.T("Download")).Tooltip(e.Repo).OnClick(func() {
					defer a.bump()
					a.download(*e)
				})
			}
			if !downloading {
				iconButton(icons.Close, i18n.T("Dismiss")).Key("job-error-dismiss").Tooltip(i18n.T("Dismiss")).OnClick(func() {
					defer a.bump()
					a.jobError, a.needDownload = "", nil
				})
			}
		})
	})
}

func (a *app) jobStatus() {
	c := ui.Current()
	t := curTheme(c)
	j := a.job
	a.afterSecond(j.started) // the elapsed time
	// The bar, the status and the times are live (live.go): the job's
	// progress and its clock make them again, not the Studio.
	cur := func() *job {
		a.liveTick()
		if a.job != nil {
			return a.job
		}
		return j
	}
	ui.Column().Style(style.Gap(px(t, 6))).Children(func() {
		ui.ProgressBar(func() float64 { return cur().fraction }).Label(func() string { return cur().status })
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			ui.Text(func() string {
				j := cur()
				status := j.status
				if j.kind == "synthesize" && a.renderTake == j.takeID && a.renderChunks > 1 && a.renderChunk > 0 && !j.cancelling {
					status += " · " + i18n.T("chunk %d of %d", a.renderChunk, a.renderChunks)
					if a.renderCached > 0 {
						status += " · " + i18n.N(a.renderCached, "%d from the cache", "%d from the cache", a.renderCached)
					}
				}
				return status
			}).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
			ui.Text(func() string {
				j := cur()
				info := i18n.T("%.0f s", a.since(j.started).Seconds())
				if j.audioSeconds > 0 {
					info = i18n.T("%.1f s of audio · ", j.audioSeconds) + info
				}
				return info
			}).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2), style.SingleLine(true))
			if a.previewAvailable() {
				label, ic := i18n.T("Play preview"), icons.Play
				if a.pl.Playing(a.previewID) {
					label, ic = i18n.T("Pause preview"), icons.Pause
				}
				iconButton(ic, label).Tooltip(i18n.T("Listen to what is rendered so far")).OnClick(func() {
					defer a.bump()
					switch {
					case a.pl.Playing(a.previewID):
						a.pl.Stop()
					default:
						a.playPreview()
					}
				})
			}
		})
	})
}

// markupNotes is what the markup checks found, as a short warning whose
// tooltip lists the notes; a click shows them as a toast.
func (a *app) markupNotes(st scriptStats) {
	c := ui.Current()
	t := curTheme(c)
	var msgs []string
	for _, d := range st.diags {
		msgs = append(msgs, diagText(d))
	}
	n := len(msgs)
	label := i18n.N(n, "%d note about the markup", "%d notes about the markup", n)
	b := ghostBase().Style(style.Padding(px(t, 2), px(t, 6)), style.Gap(px(t, sp1)), style.MinWidth(0), style.Shrink(1)).Label(label).Tooltip(strings.Join(msgs, "\n"))
	b.Children(func() {
		ui.Icon(icons.DangerTriangle.Linear).Style(style.Width(px(t, 13)), style.Height(px(t, 13)), style.TextColor(style.Palette.Warning))
		ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(style.Palette.Warning), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
	})
	b.OnClick(func() {
		defer a.bump()
		a.toast(label + ": " + strings.Join(msgs, " · "))
	})
}
