package main

// The Assets page (/assets, 0.5 F5): the header (search, the type and
// source filters — the takes' star and model filters under the type —
// and Open folder), then the rows (assets.go), and a take's details pane.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// assetsShown are the assets the search and filters let through, by
// their index in all (no copy of every row each frame).
func (a *app) assetsShown(all []asset) []int {
	h := &a.history
	kind := assetKinds[min(max(h.kind, 0), len(assetKinds)-1)]
	src := assetSources[min(max(h.source, 0), len(assetSources)-1)]
	query := strings.TrimSpace(h.query)
	takeFilter := h.filter == 1 || h.model != ""
	if kind == "" && src == "" && query == "" && !takeFilter {
		return listIndices(len(all))
	}
	q := strings.ToLower(query)
	match := a.scripts.matcher(q)
	var out []int
	for i := range all {
		as := &all[i]
		if kind != "" && as.kind != kind || src != "" && as.tool != src {
			continue
		}
		if t := as.take; t != nil {
			if h.filter == 1 && !t.Starred || h.model != "" && modelName(t.Model) != h.model {
				continue
			}
			switch {
			case query == "":
			case h.searchFor == query:
				if !h.results[t.ID] {
					continue
				}
			case !match(t.Text):
				continue
			}
		} else if takeFilter || q != "" && !strings.Contains(strings.ToLower(as.title+" "+as.sub), q) {
			continue
		}
		out = append(out, i)
	}
	return out
}

// Non-take assets belong between two consecutive page boundaries. A
// timestamp tie puts every take before the other assets, even when
// the tied takes themselves span multiple pages.
func (a *app) assetPageRows(all []asset, rows []int, total int) []int {
	p := &a.takePages.assets
	takes := a.assetTakes()
	if len(takes) == 0 {
		return rows
	}
	last := takes[len(takes)-1].CreatedAt.UnixMilli()
	more := (p.index+1)*takePageSize < total
	out := make([]int, 0, len(rows))
	for _, i := range rows {
		x := &all[i]
		if x.take != nil || ((p.index == 0 || x.at.UnixMilli() <= p.previous.UnixMilli()) && (!more || x.at.UnixMilli() > last)) {
			out = append(out, i)
		}
	}
	return out
}

// historyPage is /assets.
func (a *app) historyPage() {
	c := ui.Current()
	t := c.Theme()
	h := &a.history
	if h.details == nil {
		h.details = map[string]bool{}
	}
	a.readTakeModels()
	p := &a.takePages.assets
	a.assetPage(p.index)
	all := a.assets()
	rows := a.assetsShown(all)
	sel := a.findTake(h.selected)
	found := len(rows)
	total := a.assetTakeCount()
	if total > takePageSize {
		found += total - len(a.assetTakes())
		rows = a.assetPageRows(all, rows, total)
	}
	count := listCount(found, true)
	filtered := h.model != "" || h.filter != 0 || h.kind != 0 || h.source != 0 || strings.TrimSpace(h.query) != ""
	if filtered {
		count = i18n.N(found, "%d found", "%d found", found)
	}
	if p.loading || a.takePages.loading {
		count = i18n.T("Loading…")
	}
	pageHeaderBar(pageHead{
		title:  i18n.T("Assets"),
		count:  count,
		search: &headSearch{key: "history-search", value: &h.query, placeholder: i18n.T("Search assets"), label: i18n.T("Search assets"), changed: a.searchTakes},
		tools: func(narrow bool) {
			if !narrow {
				kind := assetKinds[h.kind]
				on := kind != "" || h.filter == 1 || h.model != ""
				headerSelect(assetKindLabel(kind), on).Label(i18n.T("Type")).Menu(a.assetTypeMenu)
				headerSelect(assetSourceLabel(assetSources[h.source]), h.source != 0).Label(i18n.T("Source")).Menu(a.assetSourceMenu)
			}
			iconButton(icons.FolderOpen, i18n.T("Open folder")).Tooltip(i18n.T("Open the folder of the takes in Finder")).OnClick(a.uiAction((*app).openTakesFolder))
		},
		more: func(m *ui.Menu) {
			m.Submenu(i18n.T("Type"), a.assetTypeMenu)
			m.Submenu(i18n.T("Source"), a.assetSourceMenu)
		},
	})
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(bodyTop(t), gutterR(t), 0, gutterL(t))).Children(func() {
			if p.loading || a.takePages.loading {
				ui.Spinner().Label(i18n.T("Loading…"))
				return
			}
			if p.failed {
				ui.Button(i18n.T("Retry")).OnClick(func() { p.clear(); a.bump() })
				return
			}
			if len(all) == 0 && !filtered {
				ghostRows(5, assetsIcon, i18n.T("Nothing here yet"),
					i18n.T("What you generate, render, export or isolate shows here, with the files you brought in."))
				return
			}
			narrow := a.toolNarrow()
			if len(rows) == 0 {
				listNoMatch(i18n.T("Nothing matches."))
				return
			}
			list := ui.List(rows, func(idx int) string { return all[idx].key }, func(idx int, _ ui.ListRow) {
				a.assetRow(all[idx], narrow)
			}).Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 0, px(t, sp4)))
			list.Key(fmt.Sprintf("assets-list-%d", p.index))
			keepRecentRows(list, len(rows))
			if total > takePageSize {
				last := (total - 1) / takePageSize
				ui.Row().Style(style.Gap(px(t, sp3)), style.Align(style.Center), style.Justify(style.Center), style.Padding(px(t, sp2))).Children(func() {
					ui.Button(i18n.T("Back")).Disabled(p.index == 0).OnClick(func() { a.assetPage(p.index - 1); a.bump() })
					caption(fmt.Sprintf("%d / %d", p.index+1, last+1))
					ui.Button(i18n.T("Next")).Disabled(p.index == last).OnClick(func() { a.assetPage(p.index + 1); a.bump() })
				})
			}
		})
		var build func()
		if sel != nil {
			build = func() { a.takeDetails(sel) }
		}
		a.floating(floatPanel{key: "details", label: i18n.T("Take details"), w: px(t, 360), item: h.selected,
			close: func() { h.selected = "" }}, sel != nil, build)
	})
	a.assetAsk()
}

// assetAsk asks before Delete on a focused row or ⋯ → Delete… deletes its asset (or,
// for an export, removes its record: the file stays).
func (a *app) assetAsk() {
	h := &a.history
	if !h.askOpen {
		return
	}
	as := h.ask
	name := core.TruncateName(oneLine(as.title), 40) // a take's title is its whole script
	title, body, ok := i18n.T("Delete “%s”?", name), i18n.T("This cannot be undone."), i18n.T("Delete")
	if as.delRecord {
		title, body, ok = i18n.T("Remove “%s” from Assets?", name), i18n.T("The file stays."), i18n.T("Remove")
	}
	ui.AlertDialog(usePtr(a, &h.askOpen), title, body,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: ok, Destructive: true, OnClick: func() {
			if as.del != nil {
				as.del()
				a.bump()
			}
		}},
	)
}

// assetTypeMenu is the type filter, and the takes' star and model.
func (a *app) assetTypeMenu(m *ui.Menu) {
	h := &a.history
	for i, k := range assetKinds {
		m.Item(assetKindLabel(k)).Checked(h.kind == i).OnClick(rowChoice(a, &h.kind, i))
	}
	m.Separator()
	m.Item(i18n.T("Starred takes only")).Checked(h.filter == 1).OnClick(func() {
		defer a.bump()
		h.filter = 1 - h.filter
	})
	m.Submenu(i18n.T("Model"), func(m *ui.Menu) {
		for _, name := range append([]string{""}, a.historyModels()...) {
			label := firstOf(name, i18n.T("All models"))
			m.Item(label).Checked(h.model == name).OnClick(rowChoice(a, &h.model, name))
		}
	})
}

// assetSourceMenu is the source filter.
func (a *app) assetSourceMenu(m *ui.Menu) {
	h := &a.history
	for i, s := range assetSources {
		m.Item(assetSourceLabel(s)).Checked(h.source == i).OnClick(rowChoice(a, &h.source, i))
	}
}

// assetRow is an asset (the row kit's): ▶ before it when it plays, its
// title over what it is, the tool it came from, length, date, ★ for a
// take, ⋯ (its first item opens it in its tool). A click on it shows a
// take's details, or plays the asset.
func (a *app) assetRow(as asset, narrow bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	h := &a.history
	playing := a.assetPlaying(as)
	ui.Column().Key("as-" + as.key).Style(style.NoShrink(true)).Children(func() {
		spec := listRowSpec{key: "row", label: as.title, tip: as.title, state: rowState{selected: as.take != nil && h.selected == as.take.ID, playing: playing},
			menu: func(m *ui.Menu) { a.assetMenu(m, as) }, menuTip: i18n.T("Asset actions")}
		if as.del != nil {
			spec.del = func() { h.ask, h.askOpen = as, true; a.bump() }
		}
		if assetPlayable(as.path) {
			spec.lead = func() {
				ui.Box().Style(style.Width(px(t, listThumbD)), style.Height(px(t, listThumbD)), style.Radius(px(t, radiusControl)), style.Background(k.Subtle), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					playToggle(playing, i18n.T("Play"), i18n.T("Pause")).OnClick(rowAction(a, (*app).playAsset, as))
				})
			}
		}
		spec.onClick = func() {
			if as.take != nil {
				h.selected, a.takePages.detail = as.take.ID, *as.take
			} else {
				a.playAsset(as)
			}
			a.bump()
		}
		listRow(spec, func() {
			if spec.lead == nil {
				listThumb(assetIcon(as.kind), nil)
			}
			listTitleMarks(as.title, as.sub, false, nil)
			if !narrow {
				badgeCell("source", 120, func() { // a badge: a click filters by the source (thread #129)
					src := slices.Index(assetSources, as.tool)
					on := src > 0 && h.source == src
					if src <= 0 {
						metaCell(assetIcon(as.kind), i18n.T("Source"), pageTitle(as.tool), 120)
					} else {
						metaBadge(badgeSpec{key: "b-source", ic: assetIcon(as.kind), value: pageTitle(as.tool), on: on, onClick: func() {
							h.source = ifInt(on, 0, src)
							a.bump()
						}})
					}
				})
				metaCell(icons.ClockCircle, i18n.T("Length"), durText(as.dur), 72)
				metaCell(icons.CalendarMinimalistic, i18n.T("Date"), ago(as.at), 120)
			}
		}, func() {
			if as.take != nil {
				a.starButton(as.take)
			} else {
				ui.Box().Style(style.Width(px(t, 28)), style.NoShrink(true))
			}
		})
		if as.render != "" && h.details[as.key] {
			ui.Column().Style(style.Padding(0, px(t, sp2), px(t, sp2), px(t, listThumbD+sp3+sp2))).Children(func() { a.renderDetails(as.render, as.key) })
		}
	})
}

// assetMenu is a row's ⋯: open, export, Finder, send to…, delete.
func (a *app) assetMenu(m *ui.Menu, as asset) {
	h := &a.history
	if as.open != nil {
		m.Item(i18n.T("Open in %s", pageTitle(as.tool))).OnClick(func() {
			as.open()
			a.bump()
		})
	}
	if as.take != nil {
		m.Item(i18n.T("Details")).OnClick(func() { h.selected, a.takePages.detail = as.take.ID, *as.take; a.bump() })
	}
	if as.render != "" {
		m.Item(i18n.T("How it was made")).Checked(h.details[as.key]).OnClick(func() {
			h.details[as.key] = !h.details[as.key]
			a.bump()
		})
	}
	m.Separator()
	m.Item(i18n.T("Export")).Disabled(as.path == "").OnClick(rowAction(a, (*app).saveAssetCopy, as))
	m.Item(i18n.T("Show in Finder")).Disabled(as.path == "").OnClick(func() {
		defer a.bump()
		mygo.Shell.ShowItemInFolder(as.path)
	})
	m.Submenu(i18n.T("Send to"), func(m *ui.Menu) {
		media := as.path != ""
		send := func(label, tool string, enabled bool) {
			m.Item(label).Disabled(!enabled).OnClick(func() {
				defer a.bump()
				a.sendAsset(as, tool)
			})
		}
		send(i18n.T("Speech to text"), "/transcripts", media)
		send(i18n.T("Dub"), "/dub", media)
		send(i18n.T("Voice isolator"), "/isolate", media && as.kind != assetIsolate)
		send(i18n.T("Text to speech (the text)"), "/studio", strings.TrimSpace(as.text) != "" || as.studio != nil)
	})
	if as.del != nil {
		m.Separator()
		label := i18n.T("Delete")
		if as.delRecord {
			label = i18n.T("Remove from Assets (the file stays)")
		}
		m.Item(label).OnClick(func // asks first, as Delete on the row does
		() {
			defer a.bump()
			a.history.ask, a.history.askOpen = as, true
		})
	}
}
