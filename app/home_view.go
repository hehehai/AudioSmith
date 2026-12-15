package main

// Home (/home, 0.5 F1, the start page; after ElevenLabs' Home): a big
// question, a composer that takes text, a file or a link and sends it to
// its tool (home_route.go), a row of tool tiles, and two tabs: Recent (the
// latest things made in every tool) and Samples (the sample projects, F6
// fills them). No banners.

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/store"
)

// homeState is the Home page's state.
type homeState struct{ homeUI homePage }

type homePage struct {
	text    string // the composer's text
	file    string // a file added or dropped ("" none): it goes before the text
	smart   bool   // 「智能分派」: the writing help picks the tool for text
	routing bool   // the writing help is picking
	focus   bool   // the composer takes the focus (the mic)
	send    bool   // Enter was pressed in the box: send in the next build
	// composing: an input method composes in the box (Enter is its own)
	composing bool
	tab       int  // 0 Recent, 1 Samples
	more      bool // the More tile's menu shows

	recent   []store.LibraryItem // the library's latest, for Recent
	readAt   time.Time           // when they were read
	reading  bool
	readFail bool
	// changed counts the library's changes (homeFollow), readGen the
	// count recent was read at.
	changed, readGen int

	ask     homeItem // the row the delete asks about (home_recent.go)
	askOpen bool
}

// homeRecentKinds are the library's categories Recent shows: what the
// tools make (voices and export records stay in their places).
var homeRecentKinds = []string{store.LibTake, store.LibMusic, store.LibDub, store.LibStory, store.LibAudiobook}

// homeItem is a row of Recent.
type homeItem struct {
	key, title, kind string
	icon             icons.Icon
	at               time.Time
	open             func()
	del              func() // deletes it (asked first: homeAsk); nil none
	delNote          string // the question's second line
}

// homePlaceholders are the composer's examples, in turn.
func homePlaceholders() []string {
	return []string{
		i18n.T("Narrate a product introduction…"),
		i18n.T("Dub this video into Chinese: drop it here or paste its link…"),
		i18n.T("Paste a chapter to read aloud…"),
		i18n.T("Drop a recording to turn into text…"),
	}
}

func (a *app) homePage() {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	h := c.Size().Get().Height
	a.homeReadRecent()
	if a.homeUI.stale() {
		a.refreshAfter(homeReadGap) // the change waits for the gap since the last read
	}
	// No title: the question is; ‹ › only.
	pageHeaderBar(pageHead{title: i18n.T("Home"), bare: true})
	top := px(t, sp8) + px(t, sp4)
	if h < px(t, 640) {
		top = px(t, sp2)
	}
	ui.ScrollView().Key("home").Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(top, gutterR(t), px(t, sp8), gutterL(t)), s.Align(s.Center)).Children(func() {
			// Home keeps its centred 720-DIP column (user, 11-01: not full width).
			ui.Column().Style(s.Width(px(t, 720)), s.MaxWidth(a.pageWidth()-gutterL(t)-gutterR(t)), s.Gap(px(t, sp5))).Children(func() {
				ui.Text(i18n.T("What would you like to create?")).Style(s.FontSize(px(t, 24)), s.FontWeight(600), s.TextAlign(s.Center), s.TextColor(k.Text))
				a.homeComposer()
				a.homeTiles()
				ui.Column().Key("home-lists").Style(s.Gap(px(t, sp3)), s.Margin(px(t, sp3), 0, 0)).Children(func() {
					underlineTabs(usePtr(a, &a.homeUI.tab), i18n.T("Recent"), i18n.T("Samples")).Label(i18n.T("Home"))
					if a.homeUI.tab == 0 {
						a.homeRecent()
					} else {
						a.homeSamples()
					}
				})
			})
		})
	})
}

// homeComposer is the composer: the text (or a file), then a row of "+",
// 「智能分派」 when the writing help is loaded, the mic and the submit.
func (a *app) homeComposer() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	hp := &a.homeUI
	over := ui.NewSignal(false)
	box := ui.Column().Key("home-composer").Style(
		s.Gap(px(t, sp2)),
		s.Radius(px(t, radiusCard)),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if over.Get() {
				return k.Accent
			}
			return k.Line
		}),
		s.Background(k.Bg),
		s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 10, Spread: 0, Color: s.RGBA(0, 0, 0, 0.05)}),
		s.Padding(px(t, sp3), px(t, sp3), px(t, sp2)),
	).OnFileDragOver(func(in bool) {
		over.Set(in)
	}).OnFileDrop(func(files []string) {
		over.Set(false)
		if len(files) > 0 {
			hp.file = files[0]
			a.bump()
		}
	})
	box.Children(func() {
		if hp.file != "" {
			a.homeFileChip()
		}
		ph := homePlaceholders()
		n := 0
		if a.win != nil { // in turn, every 4 s (tests keep the first)
			n = int(time.Now().Unix()/4) % len(ph)
			// Only while it shows, in the window in front: an idle Home
			// built itself again every 4 s (perf review 11-02 H1).
			if hp.text == "" && hp.file == "" && a.win.IsVisible() && a.win.IsFocused() {
				a.refreshAfter(4 * time.Second)
			}
		}
		if hp.file != "" {
			ph[n] = i18n.T("Add a note, or send the file as it is…")
		}
		if hp.send { // Enter in the box (below), before the box takes the text again
			hp.send = false
			a.homeSubmit()
		}
		in := keepTextAreaCaret(a, &hp.text, ui.TextAreaBase(usePtr(a, &hp.text)).Lines(2, 8).Placeholder(ph[n]))
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || (k.Mods != 0 && k.Mods != ui.Cmd) || in.Composing() {
				return false
			}
			hp.text = k.Text()
			a.homeSubmit()
			a.bump()
			return true
		})
		inEl := in.Key("home-text").Label(i18n.T("What to create")).Style(s.Padding(px(t, 4)))
		if hp.focus {
			hp.focus = false
			inEl.AutoFocus()
		}
		ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center)).Children(func() {
			iconButton(icons.Add, i18n.T("Add a file: a video, a recording, a text or an ebook")).OnClick(func() {
				defer a.bump()
				a.homeChooseFile()
			})
			if a.homeSmartReady() {
				on := hp.smart
				b := ghostBase().Style(s.Gap(px(t, 4)), s.Align(s.Center), s.Padding(px(t, 3), px(t, sp2)), s.Radius(px(t, 12)), s.BorderWidth(1), s.BorderColor(k.Line)).
					Label(i18n.T("Smart routing")).Tooltip(i18n.T("The writing help picks the tool for your text: Text to speech, Stories or Audiobook.")).Checked(on)
				if on {
					b.Style(s.Background(k.Pressed))
				}
				b.Children(func() {
					ui.Icon(icons.Stars.Get(on)).Style(s.Width(px(t, 13)), s.Height(px(t, 13)), s.TextColor(k.Text2))
					ui.Text(i18n.T("Smart routing")).Style(s.FontSize(px(t, fsCaption)), s.SingleLine(true))
				})
				b.OnClick(func() {
					defer a.bump()
					hp.smart = !hp.smart
				})
			}
			ui.Spacer()
			if hp.routing {
				ui.Spinner().Style(s.Width(px(t, 16)), s.Height(px(t, 16)))
				caption(i18n.T("Choosing a tool…")).Style(s.SingleLine(true))
			}
			if strings.TrimSpace(hp.text) != "" && !hp.routing {
				ui.Text(i18n.T("↩ send · ⇧↩ new line")).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			}
			iconButton(micIcon, i18n.T("Dictate into the box")).OnClick(func() {
				defer a.bump()
				hp.focus = true // the text goes where the focus is
				a.dictToggle()
			})
			ready := (strings.TrimSpace(hp.text) != "" || hp.file != "") && !hp.routing
			submitButton(tip(i18n.T("Start"), "↩"), ready).Tooltip(i18n.T("Send: Enter · New line: Shift-Enter")).OnClick(func() {
				defer a.bump()
				a.homeSubmit()
			})
		})
	})
}

// homeFileChip is the file the composer holds: its name, the tool it
// goes to, and × to take it out.
func (a *app) homeFileChip() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	hp := &a.homeUI
	dest := homeFileDest(hp.file)
	ui.Row().Key("home-file").Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Padding(px(t, 4), px(t, 4), px(t, 4), px(t, sp2)), s.Radius(px(t, radiusControl)), s.Background(k.Subtle)).Children(func() {
		ui.Icon(icons.FileText.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text2), s.NoShrink(true))
		ui.Text(filepath.Base(hp.file)).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1))
		to := i18n.T("No tool takes this file")
		switch dest {
		case homeDub:
			to = "→ " + pageTitle("/dub")
		case homeTranscribe:
			to = "→ " + pageTitle("/transcripts")
		case homeAudiobook:
			to = "→ " + pageTitle("/audiobook")
		}
		ui.Text(to).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
		ui.Spacer()
		iconButton(icons.Close, i18n.T("Remove the file")).OnClick(func() {
			defer a.bump()
			hp.file = ""
		})
	})
}

// homeChooseFile asks for a file for the composer.
func (a *app) homeChooseFile() {
	exts := slices.Concat(homeVideoExts, homeAudioExts, homeBookExts)
	a.openFile(mygo.OpenDialogOptions{Title: i18n.T("Add a file"), Filters: fileTypes(i18n.T("Video, audio, text or ebook"), exts...)},
		func(p string) { a.homeUI.file = p })
}

// homeTile is a tile of the tool row.
type homeTile struct {
	key, label string
	icon       icons.Icon
	open       func()
}

const homeTilesPerRow = 7

// homeTileCols returns how many tool tiles fit per row, capped at 7 so the
// default desktop grid lays out as 7 + 3 and narrower windows adapt without
// overflowing.
func homeTileCols(avail, tileW, gap float32) int {
	if tileW <= 0 {
		return homeTilesPerRow
	}
	n := int((avail + gap) / (tileW + gap))
	return min(homeTilesPerRow, max(n, 2))
}

// homeTiles is the tool grid under the composer: 7 + 3 on desktop,
// left-aligned within the grid and responsive on narrow windows.
func (a *app) homeTiles() {
	c := ui.Current()
	t := curTheme(c)
	tiles := []homeTile{
		{"speech", i18n.X("tile", "Speech"), studioIcon, func() { a.navigate("/studio") }},
		{"clone", i18n.X("tile", "Clone"), cloneIcon, func() { a.startClone("") }},
		{"design", i18n.X("tile", "Design"), designIcon, a.startDesign},
		{"stories", i18n.X("tile", "Stories"), storiesIcon, func() { a.navigate("/stories") }},
		{"audiobook", i18n.X("tile", "Audiobook"), audiobookIcon, func() { a.navigate("/audiobook") }},
		{"dub", i18n.X("tile", "Dub"), dubIcon, func() { a.navigate("/dub") }},
		{"transcribe", i18n.X("tile", "Transcribe"), transcribeIcon, func() { a.navigate("/transcripts") }},
		{"isolate", i18n.X("tile", "Isolate"), isolateIcon, func() { a.navigate("/isolate") }},
		{"music", i18n.X("tile", "Music"), musicIcon, func() { a.navigate("/music") }},
	}
	tileW, gap := px(t, 64), px(t, sp3)
	avail := min(px(t, 720), max(a.pageWidth()-gutterL(t)-gutterR(t), tileW))
	cols := homeTileCols(avail, tileW, gap)
	gridW := min(avail, float32(cols)*tileW+float32(cols-1)*gap)
	renderMore := func() {
		more := toolTile(icons.MenuDots, i18n.X("tile", "More"))
		more.OnClick(func() {
			defer a.bump()
			a.homeUI.more = !a.homeUI.more
		})
		ui.Popover(more, usePtr(a, &a.homeUI.more), func(_ ui.Element) { a.moreMenu(&a.homeUI.more) })
	}
	renderRow := func(key string, row []homeTile, withMore bool) {
		ui.Row().Key(key).Style(s.Wrap(true), s.Justify(s.Start), s.GapX(gap), s.GapY(gap)).Children(func() {
			for _, tl := range row {
				tl := tl
				toolTile(tl.icon, tl.label).OnClick(func() {
					defer a.bump()
					tl.open()
				})
			}
			if withMore {
				renderMore()
			}
		})
	}
	total := len(tiles) + 1 // + More
	ui.Column().Key("home-tiles").Style(s.Align(s.Center)).Children(func() {
		ui.Column().Key("home-tiles-grid").Style(s.Width(gridW), s.Gap(gap), s.Align(s.Start)).Children(func() {
			for start, rowIdx := 0, 1; start < total; start, rowIdx = start+cols, rowIdx+1 {
				end := min(start+cols, total)
				tileEnd := min(end, len(tiles))
				renderRow("home-tiles-row-"+strconv.Itoa(rowIdx), tiles[start:tileEnd], end == total)
			}
		})
	})
}

// homeReadRecent reads the library's latest items in the background
// while Home shows: once, then when the library changed (homeFollow), at
// most every homeReadGap, and every homeReadMax for what no event says.
func (a *app) homeReadRecent() {
	hp := &a.homeUI
	if hp.reading || a.lib == nil || a.lib.svc.Library == nil {
		return
	}
	since := time.Since(hp.readAt)
	if !hp.readAt.IsZero() && since < homeReadMax && !(hp.stale() && since >= homeReadGap) {
		return
	}
	hp.reading = true
	gen := hp.changed
	lib := a.lib.svc.Library
	a.background(func() {
		items, err := lib.Search(context.Background(), store.LibraryQuery{Limit: 60})
		a.post(func() {
			hp.reading, hp.readAt, hp.readFail = false, time.Now(), err != nil
			if err == nil {
				hp.recent, hp.readGen = items, gen
			}
		})
	})
}

// homeItems are Recent's rows: the library's latest (takes, dubs, stories,
// books and their renders) and the transcripts, newest first, at most n.
func (a *app) homeItems(n int) []homeItem {
	var out []homeItem
	for _, it := range a.homeUI.recent {
		if !slices.Contains(homeRecentKinds, it.Category) || it.Source == "export" || it.Source == "voice" {
			continue
		}
		it := it
		title := it.Title
		if it.Source == "render" { // a draft's render: its first words (render_titles.go)
			title = a.renderTitle(it.ID, it.Title)
		}
		del, note := a.homeLibDelete(it, title)
		out = append(out, homeItem{key: libKey(it), title: title, kind: itemKind(it), icon: itemIcon(it), at: it.Updated, open: func() {
			if it.Source == "take" {
				if it.Category == store.LibMusic {
					if tk := a.findTake(it.ID); tk != nil {
						a.reuseMusic(tk)
					} else {
						a.navigate("/music")
					}
					return
				}
				a.navigate("/studio")
			}
			a.openItem(it)
		}, del: del, delNote: note})
	}
	for _, tr := range a.trList {
		if tr.Source == core.SourceDictation {
			continue
		}
		id := tr.ID
		out = append(out, homeItem{key: "tr:" + id, title: transcriptTitle(tr), kind: i18n.T("Transcript"), icon: transcribeIcon, at: tr.CreatedAt, open: func() {
			a.selectTranscript(id)
		}, del: func() { a.deleteTranscript(id) }})
	}
	for _, x := range a.isoList { // the Voice isolator's (F2)
		id := x.ID
		out = append(out, homeItem{key: "iso:" + id, title: x.Title, kind: i18n.T("Voice isolator"), icon: isolateIcon, at: x.CreatedAt, open: func() {
			a.navigate("/isolate/" + id)
		}, del: func() { a.isoDelete(id, true) }})
	}
	slices.SortStableFunc(out, func(x, y homeItem) int { return y.at.Compare(x.at) })
	return out[:min(n, len(out))]
}

// homeRecent is the Recent tab: rows that open the item, or ghost rows.
func (a *app) homeRecent() {
	items := a.homeItems(8)
	if len(items) == 0 {
		ghostRows(4, icons.History, i18n.T("Nothing made yet"), i18n.T("What you make in any tool shows here: speech, dubs, transcripts, stories and books."))
		return
	}
	hp := &a.homeUI
	ui.Column().Key("home-recent").Children(func() {
		for _, it := range items {
			spec := listRowSpec{key: "recent-" + it.key, label: it.title, menuTip: i18n.T("Item actions"), menu: func(m *ui.Menu) {
				m.Item(i18n.T("Open")).OnClick(func() {
					defer a.bump()
					it.open()
				})
				if it.del != nil {
					m.Separator()
					m.Item(i18n.T("Delete")).OnClick(func // asks first, as Delete on the row does
					() {
						defer a.bump()
						hp.ask, hp.askOpen = it, true
					})
				}
			}}
			if it.del != nil {
				spec.del = func() { hp.ask, hp.askOpen = it, true }
			}
			spec.onClick = it.open
			listRow(spec, func() {
				listThumb(it.icon, nil)
				listTitle(it.title, it.kind)
				a.agoCell(i18n.T("Updated"), it.at, 120)
			}, nil)
		}
	})
	a.homeAsk()
}

// homeSamples is the Samples tab: the samples to start from
// (projects_templates.go, as on Projects).
func (a *app) homeSamples() {
	c := ui.Current()
	t := curTheme(c)
	a.templateCards(cardCols(t, min(px(t, 720), a.pageWidth()-gutterL(t)-gutterR(t))))
}
