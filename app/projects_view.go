package main

// The Projects page (/projects, 0.5 F5; after ElevenLabs' Studio
// projects list): the samples to start from on top, then every long
// piece of work (projects_list.go) as a table or as cards, with the
// header's search, type filter, view toggle and 「+ 新建」 menu. A row
// opens its tool; its ⋯ opens, renames, duplicates or deletes it.

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/store"
)

// projectsPage is /projects.
func (a *app) projectsPage() {
	c := ui.Current()
	t := c.Theme()
	s := &a.projects
	s.filter = min(max(s.filter, 0), len(projFilters)-1)
	kind := projFilters[s.filter]
	q := strings.TrimSpace(s.query)
	items := a.projItems(kind, q)
	total := len(items)
	if q != "" || kind != "" {
		total = a.projTotal()
	}
	count := ""
	if s.loaded {
		count = i18n.N(total, "%d item", "%d items", total)
		if q != "" || kind != "" {
			count = i18n.N(len(items), "%d found", "%d found", len(items))
		}
	}
	filter := func(m *ui.Menu) {
		for i, k := range projFilters {
			m.Item(projKindLabel(k)).Checked(s.filter == i).OnClick(func() {
				defer a.bump()
				s.filter = i
			})
		}
	}
	pageHeaderBar(pageHead{
		title:  i18n.T("Projects"),
		count:  count,
		search: &headSearch{key: "pj-search", value: &s.query, placeholder: i18n.T("Search projects")},
		tools: func(narrow bool) {
			if !narrow {
				headerSelect(ifStr(kind == "", i18n.T("All types"), projKindLabel(kind)), kind != "").Label(i18n.T("Type")).Menu(filter)
			}
			iconToggle(icons.List, s.cards == 0, tip(i18n.T("List"), "⌥1")).OnClick(func() {
				defer a.bump()
				s.cards = 0
			})
			iconToggle(galleryIcon, s.cards == 1, tip(i18n.T("Cards"), "⌥2")).OnClick(func() {
				defer a.bump()
				s.cards = 1
			})
		},
		more: func(m *ui.Menu) { m.Submenu(i18n.T("Type"), filter) },
		primary: func(narrow bool) {
			label := i18n.T("New")
			var b ui.Element
			if narrow {
				b = iconButton(icons.AddCircle, label)
			} else {
				b = primaryIconButton(icons.AddCircle, label).Label(label)
			}
			b.Menu(a.newProjectMenu)
		},
	})
	ui.Shortcut(ui.Alt, ui.Key1, func() {
		s.cards = 0
	})
	ui.Shortcut(ui.Alt, ui.Key2, func() {
		s.cards = 1
	})
	cols := cardCols(t, a.pageWidth()-gutterL(t)-gutterR(t))
	// One ui.List (perf review 11-02 H2): the samples on top, then the
	// rows, or the cards a row of cols a list row; only those in view are
	// built.
	head := func() {
		sectionTitleText(i18n.T("Samples")) // first: no room above it but the page's (bodyTop)
		a.templateCards(cols)               // projects_templates.go
		ui.Box().Style(style.Height(px(t, sp2)))
	}
	lead := func() {
		switch {
		case total == 0 && !s.loaded:
			ui.Row().Style(style.Justify(style.Center), style.Padding(px(t, sp5))).Children(func() { ui.Spinner().Label(i18n.T("Loading…")) })
		case total == 0:
			ghostRows(4, projectsIcon, i18n.T("No projects yet"),
				i18n.T("Start from a sample above, or make a story, an audiobook, a dub or a transcript: each shows here."))
		case len(items) == 0:
			ui.Column().Style(style.Padding(px(t, sp5)), style.Align(style.Center)).Children(func() {
				caption(i18n.T("No projects match."))
			})
		}
	}
	if total == 0 {
		items = nil
	}
	if s.cards == 1 {
		rows := (len(items) + cols - 1) / cols
		a.toolListPage(toolList{key: "pj-page-cards", head: head, lead: lead, n: rows,
			keyOf: func(i int) any { return i },
			row: func(i int) {
				a.projCards(items[i*cols:min(len(items), (i+1)*cols)], cols, i < rows-1)
			}})
	} else {
		narrow := a.toolNarrow()
		a.toolListPage(toolList{key: "pj-page", head: head, lead: lead, n: len(items),
			keyOf: func(i int) any { return items[i].key() },
			row:   func(i int) { a.projRow(items[i], true, narrow) }})
	}
	a.projConfirm()
}

// newProjectMenu is 「+ 新建」's menu: a kind of project to make.
func (a *app) newProjectMenu(m *ui.Menu) {
	m.Item(i18n.X("create", "New story")).OnClick(func() {
		defer a.bump()
		a.lfEntryNew("/stories")
	})
	m.Item(i18n.X("create", "New audiobook")).OnClick(func() {
		defer a.bump()
		a.lfEntryNew("/audiobook")
	})
	m.Item(i18n.T("New dub")).OnClick(func() {
		defer a.bump()
		a.navigate("/dub")
	})
	m.Item(i18n.T("New transcript")).OnClick(func() {
		defer a.bump()
		a.navigate("/transcripts")
	})
	m.Item(i18n.T("New isolation")).OnClick(func() {
		defer a.bump()
		a.navigate("/isolate")
	})
	m.Item(i18n.T("New music")).OnClick(func() {
		defer a.bump()
		a.navigate("/music")
	})
}

// projRow is a row: icon, title over its source, type, updated, length,
// status and ⋯; a click opens it.
func (a *app) projRow(it projItem, withType, narrow bool) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	s := &a.projects
	if s.renaming == it.key() {
		a.projRename(it)
		return
	}
	spec := listRowSpec{key: "pj-row-" + it.key(), label: it.title, del: func() { s.confirm, s.confirmOpen = it, true },
		menu: func(m *ui.Menu) { a.projMenuItems(m, it) }, menuTip: i18n.T("Project actions")}
	spec.onClick = func() {
		a.openProj(it)
		a.bump()
	}
	listRow(spec, func() {
		var bmp *ui.Bitmap
		if it.kind == projDub {
			bmp = a.coverBitmap(a.dubCovers[it.id])
		}
		listThumb(projKindIcon(it.kind), bmp)
		listTitle(it.title, it.sub)
		if !narrow {
			if withType { // a badge: a click filters by the type (thread #129)
				badgeCell("type", 88, func() {
					f := slices.Index(projFilters, it.kind)
					on := f > 0 && s.filter == f
					metaBadge(badgeSpec{key: "b-type", ic: icons.Tag, value: projKindLabel(it.kind), on: on, onClick: func() {
						if f > 0 {
							s.filter = ifInt(on, 0, f)
							a.bump()
						}
					}})
				})
			}
			a.agoCell(i18n.T("Updated"), it.updated, 112)
			metaCell(icons.ClockCircle, i18n.T("Length"), it.length, 104)
		}
		// Live (live.go): a running job's bar follows its progress.
		a.liveRegion(func() {
			it := a.projLive(it)
			col := k.Text2
			if it.failed {
				col = k.Danger
			}
			listStatus(it.status, it.running, it.frac, col, 130)
		})
	}, nil)
}

// projMenu is a card's ⋯.
func (a *app) projMenu(it projItem) {
	moreMenu(i18n.T("Project actions"), func(m *ui.Menu) { a.projMenuItems(m, it) })
}

// projMenuItems are a project's ⋯ items, its row's and its card's
// context menu too: Open, Rename, Duplicate, Delete.
func (a *app) projMenuItems(m *ui.Menu, it projItem) {
	s := &a.projects
	lf := (it.kind == projStory || it.kind == projBook) && !it.draft
	m.Item(i18n.T("Open")).OnClick(func() {
		defer a.bump()
		a.openProj(it)
	})
	if lf {
		m.Item(i18n.T("Rename")).OnClick(func() {
			s.renaming, s.renameText = it.key(), it.title
			a.bump()
		})
		m.Item(i18n.T("Duplicate")).OnClick(func() {
			a.duplicateProj(it)
			a.bump()
		})
	}
	m.Separator()
	m.Item(i18n.T("Delete")).OnClick(func() {
		defer a.bump()
		s.confirm, s.confirmOpen = it, true
	})
}

// projRename is a row being renamed: the name's field, Save, Cancel.
func (a *app) projRename(it projItem) {
	s := &a.projects
	listEditRow("pj-rename-"+it.key(), func() { listThumb(projKindIcon(it.kind), nil) }, func() {
		save := func() {
			if strings.TrimSpace(s.renameText) != "" {
				a.renameProject(it.id, s.renameText)
				s.renaming = ""
				a.bump()
			}
		}
		in := ui.TextInput(usePtr(a, &s.renameText)).OnSubmit(save)
		in.Key("rename").Label(i18n.T("Project name")).Style(style.Grow(1), style.MinWidth(0)).AutoFocus().OnShortcut(0, ui.KeyEscape, func() {
			s.renaming = ""
			a.bump()
		})
		ok := strings.TrimSpace(s.renameText) != ""
		ui.Button(i18n.T("Save name")).Key("rename-ok").Disabled(!ok).OnClick(save)
		ghostButton(i18n.T("Cancel")).Key("rename-cancel").OnClick(func() {
			s.renaming = ""
			a.bump()
		})
	})
}

// projCards are a row of cards in cols columns of one width (a list
// row; gap: space under it for the next).
func (a *app) projCards(items []projItem, cols int, gap bool) {
	c := ui.Current()
	t := c.Theme()
	bottom := float32(0)
	if gap {
		bottom = px(t, sp3)
	}
	ui.Column().Style(style.Padding(0, 0, bottom)).Children(func() { a.projCardRow(items, cols) })
}

// projCardRow is projCards' grid.
func (a *app) projCardRow(items []projItem, cols int) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	cardGrid("pj-cards", cols, func() {
		for _, it := range items {
			b := ui.ButtonBase().Key("pj-card-"+it.key()).Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start), style.Gap(px(t, sp2)), style.Padding(px(t, sp3)), style.Radius(px(t, radiusCard)), style.BorderWidth(1), style.BorderColor(k.Line), style.Background(k.Bg), style.MinWidth(0)).Label(it.title)
			b.Style(style.Hover(style.Background(k.Hover)))
			b.Children(func() {
				ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
					listThumb(projKindIcon(it.kind), nil)
					ui.Spacer()
					a.projMenu(it)
				})
				ui.Text(orDash(it.title)).Style(style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				meta := a.agoLabel(projKindLabel(it.kind), it.updated, it.length)
				ui.Text(meta).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text3), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				// Live (live.go): a running job's bar follows its progress.
				a.liveRegion(func() {
					it := a.projLive(it)
					col := k.Text2
					if it.failed {
						col = k.Danger
					}
					listStatus(it.status, it.running, it.frac, col, 160)
				})
			})
			cardMenu(b, func(m *ui.Menu) { a.projMenuItems(m, it) })
			b.OnClick(func() {
				defer a.bump()
				a.openProj(it)
			})
		}
	})
}

// projConfirm asks before a row's item is deleted.
func (a *app) projConfirm() {
	s := &a.projects
	if !s.confirmOpen {
		return
	}
	it := s.confirm
	body := i18n.T("This cannot be undone.")
	if it.kind == projStory || it.kind == projBook {
		body = i18n.T("Its finished renders and exported files are kept; its unfinished renders are deleted.")
	}
	ui.AlertDialog(usePtr(a, &s.confirmOpen), i18n.T("Delete “%s”?", it.title), body,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Delete"), Destructive: true, OnClick: func() {
			a.deleteProj(it)
			a.bump()
		}},
	)
}

// renameProject renames a story or a book.
func (a *app) renameProject(id, title string) {
	a.renameItem(store.LibraryItem{Source: "project", ID: id}, title)
}
