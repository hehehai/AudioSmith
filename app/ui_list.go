package main

// The row kit every list of the app uses (thread #124): no column titles
// and no lines between rows; a row is a rounded band (radiusControl)
// tinted under the pointer (Hover), while pressed (Pressed), when it is
// the open one (Selected) or while it plays (AccentSoft).

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// MyGo keeps the items slice for the life of a virtual list. Index-only
// lists can share a read-only prefix; do not retain unusually large lists.
var commonIndices = makeIndices(1024)

func listIndices(n int) []int {
	if n <= len(commonIndices) {
		return commonIndices[:n:n]
	}
	return makeIndices(n)
}

func makeIndices(n int) []int {
	indices := make([]int, n)
	for i := range indices {
		indices[i] = i
	}
	return indices
}

// keepRecentRows lets a short scroll back reuse the rows the list just
// made, including their shaped text. Keep only neighbours already seen,
// never prebuild more on a first layout or a jump. The indices live as
// long as this list (its items are fixed until the view rebuilds).
func keepRecentRows(list *ui.ListElement[int, string], n int) {
	const overscan, extra = 2, 8
	var lo, hi int
	var kept [2 * extra]int
	list.Overscan(overscan).Keep(func() []int {
		first, last := list.Visible()
		start, end := max(first-overscan, 0), min(last+overscan, n)
		if start > hi || end < lo {
			lo, hi = start, end
		}
		lo = max(start-extra, min(lo, start))
		hi = min(end+extra, max(hi, end))
		rows := kept[:0]
		for i := lo; i < start; i++ {
			rows = append(rows, i)
		}
		for i := end; i < hi; i++ {
			rows = append(rows, i)
		}
		return rows
	})
}

// Row sizes, DIPs at 100 %.
const (
	listRowH      = 52
	listRowDenseH = 44
	listThumbD    = 32
)

// rowState is how a row shows: selected (its detail is open), playing
// (its audio plays).
type rowState struct {
	selected, playing bool
}

// listRowSpec describes a row of the kit.
type listRowSpec struct {
	key     string   // its key among the list's rows
	label   string   // the body's accessible name
	tip     string   // the body's tooltip ("" none)
	state   rowState // selected, playing
	trail   float32  // the actions' width, DIPs (0: as wide as they are)
	dense   bool     // a side panel's row: listRowDenseH high
	lead    func()   // before the body, outside it; nil none
	del     func()   // Delete / Backspace on the focused row; nil none
	onClick func()   // click on the body; nil none
	// menu fills the row's ⋯, the last of its actions, and its context
	// menu with the same items; nil none.
	menu    func(m *ui.Menu)
	menuTip string
}

// listRow is a row: lead, then cells in a button that opens the item,
// then actions.
func listRow(s listRowSpec, cells, actions func()) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	h := float32(listRowH)
	if s.dense {
		h = listRowDenseH
	}
	padL := float32(0)
	if s.lead != nil {
		padL = px(t, sp2)
	}
	row := ui.Row().Key(s.key).Style(
		style.MinHeight(px(t, h)),
		style.Gap(px(t, sp1)),
		style.Align(style.Center),
		style.Padding(0, px(t, sp1), 0, padL),
		style.Radius(px(t, radiusControl)),
		style.NoShrink(true),
	)
	switch {
	case s.state.selected:
		row.Style(style.Background(k.Selected), style.Hover(style.Background(k.SelectedHover)))
	case s.state.playing:
		row.Style(style.Background(k.AccentSoft), style.Hover(style.Background(k.Hover)), style.Pressed(style.Background(k.Pressed)))
	default:
		row.Style(style.Hover(style.Background(k.Hover)), style.Pressed(style.Background(k.Pressed)))
	}
	var body ui.Element
	row.Children(func() {
		if s.lead != nil {
			rowActs(s.lead)
		}
		body = ui.ButtonBase().Key("open").Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Gap(px(t, sp3)),
			style.Align(style.Center),
			style.Padding(px(t, 6), px(t, sp2)),
			style.Radius(px(t, radiusControl)),
		).Label(s.label)
		if s.tip != "" {
			body.Tooltip(s.tip)
		}
		if s.onClick != nil {
			body.OnClick(s.onClick)
		}
		if s.del != nil {
			body.OnShortcut(0, ui.KeyDelete, s.del)
			body.OnShortcut(0, ui.KeyBackspace, s.del)
		}
		body.Children(cells)
		if actions == nil && s.menu == nil {
			return
		}
		acts := ui.Row().Key("acts").Style(style.NoShrink(true), style.Gap(px(t, 2)), style.Align(style.Center), style.Justify(style.End))
		if s.trail > 0 {
			acts.Style(style.Width(px(t, s.trail)))
		}
		acts.Children(func() {
			rowActs(func() {
				if actions != nil {
					actions()
				}
				if s.menu != nil {
					moreMenu(s.menuTip, s.menu).Key("more")
				}
			})
		})
	})
	if s.del != nil {
		// A click on the row gives it the keyboard, so that Delete acts on
		// the row clicked, as before: MyGo 1.0 on macOS gives a clicked
		// button (the body) the focus only with Full Keyboard Access. The
		// row takes it as a click in a list does: no ring (a click is not
		// keyboard navigation), no scroll to show it, no stop of Tab (the
		// body is that). (A Focus on the press drew a ring and scrolled
		// the row into view: VoxtMini, threads/204-user-1213.)
		row.Focusable().TabStop(false).FocusRing(false)
		row.OnShortcut(0, ui.KeyDelete, s.del)
		row.OnShortcut(0, ui.KeyBackspace, s.del)
	}
	if s.menu != nil {
		row.ContextMenu(func(m *ui.Menu) {
			body.Focus()
			s.menu(m)
		})
	}
	probeBox("row", row)
	return row
}

// cardMenu gives a card (a button) the items of its ⋯ as its context
// menu; the card takes the focus as it opens, as a row does.
func cardMenu(card ui.Element, build func(m *ui.Menu)) {
	card.ContextMenu(func(m *ui.Menu) {
		card.Focus()
		build(m)
	})
}

// inRowActs is true while a row's (or a card's) actions build.
var inRowActs bool

// rowActs builds fn's buttons with the faces of a row's actions.
func rowActs(fn func()) {
	old := inRowActs
	inRowActs = true
	defer func() { inRowActs = old }()
	fn()
}

// listThumb is a row's leading square: bmp when there is one, else ic.
func listThumb(ic icons.Icon, bmp *ui.Bitmap) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	d := px(t, listThumbD)
	ui.Box().Style(style.Width(d), style.Height(d), style.Radius(px(t, radiusControl)), style.Background(k.Subtle), style.Align(style.Center), style.Justify(style.Center), style.Overflow(style.Clip), style.NoShrink(true)).Children(func() {
		if bmp != nil {
			ui.Image(bmp).Fit(ui.Cover).Style(style.Width(d), style.Height(d))
			return
		}
		ui.Icon(ic.Linear()).Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.TextColor(k.Text2))
	})
}

// listTitle is a row's title (semibold) over a grey line (sub, "" none).
func listTitle[V ui.StringValue](title string, sub V) {
	listTitleMarks(title, sub, false, nil)
}

// listTitleMarks is listTitle with marks after the title and, while
// playing, the title in the accent and 「播放中」 after it.
func listTitleMarks[V ui.StringValue](title string, sub V, playing bool, marks func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			tx := ui.Text(orDash(title)).Style(style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			if playing {
				tx.Style(style.TextColor(k.AccentInk))
			}
			if marks != nil {
				marks()
			}
			if playing {
				ui.Text(i18n.T("Playing")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.AccentInk), style.SingleLine(true), style.NoShrink(true))
			}
		})
		if any(sub) != "" {
			ui.Text(sub).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0)).Tooltip(sub)
		}
	})
}

// ago is how long ago t was, for lists.
func (a *app) ago(t time.Time) string {
	d := a.since(t)
	switch {
	case d < time.Minute:
		return i18n.T("Just now")
	case d < time.Hour:
		return i18n.T("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.T("%d h ago", int(d.Hours()))
	}
	return i18n.DateTime(t)
}

// shownTime keeps the label unchanged while away. Only the text and its
// tooltip follow visibility, not the list, row or page that made them.
func (a *app) shownTime(render func() string) *ui.Memo[string] {
	hidden := a.refresh.hidden
	if hidden == nil || ui.Current() != a.uiCtx {
		hidden = ui.Current().WindowHidden()
	}
	var text string
	return ui.NewMemo(func() string {
		if !hidden.Get() {
			text = render()
		}
		return text
	})
}

// agoLabel is a relative time optionally flanked by other row metadata.
func (a *app) agoLabel(prefix string, at time.Time, suffix string) *ui.Memo[string] {
	if prefix != "" {
		prefix += " · "
	}
	if suffix != "" {
		suffix = " · " + suffix
	}
	return a.shownTime(func() string { return prefix + a.ago(at) + suffix })
}

func (a *app) agoCell(label string, at time.Time, w float32) {
	age := a.agoLabel("", at, "")
	metaBox(w).Tooltip(func() string { return i18n.T("%s: %s", label, age.Get()) }).Children(func() {
		metaContents(icons.CalendarMinimalistic, age, nil)
	})
}

// noIcon is a meta value without an icon (a language: its flag leads).
var noIcon icons.Icon

// metaCell is a row's meta value: a small grey ic (noIcon none) and s.
func metaCell(ic icons.Icon, label, s string, w float32) ui.Element {
	return metaCellExtra(ic, label, s, w, nil)
}

// metaCellExtra is metaCell with extra after the text (a countPill).
func metaCellExtra(ic icons.Icon, label, s string, w float32, extra func()) ui.Element {
	cell := metaBox(w)
	if s == "" {
		return cell
	}
	tip := s
	if label != "" {
		tip = i18n.T("%s: %s", label, s)
	}
	return cell.Tooltip(tip).Children(func() { metaContents(ic, s, extra) })
}

func metaBox(w float32) ui.Element {
	t := curTheme(ui.Current())
	return ui.Row().Style(style.Width(px(t, w)), style.NoShrink(true), style.Gap(px(t, 5)), style.Align(style.Center), style.MinWidth(0))
}

func metaContents[V ui.StringValue](ic icons.Icon, s V, extra func()) {
	t := curTheme(ui.Current())
	k := tok(t)
	if ic.Linear() != nil {
		ui.Icon(ic.Linear()).Style(style.Width(px(t, 13)), style.Height(px(t, 13)), style.TextColor(k.Text3), style.NoShrink(true))
	}
	ui.Text(s).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
	if extra != nil {
		extra()
	}
}

// countPill is a muted "+n": how many more values a meta cell has.
func countPill(n int) {
	if n <= 0 {
		return
	}
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Box().Style(style.Padding(px(t, 1), px(t, 5)), style.Radius(px(t, 999)), style.Background(k.G[2]), style.NoShrink(true)).Children(func() {
		ui.Text("+"+itoa(n)).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.SingleLine(true))
	})
}

// listStatus is a row's status column: a spinner and a bar while it runs
// (frac < 0: no bar), else s in col.
func listStatus(s string, running bool, frac float64, col style.Color, w float32) {
	c := ui.Current()
	t := curTheme(c)
	ui.Column().Style(style.Width(px(t, w)), style.NoShrink(true), style.Gap(px(t, 4))).Children(func() {
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			if running {
				ui.Spinner().Style(style.Width(px(t, 12)), style.Height(px(t, 12)))
			}
			ui.Text(s).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0)).Tooltip(s)
		})
		if running && frac >= 0 {
			ui.ProgressBar(frac).Style(style.Height(px(t, 3))).Label(s)
		}
	})
}

// listEditRow is a row being edited in place (a rename).
func listEditRow(key string, lead, edit func()) {
	c := ui.Current()
	t := c.Theme()
	ui.Row().Key(key).Style(style.MinHeight(px(t, listRowH)), style.Gap(px(t, sp2)), style.Align(style.Center), style.Padding(0, px(t, sp2)), style.Radius(px(t, radiusControl)), style.Background(tok(t).Subtle), style.NoShrink(true)).Children(func() {
		lead()
		edit()
	})
}

// listNoMatch is a list's line when its search or filters let nothing
// through.
func listNoMatch(s string) {
	c := ui.Current()
	t := c.Theme()
	ui.Column().Style(style.Padding(px(t, sp5)), style.Align(style.Center)).Children(func() { caption(s) })
}
