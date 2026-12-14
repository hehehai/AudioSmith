package main

// Adapted from VoxtNew's shell_logs_order.go (commit 4966998c),
// Copyright 2026 ActNow and the SGLang-Omni Team, Apache License 2.0
// (see NOTICE).
//
// The logs' order (the family's log-selection spec, "Order"): the newest
// line first, at the top, so that the view opens on what just happened.
// A list showing its top follows the lines that come: they appear there.
// A list the user scrolled down, reading older lines, keeps them where
// they are as lines come above (ListState keeps its place by the line at
// its top, keyed by Seq), and a pill over its top says how many came since
// it last showed its top; a click goes back there.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// logView is which list: the Logs page's or the panel's, each with its own
// place.
type logView int

const (
	logPage logView = iota
	logPanel
)

func viewOf(panel bool) logView {
	if panel {
		return logPanel
	}
	return logPage
}

type logListView struct {
	scroll  *ui.ScrollState
	seen    uint64
	lastTop uint64
	rowH    float32
}

func (o *logListView) scrollState() *ui.ScrollState {
	if o.scroll == nil {
		o.scroll = ui.NewScrollState()
	}
	return o.scroll
}

const logAtTop = 1

// measureRowH finds the rendered row step from the first visible row element.
func measureRowH(rows []logRowEl) float32 {
	for i := range rows {
		b := rows[i].el.Bounds()
		if b.H <= 0 {
			continue
		}
		if i+1 < len(rows) {
			if next := rows[i+1].el.Bounds(); next.H > 0 && next.Y > b.Y {
				return next.Y - b.Y
			}
		}
		return b.H
	}
	return 0
}

func (a *app) logsFollow(o *logListView, lines []core.LogEntry) {
	st := o.scrollState()
	if len(lines) == 0 {
		return
	}
	if h := measureRowH(a.logSel.rowEls); h > 0 {
		o.rowH = h
	}
	newest := lines[0].Seq
	if st.Y() <= logAtTop {
		if newest > o.seen {
			st.ScrollTo(0, 0)
			o.seen = newest
		}
		o.lastTop = newest
		return
	}
	if o.lastTop > 0 && newest > o.lastTop {
		added := 0
		for _, e := range lines {
			if e.Seq <= o.lastTop {
				break
			}
			added++
		}
		if added > 0 {
			rh := o.rowH
			if rh <= 0 {
				rh = 16
			}
			st.ScrollTo(0, st.Y()+float32(added)*rh)
		}
	}
	o.lastTop = newest
}

// newLines is how many lines came since the list last showed its top.
func newLines(o *logListView, lines []core.LogEntry) int {
	n := 0
	for _, e := range lines {
		if e.Seq <= o.seen {
			break
		}
		n++
	}
	return n
}

// newLinesPill shows, over the top of a list scrolled down, how many lines
// came since it showed its top; a click scrolls back up. Inside the
// list's area, after the list.
func (a *app) newLinesPill(o *logListView, lines []core.LogEntry) {
	c := ui.Current()
	st := o.scrollState()
	ui.Dynamic(func() {
		y := st.Y()
		if y <= logAtTop {
			if len(lines) > 0 && lines[0].Seq > o.seen {
				o.seen = lines[0].Seq
			}
			return
		}
		n := newLines(o, lines)
		if n == 0 {
			return
		}
		t := c.Theme()
		k := tok(t)
		label := i18n.N(n, "%d new line", "%d new lines", n)
		ui.Row().Style(s.Position(s.Absolute), s.Top(px(t, 8)), s.Left(0), s.Right(0), s.Justify(s.Center)).PassThrough(true).Children(func() {
			b := ui.ButtonBase().Key("logs-new-lines").Style(
				s.Padding(px(t, 4), px(t, 10)),
				s.Gap(px(t, 4)),
				s.Align(s.Center),
				s.Radius(px(t, 12)),
				s.Background(k.Ink),
				s.Hover(s.Background(k.InkHover)),
			).Label(label).Tooltip(i18n.T("Show the newest lines"))
			b.Children(func() {
				ui.Icon(icons.AltArrowUp.Linear()).Style(s.Width(px(t, 12)), s.Height(px(t, 12)), s.TextColor(k.OnInk))
				ui.Text(label).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.OnInk), s.SingleLine(true))
			})
			b.OnClick(func() {
				st.ScrollTo(0, 0)
				o.seen = lines[0].Seq
				a.bump()
			})
		})
	})
}
