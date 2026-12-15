package main

// Adapted from VoxtNew's shell_logs_select.go (commit 21fe7ed7),
// Copyright 2026 ActNow and the SGLang-Omni Team, Apache License 2.0
// (see NOTICE).
//
// The logs view's lines, chosen as in Finder (actnowkit's listsel, the
// ActNow family's log-selection spec): a click copies its line, Shift-
// click selects from that line, ⌘-click adds or takes out one, dragging
// selects the lines it passes, ⌘A every line shown and Esc none. Copying
// clears the selection. The context menu (right-click, Control-click)
// copies the line, the selection or every line shown.
//
// The rows' list takes the pointer (HandleInput) and keeps its events for
// the next build, which reads where the rows were as the user acted
// (Bounds: the frame on screen) once it has built them. The list shows the
// newest line first (shell_logs_order.go); copies are in the log's order,
// the oldest first.

import (
	"cmp"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/logs"
	"github.com/hehehai/actnowkit/listsel"
)

// logSelection is the logs view's selection, with the app's state.
type logSelection struct {
	m listsel.Model[uint64] // by core.LogEntry.Seq
	// events are the rows column's pointer events since the last build,
	// in its box's coordinates.
	events []logPointer
	// spans are where the rows were in the list's box (the rows it
	// built, top to bottom), as built last, and origin where the list was
	// in the window.
	spans  []logSpan
	origin ui.Rect
	listEl ui.Element
	rowEls []logRowEl
	rev    *ui.Signal[int]
	// views are the page's and the panel's lists (shell_logs_order.go).
	views [2]logListView
	// drag is where the pointer was in the list's box, and the box's
	// height, while a drag selects: for logsAutoScroll in the next build.
	drag       struct{ y, h float32 }
	autoScroll bool
	focused    bool
}

func (s *logSelection) sig() *ui.Signal[int] {
	if s.rev == nil {
		s.rev = ui.NewSignal(0)
	}
	return s.rev
}

func (s *logSelection) notify() {
	sig := s.sig()
	sig.Set(sig.Peek() + 1)
}

type logRowEl struct {
	seq uint64
	el  ui.Element
}

func (s *logSelection) snapshotSpans() {
	origin := s.listEl.Bounds()
	if origin.W == 0 && origin.H == 0 {
		return
	}
	s.origin = origin
	s.spans = s.spans[:0]
	for _, r := range s.rowEls {
		if b := r.el.Bounds(); b.H > 0 {
			s.spans = append(s.spans, logSpan{seq: r.seq, top: b.Y - origin.Y, bottom: b.Y + b.H - origin.Y})
		}
	}
	slices.SortFunc(s.spans, func(a, b logSpan) int {
		return cmp.Compare(a.top, b.top)
	})
}

type logPointer struct {
	kind ui.PointerEventKind
	x, y float32
	mods ui.Modifiers
}

type logSpan struct {
	seq         uint64
	top, bottom float32
}

// logSeqs are the keys of lines, in their order.
func logSeqs(lines []core.LogEntry) []uint64 {
	out := make([]uint64, len(lines))
	for i, e := range lines {
		out[i] = e.Seq
	}
	return out
}

func (a *app) logsPointer(c *ui.Context, o *logListView, lines []core.LogEntry) func(ui.PointerEvent) {
	return func(ev ui.PointerEvent) {
		s := &a.logSel
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			s.listEl.Focus()
		case ui.PointerRelease, ui.PointerCancel:
			if ev.Button != 0 {
				return
			}
		case ui.PointerMove:
			if ev.Button != 0 {
				return
			}
			s.drag.y = ev.Y
			if n := len(s.events); n > 0 && s.events[n-1].kind == ui.PointerMove {
				s.events[n-1].x, s.events[n-1].y = ev.X, ev.Y
				a.logsResolveNow(c, lines)
				a.logsMaybeAutoScroll(c, o, lines)
				return
			}
		default:
			return
		}
		s.events = append(s.events, logPointer{kind: ev.Kind, x: ev.X, y: ev.Y, mods: ev.Mods})
		a.logsResolveNow(c, lines)
		if ev.Kind == ui.PointerMove {
			a.logsMaybeAutoScroll(c, o, lines)
		}
	}
}

func (a *app) logsMaybeAutoScroll(c *ui.Context, o *logListView, lines []core.LogEntry) {
	s := &a.logSel
	if s.autoScroll || !s.m.Dragging() {
		return
	}
	st := o.scrollState()
	var tick func()
	tick = func() {
		if !s.m.Dragging() || a.uiCtx != c {
			s.autoScroll = false
			return
		}
		if !logsAutoScroll(c.Theme(), s.drag.y, s.drag.h, st) {
			s.autoScroll = false
			return
		}
		a.logsResolveNow(c, lines)
		c.After(16*time.Millisecond, tick)
	}
	if logsAutoScroll(c.Theme(), s.drag.y, s.drag.h, st) {
		s.autoScroll = true
		a.logsResolveNow(c, lines)
		c.After(16*time.Millisecond, tick)
	}
}

func entrySeq(e core.LogEntry) uint64 { return e.Seq }

func (a *app) logsResolveNow(c *ui.Context, lines []core.LogEntry) bool {
	s := &a.logSel
	s.snapshotSpans()
	if len(s.events) == 0 && !s.m.Pressed() {
		return false
	}
	order := logSeqs(lines)
	changed := false
	for _, ev := range s.events {
		switch ev.kind {
		case ui.PointerPress:
			seq, ok := s.hit(ev.y, false)
			if !ok {
				changed = changed || !s.m.Empty()
				s.m.Clear()
				continue
			}
			var mods listsel.Mods
			if ev.mods&ui.Shift != 0 {
				mods |= listsel.Extend
			}
			if ev.mods&ui.Cmd != 0 {
				mods |= listsel.Toggle
			}
			s.m.Press(seq, ev.x, ev.y, mods)
			s.drag.y, s.drag.h = ev.y, s.origin.H
			changed = true
		case ui.PointerMove:
			seq, ok := s.hit(ev.y, true)
			changed = s.m.Move(ev.x, ev.y, seq, ok, order) || changed
			s.drag.y, s.drag.h = ev.y, s.origin.H
		case ui.PointerRelease, ui.PointerCancel:
			if !s.m.Pressed() {
				continue
			}
			seq, ok := s.hit(ev.y, true)
			s.m.Move(ev.x, ev.y, seq, ok, order)
			in, k := s.m.Release(order)
			changed = true
			if in == listsel.CopyRow {
				for _, e := range lines {
					if e.Seq == k {
						a.copyLogLines(c, []core.LogEntry{e})
					}
				}
			}
		}
	}
	s.events = s.events[:0]
	if s.m.Dragging() {
		seq, ok := s.hit(s.drag.y, true)
		changed = s.m.Move(0, s.drag.y, seq, ok, order) || changed
		s.drag.h = s.origin.H
	}
	if changed {
		s.notify()
	}
	return changed
}

func (a *app) logsResolve(col ui.Element, lines []core.LogEntry) bool {
	s := &a.logSel
	if !s.m.Dragging() {
		return false
	}
	s.snapshotSpans()
	order := logSeqs(lines)
	seq, ok := s.hit(s.drag.y, true)
	changed := s.m.Move(0, s.drag.y, seq, ok, order)
	s.drag.h = s.origin.H
	return changed
}

// hit returns the row at y in the column (a row takes the gap above it).
// Above the first row and under the last, clamp gives those (a drag's
// rows); else there is none.
func (s *logSelection) hit(y float32, clamp bool) (uint64, bool) {
	n := len(s.spans)
	if n == 0 {
		return 0, false
	}
	if y < s.spans[0].top {
		return s.spans[0].seq, clamp
	}
	for _, sp := range s.spans {
		if y < sp.bottom {
			return sp.seq, true
		}
	}
	return s.spans[n-1].seq, clamp
}

// logsAutoScroll scrolls the list (its ScrollState st) while a drag holds
// the pointer within 24 DIPs of its top or bottom edge (or past them),
// faster farther on: y is the pointer in the list's box and h the box's
// height, as the last frame had them (s.drag). It runs before the list is
// built, which takes the offset; it reports whether the pointer is at an
// edge, for frames to keep coming while it is.
func logsAutoScroll(t *ui.Theme, y, h float32, st *ui.ScrollState) bool {
	if h <= 0 {
		return false
	}
	edge := px(t, 24)
	var dy float32
	switch {
	case y < edge:
		dy = y - edge
	case y > h-edge:
		dy = y - (h - edge)
	default:
		return false
	}
	step := min(max(abs32(dy)/3, 2), 24)
	if dy < 0 {
		step = -step
	}
	st.ScrollTo(0, min(max(st.Y()+step, 0), st.MaxY()))
	return true
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (a *app) copyLogLines(c *ui.Context, lines []core.LogEntry) {
	if len(lines) == 0 {
		return
	}
	lines = slices.SortedFunc(slices.Values(lines), func(x, y core.LogEntry) int { return cmp.Compare(x.Seq, y.Seq) })
	c.WriteClipboard(listsel.Text(lines, logs.Format))
	a.toast(i18n.N(len(lines), "Copied %d line", "Copied %d lines", len(lines)))
	a.logSel.m.Clear()
	a.logSel.notify()
}

func (a *app) logsKeys(col ui.Element, lines []core.LogEntry) {
	c := ui.Current()
	s := &a.logSel
	col.TextClient(fnCommander{fn: func(name string) bool {
		switch name {
		case "selectAll":
			if len(lines) > 0 {
				s.m.SelectAll(logSeqs(lines))
				s.notify()
				return true
			}
		case "copy":
			if !s.m.Empty() {
				a.copyLogLines(c, listsel.Items(&s.m, lines, entrySeq))
				return true
			}
		}
		return false
	}}).OnShortcut(ui.Cmd, ui.KeyA, func() {
		if len(lines) > 0 {
			s.m.SelectAll(logSeqs(lines))
			s.notify()
		}
	}).OnShortcut(ui.Cmd, ui.KeyC, func() {
		if !s.m.Empty() {
			a.copyLogLines(c, listsel.Items(&s.m, lines, entrySeq))
		}
	}).OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key == ui.KeyEscape && ev.Mods == 0 && (s.m.Pressed() || !s.m.Empty()) {
			if !s.m.Cancel() {
				s.m.Clear()
			}
			s.events = s.events[:0]
			s.notify()
			return true
		}
		return false
	})
}

func (a *app) logRowMenu(row ui.Element, e core.LogEntry, lines []core.LogEntry) {
	c := ui.Current()
	row.ContextMenu(func(m *ui.Menu) {
		styleMenu(m)
		s := &a.logSel
		m.Item(i18n.T("Copy this line")).OnClick(func() {
			a.copyLogLines(c, []core.LogEntry{e})
		})
		if n := s.m.Count(); n > 0 {
			m.Item(i18n.N(n, "Copy %d selected line", "Copy %d selected lines", n)).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
				a.copyLogLines(c, listsel.Items(&s.m, lines, entrySeq))
			})
		}
		m.Item(i18n.T("Copy all lines shown")).OnClick(func() {
			a.copyLogLines(c, lines)
		})
	})
}
