package main

// The Dub editor's transport row (thread #134, user 11-01: the footer
// went; its step action and the timeline's zoom came up here): play,
// Original | Dub, the time; then back to the start, −5 s / +5 s, the
// timeline's zoom, the video's switch, and the step's action — the
// page's one primary button. As the workspace narrows, the skips and the
// zoom go into a ⋯ menu (dubTransportLevel). Before the transcript there is no row of the
// editor's: the step's action is then the header's primary
// (dubHeadPrimary).

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// dubSkip is the transport's skip back and forward, seconds.
const dubSkip = 5

// The transport row's levels, by the workspace's width: everything in
// it; A/B a menu, the skips and Fit in ⋯, the video an icon and the clock
// the time alone (with a side panel at 1100); and the zoom in ⋯ too.
const (
	tpFull = iota
	tpMid
	tpNarrow
)

// dubTransportLevel is the transport row's level now.
func (a *app) dubTransportLevel(t *ui.Theme) int {
	switch {
	case a.dubNarrow:
		return tpNarrow
	case a.dubWorkW < px(t, 840):
		return tpMid
	}
	return tpFull
}

// dubPlayControls: play, A/B (once there are dubs), the time; with tl
// (the editor's timeline, nil before the transcript: the source's centre
// shows the video always) the timeline's tools, the video's switch and
// the step's action.
func (a *app) dubPlayControls(tl *tlModel) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	p := a.dub
	pl := &a.dubPlayer
	level := a.dubTransportLevel(t)
	if tl == nil && !a.dubNarrow {
		level = tpFull
	}
	posSig := a.dubPosSig()
	ui.Row().Key("dub-player").Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		playButtonReactive(func() bool {
			_ = posSig.Get()
			return a.dubPlaying()
		}, false, 32).Key("dub-play").Label(i18n.T("Play or pause")).Tooltip(i18n.T("Play or pause (Space)")).
			Disabled(pl.loading || p.Media.Audio == "").OnClick(func() {
			a.dubTogglePlay()
		})
		tracks := []string{dubOrig}
		names := []string{i18n.T("Original")}
		for _, l := range p.Targets {
			if len(p.Track(l).Lines) > 0 {
				tracks = append(tracks, l)
				names = append(names, i18n.T("Dub · %s", dubLangName(l)))
			}
		}
		if len(tracks) > 1 {
			i := max(slices.Index(tracks, pl.track), 0)
			if level != tpFull {
				cur := names[i]
				uiSelect(localPtr(&cur), names).Key("dub-ab-select").Label(i18n.T("Track")).Style(style.Shrink(1), style.MinWidth(px(t, 72))).OnChange(func() {
					a.pullPtr(&cur)
					defer a.bump()
					a.dubSwitchTrack(tracks[slices.Index(names, cur)])
				})
			} else {
				selSig := ui.NewSignal(i)
				segmentedStyle(selSig, names...).Key("dub-ab").Label(i18n.T("Track")).Style(style.NoShrink(true)).OnChange(func() {
					if v := selSig.Peek(); v >= 0 && v < len(tracks) {
						a.dubSwitchTrack(tracks[v])
						a.bump()
					}
				})
			}
		}
		dur := p.Source.Duration
		fullClock := func() string {
			_ = posSig.Get()
			return tlClock(a.dubPosition()) + " / " + tlClock(dur)
		}
		shownClock := fullClock
		if level != tpFull {
			shownClock = func() string {
				_ = posSig.Get()
				return tlClock(a.dubPosition())
			}
		}
		ui.Text(shownClock).Key("dub-clock").Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.SingleLine(true), style.NoShrink(true)).Tooltip(fullClock)
		ui.Spacer()
		if tl == nil {
			return
		}
		if tl.Duration > 0 {
			a.dubTransportTools(*tl, level)
		}
		if p.Source.HasVideo {
			showSig := usePtr(a, &a.dubVideo.show)
			if level == tpFull {
				uiToggle(showSig, i18n.T("Video")).Key("dub-video").Style(style.NoShrink(true)).OnChange(func() {
					if a.dubVideo.show {
						a.dubEnsureVideo()
					}
					a.bump()
				})
			} else {
				iconToggle(dubIcon, a.dubVideo.show, i18n.T("Video")).Key("dub-video").OnClick(func() {
					a.dubVideo.show = !a.dubVideo.show
					if a.dubVideo.show {
						a.dubEnsureVideo()
					}
					a.bump()
				})
			}
		}
		a.dubPrimary()
	})
}

// dubTransportTools: back to the start, −5 s / +5 s, a hairline, and the
// timeline's zoom, as level leaves room; the rest in a ⋯ menu.
func (a *app) dubTransportTools(m tlModel, level int) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	s := &a.dubTL
	d := m.Duration
	seek := func(sec float64) {
		sec = min(max(sec, 0), d)
		a.dubSeek(sec)
		s.showTime(sec, d)
	}
	ui.Row().Key("dub-transport").Style(style.Gap(px(t, 2)), style.Align(style.Center), style.NoShrink(true)).KeepFocus().Children(func() {
		iconButton(icons.SkipPrevious, i18n.T("Back to the start")).Tooltip(i18n.T("Back to the start (Home)")).OnClick(func() {
			defer a.bump()
			seek(0)
		})
		if level == tpFull {
			skipButton("tp-back", "−5s", i18n.T("Back %d s", dubSkip), i18n.T("Back %d s (J)", dubSkip)).OnClick(func() {
				defer a.bump()
				seek(a.dubPosition() - dubSkip)
			})
			skipButton("tp-fwd", "+5s", i18n.T("Forward %d s", dubSkip), i18n.T("Forward %d s (L)", dubSkip)).OnClick(func() {
				defer a.bump()
				seek(a.dubPosition() + dubSkip)
			})
			ui.Box().Style(style.Width(1), style.Height(px(t, 16)), style.Background(k.Line), style.Margin(0, px(t, 4)), style.NoShrink(true))
			timelineZoomTools(s, m, true)
			return
		}
		if level == tpMid {
			timelineZoomTools(s, m, false)
		}
		moreMenu(i18n.T("Timeline tools"), func(mn *ui.Menu) {
			mn.Item(i18n.T("Back %d s (J)", dubSkip)).OnClick(func() {
				defer a.bump()
				seek(a.dubPosition() - dubSkip)
			})
			mn.Item(i18n.T("Forward %d s (L)", dubSkip)).OnClick(func() {
				defer a.bump()
				seek(a.dubPosition() + dubSkip)
			})
			mn.Separator()
			timelineZoomMenu(mn, s, m, level == tpNarrow)
		})
	})
}

// skipButton is a small ghost button with a short text ("−5s").
func skipButton(key, text, label, tip string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	b := ghostBase().Style(style.Height(iconSide(t)), style.Padding(0, px(t, 5)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Label(label).Tooltip(tip)
	b.Children(func() {
		col := tok(t).Text2
		ui.Text(text).Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(col), style.SingleLine(true))
	})
	return b
}

// dubTransportKeys are the transport's keys while the editor has the
// keyboard and no text field does: Space plays or pauses, Home goes
// back to the start, J and L skip 5 s back and forward (as video
// editors' J/K/L).
func (a *app) dubTransportKeys(e ui.KeyEvent) bool {
	p := a.dub
	if e.Mods&(ui.Cmd|ui.Ctrl|ui.Alt) != 0 || p == nil || p.Source.Duration <= 0 {
		return false
	}
	d := p.Source.Duration
	at := -1.0
	switch e.Key {
	case ui.KeySpace:
		if p.Media.Audio != "" && !a.dubPlayer.loading {
			a.dubTogglePlay()
		}
		return true
	case ui.KeyHome:
		at = 0
	case ui.KeyJ:
		at = a.dubPosition() - dubSkip
	case ui.KeyL:
		at = a.dubPosition() + dubSkip
	default:
		return false
	}
	at = min(max(at, 0), d)
	a.dubSeek(at)
	a.dubTL.showTime(at, d)
	return true
}

// dubPrimary is the step's action, the page's one primary button:
// Export on the Export step, else the pipeline's next step (Transcribe
// or Dub it, Translate, Generate or Regenerate the changed lines); none
// once every line is up to date (the header's status says so). While a
// step runs it stays, disabled, so the row keeps its place.
func (a *app) dubPrimary() {
	p := a.dub
	busy := a.dubBusy() || a.dubProbing()
	var b ui.Element
	if a.dubStep == dubStepExport && len(p.Segments) > 0 {
		ex := &a.dubExport
		blocked, ready := a.dubExportBlocked(ex.format), a.dubExportReady()
		b = primaryIconButton(icons.Export, i18n.T("Export")).Label(i18n.T("Export")).Disabled(blocked != "" || ready != "" || ex.job != "")
		if why := firstOf(blocked, ready); why != "" {
			b.Tooltip(why)
		}
		b.Style(style.Shrink(0)).OnClick(func() {
			defer a.bump()
			a.dubDoExport()
		})
		return
	}
	switch {
	case len(p.Segments) == 0:
		b = primaryButton(a.dubStartLabel()).Disabled(busy || p.Source.Path == "" && p.Source.URL == "")
		b.OnClick(func() {
			defer a.bump()
			a.dubStart()
		})
	case !p.AllTranslated():
		b = primaryButton(dubTranslateLabel(p)).Disabled(busy)
		b.OnClick(func() {
			defer a.bump()
			a.dubTranslate(false)
		})
	default:
		n := a.dubStaleCount(a.dubLang)
		label := i18n.N(len(p.Targets), "Generate dub", "Generate %d dubs", len(p.Targets))
		if p.TracksReady() {
			if n == 0 && !busy {
				return
			}
			label = i18n.N(n, "Regenerate %d changed", "Regenerate %d changed", n)
		}
		b = primaryButton(label).Disabled(busy)
		if note := a.dubDialogueCount(); note != "" {
			b.Tooltip(note) // the lines a conversation records together
		}
		b.OnClick(func() {
			defer a.bump()
			a.dubGenerate()
		})
	}
	b.Style(style.Shrink(0))
}

// dubHeadPrimary puts the step's action in the header while the editor
// has no transport row (no transcript yet): the page's one primary.
func (a *app) dubHeadPrimary() func(bool) {
	if a.dub == nil || len(a.dub.Segments) > 0 {
		return nil
	}
	return func(bool) { a.dubPrimary() }
}
