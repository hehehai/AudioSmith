package main

// Drawing the workflow canvas: the view, the links, the pending link,
// the cards with their badges and summaries, and the minimap; split from
// workflow_canvas.go.

import (
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/workflow"
)

// wfCanvasView builds the canvas.
func (a *app) wfCanvasView() {
	c := ui.Current()
	t := curTheme(c)
	w := a.wf
	rep := a.wfReport()
	canvas := ui.Box().Key("wf-canvas").Style(
		style.Grow(1),
		style.MinWidth(0),
		style.MinHeight(0),
		style.Overflow(style.Clip),
		style.Background(tok(t).Subtle),
		style.Dynamic(func() style.Attr {
			_ = a.rev.Get()
			if a.wfCanvas.gesture == wfGesturePan {
				return style.Cursor(style.CursorGrabbing)
			}
			return style.Attr{}
		}),
	).Focusable().Ref(&a.wfCanvasH).Label(i18n.T("Workflow canvas"))
	ui.Watch(canvas.Size().Get, func(size, _ ui.Size) {
		if size.Width <= 0 || size.Height <= 0 || a.wf != w {
			return
		}
		changed := a.wfCanvas.w != size.Width || a.wfCanvas.h != size.Height
		a.wfCanvas.w, a.wfCanvas.h = size.Width, size.Height
		if a.wfCanvas.fit {
			a.wfCanvas.fit = false
			if !a.wfAllShown() {
				a.wfFit()
				changed = true
			}
		}
		if changed {
			a.bumpLater() // refresh the minimap viewport and any initial fit
		}
	})
	dragOver := ui.NewSignal(false)
	canvas.Style(style.Dynamic(func() style.Attr {
		if dragOver.Get() {
			return style.Of(style.BorderWidth(2), style.BorderColor(style.Palette.Accent))
		}
		return style.Attr{}
	}))
	canvas.OnPointer(func(ev ui.PointerEvent) {
		if a.wfCanvasPointer(ev) {
			if ev.Kind == ui.PointerRelease || ev.Kind == ui.PointerCancel {
				a.bump()
			}
		}
	}).OnScroll(func(ev ui.ScrollEvent) bool {
		ev.Mods |= c.Modifiers()
		if a.wfCanvasScroll(ev) {
			a.bump()
			return true
		}
		return false
	}).OnKey(func(ev ui.KeyEvent) bool {
		if a.wfCanvasKey(ev.Mods, ev.Key) {
			a.bump()
			return true
		}
		return false
	}).OnDragOver(func(_ workflow.Kind, over bool) {
		dragOver.Set(over)
	}).OnDrop(func(k workflow.Kind, at ui.Point) {
		dragOver.Set(false)
		v := a.wf.View
		a.wfAddStep(k, v.X+float64(at.X)/v.Zoom-wfCardW/2, v.Y+float64(at.Y)/v.Zoom-wfCardH/2)
		a.bump()
	})
	dot := tok(t).G[4]
	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		v := a.wf.View
		z := float32(v.Zoom)
		gap := 24 * z
		for gap < 12 {
			gap *= 2
		}
		ox := float32(math.Mod(-v.X*float64(z), float64(gap)))
		oy := float32(math.Mod(-v.Y*float64(z), float64(gap)))
		for x := r.X + ox; x < r.X+r.W; x += gap {
			for y := r.Y + oy; y < r.Y+r.H; y += gap {
				p.Fill(ui.Rect{X: x - 0.75, Y: y - 0.75, W: 1.5, H: 1.5}, dot, 0.75)
			}
		}
	})
	ui.Effect(func() {
		_ = a.rev.Get()
		canvas.Repaint()
	})
	_, _, x1, y1 := wfBounds(w)
	cw, ch := float32(x1)+wfCardW*2, float32(y1)+wfCardH*4
	canvas.Children(func() {
		content := ui.Box().Key("wf-content").Style(
			style.Position(style.Absolute),
			style.Left(0),
			style.Top(0),
			style.Width(cw),
			style.Height(ch),
			style.Origin(0, 0),
			ui.Transforms(func() []style.Transform {
				_ = a.rev.Get()
				v := a.wf.View
				z := float32(v.Zoom)
				return []style.Transform{
					{X: float32(-v.X), Y: float32(-v.Y)},
					{Scale: z},
				}
			}),
		).PassThrough(true)
		content.Draw(func(p *ui.Painter, r ui.Rect) { a.wfDrawEdges(p, r, t, rep) })
		content.DrawOver(func(p *ui.Painter, r ui.Rect) { a.wfDrawPending(p, r, t, rep) })
		ui.Effect(func() {
			_ = a.rev.Get()
			content.Repaint()
		})
		content.Children(func() {
			for i := range w.Nodes {
				a.wfCard(&w.Nodes[i], rep)
			}
		})
		a.wfMinimap()
		if len(w.Nodes) == 0 {
			ui.Column().Key("wf-empty").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Align(style.Center), style.Justify(style.Center)).PassThrough(true).Children(func() {
				ui.Text(i18n.T("Add a step from the left, or start from a template.")).Style(style.TextColor(tok(t).Text2))
			})
		}
	})
}

// wfDrawEdges paints the links (content coordinates from r's origin).
func (a *app) wfDrawEdges(p *ui.Painter, r ui.Rect, t *ui.Theme, rep *workflow.Report) {
	w := a.wf
	for _, e := range w.Edges {
		c, ok := wfEdgeCurve(w, e)
		if !ok {
			continue
		}
		col := wfTypeColor(rep.Out[e.From], t.TextMuted)
		width := float32(2)
		if len(rep.ForEdge(e.ID)) > 0 {
			col = t.Danger
		}
		if e.ID == a.wfSelEdge {
			width = 3.5
			col = t.Accent
		}
		// A branch not taken by the selected… keep it simple: the same.
		var path ui.Path
		path.MoveTo(r.X+float32(c[0][0]), r.Y+float32(c[0][1])).
			CubeTo(r.X+float32(c[1][0]), r.Y+float32(c[1][1]), r.X+float32(c[2][0]), r.Y+float32(c[2][1]), r.X+float32(c[3][0]), r.Y+float32(c[3][1]))
		p.StrokePath(&path, width, col)
		// The arrow into the input.
		ex, ey := r.X+float32(c[3][0])-wfPortR, r.Y+float32(c[3][1])
		var head ui.Path
		head.MoveTo(ex, ey).LineTo(ex-8, ey-4.5).LineTo(ex-8, ey+4.5).Close()
		p.FillPath(&head, col)
	}
}

// wfDrawPending paints the link being drawn.
func (a *app) wfDrawPending(p *ui.Painter, r ui.Rect, t *ui.Theme, rep *workflow.Report) {
	cs := &a.wfCanvas
	if cs.gesture != wfGestureLink {
		return
	}
	n := a.wf.Node(cs.from)
	if n == nil {
		return
	}
	x0, y0 := wfPortAt(n, cs.fromPort, cs.fromIn)
	x1, y1 := cs.px, cs.py
	if cs.fromIn {
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	c := wfCurve(x0, y0, x1, y1)
	var path ui.Path
	path.MoveTo(r.X+float32(c[0][0]), r.Y+float32(c[0][1])).
		CubeTo(r.X+float32(c[1][0]), r.Y+float32(c[1][1]), r.X+float32(c[2][0]), r.Y+float32(c[2][1]), r.X+float32(c[3][0]), r.Y+float32(c[3][1]))
	p.StrokePath(&path, 2, t.Accent)
}

// wfCard builds a step's card.
func (a *app) wfCard(n *workflow.Node, rep *workflow.Report) {
	c := ui.Current()
	t := curTheme(c)
	diags := rep.For(n.ID)
	errs, warns := 0, 0
	for _, d := range diags {
		if d.Severity == workflow.Error {
			errs++
		} else {
			warns++
		}
	}
	sel := n.ID == a.wfSel
	border, bw := tok(t).G[4], float32(1)
	switch {
	case sel:
		border, bw = style.Palette.Accent, 2
	case errs > 0:
		border, bw = style.Palette.Danger, 1.5
	}
	name := n.StepName(n.Kind.Label())
	card := ui.Column().Key("wf-node-"+n.ID).Style(style.Position(style.Absolute), style.Left(float32(n.X)), style.Top(float32(n.Y)), style.Width(wfCardW), style.Height(wfCardH), style.Padding(8, 12), style.Gap(3), style.Radius(radiusControl), style.Background(tok(t).Bg), style.BorderWidth(bw), style.BorderColor(border), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: style.RGBA(0, 0, 0, 0.08)})).
		Label(i18n.T("Step %s", name)).Role(ui.RoleGroup)
	card.Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			wfKindTile(n.Kind, 24, 15)
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text(name).Style(style.FontWeight(style.Bold), style.FontSize(13), style.SingleLine(true), style.Ellipsis("…"))
				if n.Name != "" {
					ui.Text(n.Kind.Label()).Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				}
			})
			switch s := a.wfStepBadge(n.ID); s {
			case "":
			case "✓":
				ui.Icon(icons.CheckCircle.Linear).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Success), style.NoShrink(true))
			default:
				ui.Text(s).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
			}
		})
		ui.Text(a.wfSummary(n)).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…"))
		switch {
		case errs > 0:
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				ui.Icon(icons.DangerTriangle.Linear).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.Danger), style.NoShrink(true))
				ui.Text(diags[0].Text()).Style(style.FontSize(11), style.TextColor(style.Palette.Danger), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			})
		case warns > 0:
			ui.Text(diags[0].Text()).Style(style.FontSize(11), style.TextColor(style.Palette.Warning), style.SingleLine(true), style.Ellipsis("…"))
		}
		// Ports.
		ins, outs := wfPorts(n)
		for _, p := range ins {
			col := wfTypeColor(rep.In[n.ID], style.Palette.TextMuted)
			ui.Box().Key("in-"+p).Style(style.Position(style.Absolute), style.Left(-wfPortR-bw/2), style.Top(wfCardH/2-wfPortR-bw), style.Width(2*wfPortR), style.Height(2*wfPortR), style.Radius(wfPortR), style.Background(style.Palette.
				Background), style.BorderWidth(2), style.BorderColor(col)).PassThrough(true)
		}
		for _, p := range outs {
			_, py := wfPortAt(n, p, false)
			top := float32(py-n.Y) - wfPortR - bw
			col := wfTypeColor(rep.Out[n.ID], style.Palette.TextMuted)
			ui.Box().Key("out-"+p).Style(style.Position(style.Absolute), style.Left(wfCardW-wfPortR-bw*1.5), style.Top(top), style.Width(2*wfPortR), style.Height(2*wfPortR), style.Radius(wfPortR), style.Background(col)).PassThrough(true)
			if l := workflow.PortLabel(p); l != "" {
				ui.Text(l).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.Position(style.Absolute), style.Right(10), style.Top(top-1)).PassThrough(true)
			}
		}
	})
}

// wfStepBadge is a card's run status: done/total, or the failures.
func (a *app) wfStepBadge(id string) string {
	run := a.wfRun
	if run == nil || len(run.Items) == 0 {
		return ""
	}
	done, failed, running, total := 0, 0, false, 0
	for _, it := range run.Items {
		s := it.Steps[id]
		if s == nil {
			continue
		}
		total++
		switch s.Status {
		case workflow.StepDone, workflow.StepSkipped:
			done++
		case workflow.StepFailed:
			failed++
		case workflow.StepRunning:
			running = true
		}
	}
	switch {
	case total == 0:
		return ""
	case failed > 0:
		return i18n.T("%d failed", failed)
	case running:
		return "⋯ " + itoa(done) + "/" + itoa(total)
	case done == total:
		return "✓"
	}
	return itoa(done) + "/" + itoa(total)
}

// wfSummary is a card's line: what the step is set to.
func (a *app) wfSummary(n *workflow.Node) string {
	p := n.P
	switch n.Kind {
	case workflow.KindStart:
		items := 0
		for _, s := range p.Scripts {
			items += len(workflow.SplitScript(s.Text))
		}
		return i18n.N(items, "%d script", "%d scripts", items)
	case workflow.KindSource:
		return i18n.N(len(p.Clips), "%d clip", "%d clips", len(p.Clips))
	case workflow.KindSpeak, workflow.KindConvert:
		if p.Model == "" {
			return i18n.T("Choose a voice model")
		}
		parts := []string{modelName(p.Model)}
		if p.Voice != "" {
			parts = append(parts, a.wfVoiceLabel(p.Voice))
		}
		if p.Speed != 0 && p.Speed != 1 {
			parts = append(parts, speedRange(p.Speed, p.Speed))
		}
		return strings.Join(parts, " · ")
	case workflow.KindTranscribe:
		return langName(p.From)
	case workflow.KindTranslate:
		return dubLangName(p.From) + " → " + dubLangName(p.To)
	case workflow.KindNormalize:
		if p.Level == workflow.LevelPeak {
			return i18n.T("Peak %.0f dBFS", p.Target)
		}
		return i18n.T("Loudness %.0f LUFS", p.Target)
	case workflow.KindCondition:
		if strings.TrimSpace(p.Text) == "" {
			return i18n.T("Add details")
		}
		return p.Match.Label() + " · “" + workflow.Excerpt(p.Text, 24) + "”"
	case workflow.KindExport:
		f := strings.ToUpper(workflow.ExportFormat(p.Format, a.wfReport().In[n.ID]))
		if p.Folder == "" {
			return f + " · " + i18n.T("Results only")
		}
		return f + " · " + shortPath(p.Folder)
	}
	return ""
}

// wfMinimap is the overview in the canvas's corner: every card, the part
// the view shows; pressing or dragging in it moves the view there.
func (a *app) wfMinimap() {
	c := ui.Current()
	t := curTheme(c)
	w := a.wf
	if len(w.Nodes) < 2 {
		return
	}
	const mw, mh = 168, 108
	x0, y0, x1, y1 := wfBounds(w)
	v := w.View
	vw, vh := float64(a.wfCanvas.w)/v.Zoom, float64(a.wfCanvas.h)/v.Zoom
	// The map shows the cards and the view.
	x0, y0 = math.Min(x0, v.X), math.Min(y0, v.Y)
	x1, y1 = math.Max(x1, v.X+vw), math.Max(y1, v.Y+vh)
	s := math.Min((mw-12)/(x1-x0), (mh-12)/(y1-y0))
	ox, oy := 6-x0*s, 6-y0*s
	m := ui.Box().Key("wf-minimap").Style(style.Position(style.Absolute), style.Right(10), style.Bottom(10), style.Width(mw), style.Height(mh), style.Radius(px(t, radiusControl)), style.Background(tok(t).Bg), style.BorderWidth(1), style.BorderColor(tok(t).Line), style.Opacity(0.95)).Label(i18n.T("Minimap"))
	m.OnPointer(func(ev ui.PointerEvent) {
		center := func() {
			cx, cy := (float64(ev.X)-ox)/s, (float64(ev.Y)-oy)/s
			a.wf.View.X, a.wf.View.Y = cx-vw/2, cy-vh/2
			a.bump()
		}
		switch ev.Kind {
		case ui.PointerPress:
			a.wfCanvas.gesture = wfGestureMinimap
			center()
		case ui.PointerMove:
			if a.wfCanvas.gesture == wfGestureMinimap {
				center()
			}
		case ui.PointerRelease, ui.PointerCancel:
			if a.wfCanvas.gesture == wfGestureMinimap {
				a.wfCanvas.gesture = wfGestureNone
				a.bump()
			}
		}
	})
	sel := a.wfSel
	m.Draw(func(p *ui.Painter, r ui.Rect) {
		for _, n := range w.Nodes {
			col := tok(t).G[5]
			if n.ID == sel {
				col = style.Palette.Accent
			}
			p.Fill(ui.Rect{X: r.X + float32(ox+n.X*s), Y: r.Y + float32(oy+n.Y*s), W: float32(wfCardW * s), H: float32(wfCardH * s)}, col, 2)
		}
		p.Border(ui.Rect{X: r.X + float32(ox+v.X*s), Y: r.Y + float32(oy+v.Y*s), W: float32(vw * s), H: float32(vh * s)}, style.Palette.Accent, 1.5, 2)
	})
}
