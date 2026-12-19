package main

// Logs: the newest lines of the app, the downloads and (once the
// supervisor feeds them) the engine workers, as a Settings section
// (/settings/logs) and as a panel under any page, filtered by source and text. Lines are copied
// and selected as shell_logs_select.go says.

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/actnowkit/listsel"
)

// logLines is how many lines the logs view shows at most.
const logLines = 500

// logsVisible reports whether any logs view is currently on screen.
func (a *app) logsVisible() bool {
	if a.logsPanel {
		return true
	}
	return a.settingsOpen && a.setRouter != nil && a.setRouter.Path() == "/logs"
}

// logsSettings is Settings → Logs (the Logs page before 0.5 F1): the
// panel's switch, then the log, as tall as the section (which does not
// scroll: settings_dialog.go).
func (a *app) logsSettings() {
	c := ui.Current()
	t := c.Theme()
	ui.Row().Key("logs-head").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		caption(i18n.T("The newest lines of the app, the engine and the downloads. The panel shows them under any page.")).Style(style.Wrap(true), style.Grow(1), style.MinWidth(0))
		label := i18n.T("Show the logs panel")
		if a.logsPanel {
			label = i18n.T("Hide the logs panel")
		}
		uiButton(label).Key("logs-panel-toggle").Tooltip(tip(i18n.T("Show or hide the logs panel"), "⇧⌘L")).Style(style.NoShrink(true)).OnClick(func() {
			a.logsPanel = !a.logsPanel
			a.bump()
		})
	})
	ui.Column().Key("logs-box").Style(style.Grow(1), style.MinHeight(px(t, 160)), style.Radius(px(t, radiusCard)), style.BorderWidth(1), style.BorderColor(tok(t).Line), style.Overflow(style.Clip)).Children(func() {
		ui.Dynamic(func() {
			_ = a.logsRev.Get()
			a.logsView(false)
		})
	})
}

// logSources are the filters of the logs view: "" every source.
var logSources = []string{"", "app", "engine:", "hub"}

func logSourceLabel(s string) string {
	switch s {
	case "":
		return i18n.T("All sources")
	case "app":
		return i18n.T("App")
	case "engine:":
		return i18n.T("Engine")
	case "hub":
		return i18n.T("Downloads")
	}
	return s
}

// visibleLogs are the lines the filters select, the newest first: the
// order the view shows (copies go back to the log's order, copyLogLines).
func (a *app) visibleLogs() []core.LogEntry {
	lines := a.logs.Tail(logLines*4, a.logsSource)
	q := strings.ToLower(strings.TrimSpace(a.logsQuery))
	var out []core.LogEntry
	for _, e := range slices.Backward(lines) {
		if q == "" || strings.Contains(strings.ToLower(e.Message), q) || strings.Contains(strings.ToLower(e.Source), q) {
			out = append(out, e)
			if len(out) == logLines {
				break
			}
		}
	}
	return out
}

// logsView shows the log; panel is the compact form under a page.
func (a *app) logsView(panel bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	lines := a.visibleLogs()
	picked := &a.logSel.m
	picked.Prune(logSeqs(lines)) // lines filtered out or gone from the log
	ui.Row().Style(style.Padding(px(t, 6), px(t, sp3), px(t, 6), px(t, sp6)), style.Gap(px(t, 6)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		if panel {
			ui.Text(i18n.T("Logs")).Style(style.FontWeight(600), style.FontSize(px(t, fsCaption)), style.SingleLine(true), style.NoShrink(true))
		}
		var labels []string
		for _, s := range logSources {
			labels = append(labels, logSourceLabel(s))
		}
		chosenSig := ui.NewSignal(logSourceLabel(a.logsSource))
		uiSelect(chosenSig, labels).Key("logs-source").Label(i18n.T("Source")).Style(style.MinWidth(px(t, 110)), style.Shrink(1)).OnChange(func() {
			chosen := chosenSig.Peek()
			for _, s := range logSources {
				if logSourceLabel(s) == chosen {
					a.logsSource = s
				}
			}
			a.bump()
		})
		uiTextInput(usePtr(a, &a.logsQuery)).Placeholder(i18n.T("Filter")).Key("logs-search").Style(style.Width(px(t, 200)), style.Shrink(1), style.MinWidth(px(t, 80)), searchInputRadius(t)).Label(i18n.T("Filter the logs"))
		ui.Spacer()
		selSig := a.logSel.sig()
		ui.Dynamic(func() {
			_ = selSig.Get()
			if n := picked.Count(); n > 0 {
				ui.Text(i18n.N(n, "%d line selected", "%d lines selected", n)).Style(style.FontSize(px(t, fsMicro)), style.FontWeight(600), style.TextColor(k.AccentInk), style.SingleLine(true), style.NoShrink(true))
				ghostIconButton(icons.Copy, i18n.T("Copy")).Key("copy-sel").Tooltip(i18n.N(n, "Copy %d selected line", "Copy %d selected lines", n)).OnClick(func() {
					a.copyLogLines(c, listsel.Items(picked, lines, entrySeq))
				})
				ghostIconButton(icons.Close, i18n.T("Deselect")).Key("deselect").OnClick(func() {
					picked.Clear()
					a.logSel.notify()
				})
			} else {
				ui.Text(i18n.N(len(lines), "%d line", "%d lines", len(lines))).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.SingleLine(true))
				iconButton(icons.Copy, i18n.T("Copy all lines shown")).Key("copy-all").Disabled(len(lines) == 0).OnClick(func() {
					a.copyLogLines(c, lines)
				})
			}
		})
		if path := a.logs.Path(); path != "" {
			iconButton(icons.FolderOpen, i18n.T("Open log file")).OnClick(func() {
				mygo.Shell.OpenPath(path)
			})
		}
		if panel {
			iconButton(icons.Close, i18n.T("Close")).OnClick(func() {
				a.logsPanel = false
				a.bump()
			})
		}
	})
	ui.Divider()
	if len(lines) == 0 {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(i18n.T("No log lines yet.")).Style(style.TextColor(style.Palette.TextMuted))
		})
		return
	}
	a.logRows(lines, viewOf(panel))
}

// logRows are the lines, the newest first, in a list that keeps its place
// as lines come (shell_logs_order.go) and that the pointer selects
// (shell_logs_select.go): the line under it lit, the lines selected in the
// accent's tint.
func (a *app) logRows(lines []core.LogEntry, v logView) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	s := &a.logSel
	o := &s.views[v]
	st := o.scrollState()
	a.logsFollow(o, lines)
	edge := s.m.Dragging() && logsAutoScroll(t, s.drag.y, s.drag.h, st)
	s.rowEls = s.rowEls[:0]
	ui.Column().Key("logs-area").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		list := ui.List(lines, entrySeq, func(e core.LogEntry, _ ui.ListRow) {
			color := style.Palette.Text
			switch e.Level {
			case core.SeverityError:
				color = style.Palette.Danger
			case core.SeverityWarning:
				color = style.Palette.Warning
			case core.SeverityDebug:
				color = k.Text3
			}
			row := ui.Row().Style(style.Gap(px(t, 8)), style.Padding(px(t, 1), px(t, 4)), style.Radius(px(t, radiusTag)))
			selSig := s.sig()
			seq := e.Seq
			row.Style(
				style.Background(func() style.Color {
					_ = selSig.Get()
					if s.m.IsSelected(seq) {
						return k.Selected
					}
					return style.Transparent
				}),
				style.Hover(style.Background(k.Hover)),
			)
			s.rowEls = append(s.rowEls, logRowEl{seq: e.Seq, el: row})
			a.logRowMenu(row, e, lines)
			row.Children(func() {
				ui.Text(e.Time.Format("15:04:05")).Style(style.Font("monospace"), style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.NoShrink(true))
				ui.Text(e.Source).Style(style.Font("monospace"), style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.Width(px(t, 80)), style.NoShrink(true), style.SingleLine(true), style.Ellipsis("…"))
				ui.Text(e.Message).Style(style.Font("monospace"), style.FontSize(px(t, 11)), style.TextColor(color), style.Grow(1), style.MinWidth(0))
			})
		}).Style(style.Grow(1), style.MinHeight(0), style.Padding(px(t, 5), px(t, sp3-4), px(t, 5), px(t, sp6-4))).Key("logs-rows")

		// No ring: a press on the lines focuses the list (for ⌘C, ⌘A), and
		// a click is not keyboard navigation, which macOS draws none for.
		listEl := list.TrackScroll(st).Focusable().FocusRing(false).Label(i18n.T("Log lines"))
		s.listEl = listEl
		listEl.OnFocus(func(on bool) {
			if s.listEl == listEl {
				s.focused = on
			}
		})
		if s.focused {
			listEl.AutoFocus()
		}
		list.OnPointer(a.logsPointer(c, o, lines))
		a.logsKeys(list, lines)
		a.newLinesPill(o, lines)
		changed := a.logsResolve(list, lines)
		if changed || edge {
			a.refreshAfter(16 * time.Millisecond)
		}
		listSize := listEl.Size()
		ui.Effect(func() {
			_ = listSize.Get()
			_ = st.Y()
			if b := s.listEl.Bounds(); b.W > 0 || b.H > 0 {
				s.origin = b
			}
			if h := measureRowH(s.rowEls); h > 0 {
				o.rowH = h
			}
		})
		c.Post(func() {
			if b := s.listEl.Bounds(); b.W > 0 || b.H > 0 {
				s.origin = b
			}
			if h := measureRowH(s.rowEls); h > 0 {
				o.rowH = h
			}
		})
	})
}

// mygoClipboard copies text through the window's services.
func mygoClipboard(text string) {
	c := ui.Current()
	c.WriteClipboard(text)
}
