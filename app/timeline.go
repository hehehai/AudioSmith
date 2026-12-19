package main

// The timeline lane (M4): a source's waveform (a peaks pyramid), speech
// onsets as ticks, a playhead, and blocks — a dub's lines — to select,
// move and resize by dragging, with snapping and keyboard editing.

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

const (
	tlMaxPxPerSec = 100
	tlMinMaxZoom  = 4
	tlNoWidthZoom = 16
	tlSnapPx      = 8
	tlEdgePx      = 5
	tlMinGrabPx   = 16
	tlResizePx    = 24
	tlLabelGap    = 14
	tlLabelCharPx = 6
	tlFollowPause = 4 * time.Second
)

// timelineState is a lane's view state.
type timelineState struct {
	zoom   float64
	offset float64
	sel    string
	edit   bool
	drag   *tlDrag
	pan    *tlPan
	panned time.Time
	width  float32
	ruler  float32
	unit   float32
	hoverX float32
	hoverY float32
	hover  bool
	ovW    float32
	focus  ui.Element
	bars   tlBars
	ovBars tlBars
	rev    *ui.Signal[int]
}

func (s *timelineState) sig() *ui.Signal[int] {
	if s.rev == nil {
		s.rev = ui.NewSignal(0)
	}
	return s.rev
}

func (s *timelineState) touch() {
	if s.rev != nil {
		s.rev.Set(s.rev.Peek() + 1)
	}
}

type tlDrag struct {
	id         string
	mode       int
	x0         float32
	grab       float64
	seeked     time.Time
	start, end float64
	curS, curE float64
	moved      bool
}

const (
	tlMove = iota
	tlStart
	tlEnd
	tlSeek
)

type tlPan struct {
	x0   float32
	off0 float64
	grab float64
}

type tlBlock struct {
	ID         string
	Start, End float64
	Label      string
	Overlap    bool
	Muted      bool
	Flag       bool
}

type tlModel struct {
	Duration     float64
	Blocks       []tlBlock
	Peaks        *dub.Peaks
	Onsets       []float64
	Playhead     float64
	Playing      bool
	LivePlayhead func() (float64, bool)
}

func (m tlModel) withLive() tlModel {
	if m.LivePlayhead != nil {
		m.Playhead, m.Playing = m.LivePlayhead()
	}
	return m
}

type tlEvents struct {
	Seek    func(t float64)
	Select  func(id string)
	Change  func(id string, start, end float64, clamp bool)
	Nudge   func(id, edge string, delta float64)
	Delete  func(id string)
	Play    func(id string)
	Command func(name string) bool
	Key     func(e ui.KeyEvent) bool
}

func (s *timelineState) maxZoom(d float64) float64 {
	if s.width <= 0 || d <= 0 {
		return tlNoWidthZoom
	}
	return max(d*tlMaxPxPerSec/float64(s.width), tlMinMaxZoom)
}

func (s *timelineState) span(d float64) float64 {
	return d / min(max(s.zoom, 1), s.maxZoom(d))
}

func (s *timelineState) clampOffset(d float64) {
	s.offset = min(max(s.offset, 0), max(d-s.span(d), 0))
}

func (s *timelineState) setZoom(z, at, d float64) {
	if d <= 0 || math.IsNaN(z) {
		return
	}
	old := s.span(d)
	frac := 0.5
	if old > 0 {
		frac = (at - s.offset) / old
	}
	s.zoom = min(max(z, 1), s.maxZoom(d))
	s.offset = at - frac*s.span(d)
	s.clampOffset(d)
	s.touch()
}

func (s *timelineState) zoomAt(factor float64, x float32, d float64) {
	if s.width <= 0 {
		return
	}
	s.setZoom(s.zoom*factor, s.offset+float64(x/s.width)*s.span(d), d)
}

func (s *timelineState) zoomKey(factor float64, m tlModel) {
	span := s.span(m.Duration)
	at := s.offset + span/2
	if m.Playhead >= s.offset && m.Playhead <= s.offset+span {
		at = m.Playhead
	}
	s.setZoom(s.zoom*factor, at, m.Duration)
}

func (s *timelineState) fit() {
	s.zoom, s.offset = 1, 0
	s.touch()
}

func (s *timelineState) panBy(dx float32, d float64) {
	if s.width <= 0 {
		return
	}
	s.offset += float64(dx/s.width) * s.span(d)
	s.clampOffset(d)
	s.touch()
}

func (s *timelineState) follow(m tlModel, now time.Time) {
	d := m.Duration
	if !m.Playing || s.zoom <= 1 || s.drag != nil || s.pan != nil || m.Playhead < 0 || now.Sub(s.panned) < tlFollowPause {
		return
	}
	span := s.span(d)
	if m.Playhead < s.offset || m.Playhead > s.offset+span*0.97 {
		s.offset = m.Playhead - span*0.03
		s.clampOffset(d)
	}
}

func tlZoomLabel(z float64) string {
	if z < 9.95 {
		return strconv.FormatFloat(math.Round(z*10)/10, 'f', -1, 64) + "×"
	}
	return strconv.Itoa(int(math.Round(z))) + "×"
}

func tlLabels(x, w, room []float32) []bool {
	show := make([]bool, len(x))
	end := float32(math.Inf(-1))
	for i := range x {
		if w[i] <= 0 || room[i] < max(w[i]+6, 18) || x[i] < end+tlLabelGap {
			continue
		}
		show[i], end = true, x[i]+w[i]
	}
	return show
}

type tlBars struct {
	peaks    *dub.Peaks
	from, to float64
	v        []float32
}

func (b *tlBars) get(p *dub.Peaks, from, to float64, n int) []float32 {
	if b.peaks != p || b.from != from || b.to != to || len(b.v) != n {
		b.peaks, b.from, b.to, b.v = p, from, to, p.Bars(from, to, n)
	}
	return b.v
}

const (
	tlLaneH  = 76
	tlRulerH = 16
)

func timelineLane(key string, s *timelineState, m tlModel, ev tlEvents) {
	c := ui.Current()
	t := curTheme(c)
	d := m.Duration
	if d <= 0 {
		return
	}
	sig := s.sig()
	s.zoom = min(max(s.zoom, 1), s.maxZoom(d))
	s.clampOffset(d)
	s.follow(m, c.Now())
	s.unit, s.ruler = px(t, 1), px(t, tlRulerH)
	k := tok(t)

	ui.Show(func() bool {
		_ = sig.Get()
		return s.edit
	}, func() {
		ui.Row().Key(key + "-edit").Style(style.NoShrink(true)).Children(func() {
			tagChip(i18n.T("Precise editing: ←/→ nudge · ⇧ end · ⌥ move · S snap · Esc")).Style(style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
		})
	})
	ui.Show(func() bool {
		_ = sig.Get()
		return s.zoom > 1
	}, func() {
		timelineOverview(key+"-pan", s, m)
	})

	lane := ui.Box().Key(key).Style(
		style.Height(px(t, tlLaneH)),
		style.NoShrink(true),
		style.Radius(px(t, radiusControl)),
		style.Background(k.Subtle),
		style.BorderWidth(1),
		style.BorderColor(k.Line),
		style.Cursor(func() style.CursorShape {
			_ = sig.Get()
			return s.cursor(m.withLive())
		}),
	).Focusable().Ref(&s.focus).Label(i18n.T("Timeline"))
	lane.Draw(func(p *ui.Painter, r ui.Rect) {
		cur := m.withLive()
		s.follow(cur, c.Now())
		timelinePaint(p, r, k, s, cur)
	})
	ui.Effect(func() {
		_ = sig.Get()
		lane.Repaint()
	})
	lane.OnPointer(func(e ui.PointerEvent) {
		if timelinePointer(s, m.withLive(), ev, e, c.Now()) {
			s.touch()
		}
	}).OnPointerMove(func(x, y float32) {
		if timelineHoverMove(s, m.withLive(), x, y) {
			s.touch()
		}
	}).OnHover(func(in bool) {
		if !in && s.hover {
			s.hover = false
			s.touch()
		}
	}).OnScroll(func(e ui.ScrollEvent) bool {
		if timelineScroll(s, d, e, c.Now()) {
			s.touch()
			return true
		}
		return false
	}).OnPinch(func(e ui.Pinch) {
		s.zoomAt(min(max(float64(e.Scale), 0.5), 2), e.X, d)
		s.panned = c.Now()
		s.touch()
	}).OnKey(func(e ui.KeyEvent) bool {
		if timelineKey(s, m.withLive(), ev, e) || (ev.Key != nil && ev.Key(e)) {
			s.touch()
			return true
		}
		return false
	}).TextClient(fnCommander{fn: func(name string) bool {
		if ev.Command != nil && ev.Command(name) {
			s.touch()
			return true
		}
		return false
	}})
}

type fnCommander struct{ fn func(string) bool }

func (fnCommander) InsertText(string, bool, int, int)   {}
func (fnCommander) Compose(string, int, bool, int, int) {}
func (fnCommander) EndComposition()                     {}
func (fnCommander) TextInputState() ui.TextInputState   { return ui.TextInputState{} }
func (c fnCommander) Command(name string, run bool) bool {
	if !run {
		return name == "undo" || name == "redo"
	}
	return c.fn != nil && c.fn(name)
}

func timelineZoomTools(s *timelineState, m tlModel, fit bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	d := m.Duration
	sig := s.sig()
	iconButton(icons.MagnifierZoomOut, i18n.T("Zoom out")).Key("zoom-out").Disabled(func() bool {
		_ = sig.Get()
		return s.zoom <= 1
	}).OnClick(func() {
		s.zoomKey(0.5, m.withLive())
	})
	level := ui.Box().Key("zoom-level").Style(style.NoShrink(true), style.Padding(0, px(t, 2))).Label(i18n.T("Zoom")).
		Tooltip(func() string {
			_ = sig.Get()
			return tlRange(s, d) + "\n" + i18n.T("⌘+scroll or pinch to zoom · ⇧+scroll or swipe sideways to pan · double-click to fit (⌘0)")
		})
	level.Children(func() {
		ui.Text(func() string {
			_ = sig.Get()
			return tlZoomLabel(s.zoom)
		}).Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.SingleLine(true))
	})
	level.OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Clicks >= 2 {
			s.fit()
		}
	})
	iconButton(icons.MagnifierZoomIn, i18n.T("Zoom in")).Key("zoom-in").Disabled(func() bool {
		_ = sig.Get()
		return s.zoom >= s.maxZoom(d)
	}).OnClick(func() {
		s.zoomKey(2, m.withLive())
	})
	if fit {
		iconButton(icons.FullScreenSquare, i18n.T("Fit all")).Key("zoom-fit").Disabled(func() bool {
			_ = sig.Get()
			return s.zoom <= 1
		}).OnClick(func() {
			s.fit()
		})
	}
}

func timelineZoomMenu(mn *ui.Menu, s *timelineState, m tlModel, zoom bool) {
	if zoom {
		mn.Item(i18n.T("Zoom in")).Disabled(s.zoom >= s.maxZoom(m.Duration)).OnClick(func() {
			s.zoomKey(2, m)
		})
		mn.Item(i18n.T("Zoom out")).Disabled(s.zoom <= 1).OnClick(func() {
			s.zoomKey(0.5, m)
		})
	}
	mn.Item(i18n.T("Fit all")).Disabled(s.zoom <= 1).OnClick(func() {
		s.fit()
	})
}

func tlRange(s *timelineState, d float64) string {
	return tlClock(s.offset) + " – " + tlClock(min(s.offset+s.span(d), d)) + " / " + tlClock(d)
}

func (s *timelineState) showTime(sec, d float64) {
	span := s.span(d)
	if sec < s.offset || sec > s.offset+span {
		s.offset = sec - span*0.1
		s.clampOffset(d)
		s.touch()
	}
}

func timelineOverview(key string, s *timelineState, m tlModel) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	sig := s.sig()
	strip := ui.Box().Key(key).Style(
		style.Height(px(t, 18)),
		style.NoShrink(true),
		style.Radius(px(t, radiusTag)),
		style.Background(k.Subtle),
		style.BorderWidth(1),
		style.BorderColor(k.Line),
		style.Cursor(style.CursorGrab),
	).Focusable().Label(i18n.T("Scroll the timeline"))
	strip.Draw(func(p *ui.Painter, r ui.Rect) { overviewPaint(p, r, k, s, m.withLive()) })
	ui.Effect(func() {
		_ = sig.Get()
		strip.Repaint()
	})
	strip.OnPointer(func(e ui.PointerEvent) {
		if overviewPointer(s, m, e, c.Now()) {
			s.touch()
		}
	}).OnScroll(func(e ui.ScrollEvent) bool {
		if overviewScroll(s, m, e, c.Now()) {
			s.touch()
			return true
		}
		return false
	}).OnKey(func(e ui.KeyEvent) bool {
		if overviewKey(s, m, e, c.Now()) {
			s.touch()
			return true
		}
		return false
	})
}
