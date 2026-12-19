package main

// The Dub page's player bar and timeline lane; split from dub_view.go.

import (
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// dubPlayerBar: the video when shown, then the transport row
// (dub_transport.go).
func (a *app) dubPlayerBar(tl *tlModel) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	p := a.dub
	if p.Source.HasVideo && a.dubVideo.show {
		a.dubEnsureVideo() // again when the file changed (its preview copy came)
		if a.dubVideo.wv != nil && a.dubVideo.project == p.ID {
			ui.WebView(a.dubVideo.wv).Style(style.Height(px(t, 220)), style.Radius(px(t, radiusControl)))
		} else {
			ui.Column().Key("dub-video-off").Style(style.Height(px(t, 120)), style.Align(style.Center), style.Justify(style.Center), style.Radius(px(t, radiusControl)), style.Background(k.Subtle)).Children(func() {
				caption(i18n.T("The video preview shows in the app window."))
			})
		}
	}
	a.dubPlayControls(tl)
}

// dubTLModel is what the open project's timeline shows.
func (a *app) dubTLModel() tlModel {
	p := a.dub
	m := tlModel{
		Duration:     p.Source.Duration,
		Peaks:        a.dubPeaks,
		Onsets:       p.Media.Onsets,
		Playhead:     a.dubPosition(),
		Playing:      a.dubPlaying(),
		LivePlayhead: func() (float64, bool) { return a.dubPosition(), a.dubPlaying() },
	}
	over := map[string]bool{}
	for _, id := range p.Overlaps() {
		over[id] = true
		if i := p.Index(id); i+1 < len(p.Segments) {
			over[p.Segments[i+1].ID] = true
		}
	}
	for i, s := range p.Segments {
		flag := false
		for _, b := range a.dubBadges(s) {
			if b[1] == "warning" || b[1] == "danger" {
				flag = true
			}
		}
		m.Blocks = append(m.Blocks, tlBlock{ID: s.ID, Start: s.Start, End: s.End, Label: strconv.Itoa(i + 1), Overlap: over[s.ID], Muted: s.Volume == 0, Flag: flag})
	}
	return m
}

// dubTimeline is the timeline lane of the open project.
func (a *app) dubTimeline(m tlModel) {
	c := ui.Current()
	over := 0
	for _, b := range m.Blocks {
		if b.Overlap {
			over++
		}
	}
	if a.dubCur != "" {
		a.dubTL.sel = a.dubCur
	}
	locked := a.dubLocked()
	timelineLane("dub-tl", &a.dubTL, m, tlEvents{
		Seek:    a.dubSeek,
		Select:  func(id string) { a.dubCur = id; a.dubScrollTo(id) },
		Command: a.dubCommand,
		Change: func(id string, start, end float64, clamp bool) {
			if !locked {
				a.dubSetTiming(id, start, end, clamp)
			}
		},
		Nudge: func(id, edge string, delta float64) {
			if !locked {
				a.dubNudge(id, edge, delta)
			}
		},
		Delete: func(id string) {
			if !locked {
				a.dubDelete(id)
			}
		},
		Play: a.dubPlayRange,
		Key:  a.dubTransportKeys,
	})
	if over > 0 {
		t := curTheme(c)
		ui.Row().Key("dub-overlap").Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
			iconMark(icons.DangerCircle, style.Palette.Danger, "")
			caption(i18n.T("Some lines overlap the next: both play at once.")).Style(style.TextColor(style.Palette.Danger))
		})
	}
}

// dubScrollTo shows a line in the list.
func (a *app) dubScrollTo(id string) {
	if i := a.dub.Index(id); i >= 0 && a.dubListEl != nil {
		a.dubListEl.ScrollTo(i, style.Center)
	}
}
