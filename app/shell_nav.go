package main

// The sidebar's layouts (M7a, the ActNow family's window layout; 0.5 F1's
// organisation): the full sidebar, resizable, whose width and closed
// sections the settings remember, and the icon rail (Settings → General →
// Appearance, or the ▯ button) that keeps only the icons; then the full
// sidebar itself: the places (Home, Voices, Projects, Assets), the tools
// (a section that folds) with "··· More" (a menu of Workflows, Batch and
// Calls), and at its foot the update line, Developers, Settings and the
// tasks bell (shell_bell.go). Its top is the search (shell_search.go).
// Its pages are in shell_pages.go. There is no bar over the pages: each
// page's header is its own (ui_page_header.go).

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// railWidth is the icon rail's width, DIPs at 100 %.
const railWidth = 52

// navState is the sidebar's view state.
type navState struct {
	navOpen    map[string]*bool // sections: open or closed
	sideW      float32          // the sidebar's width, DIPs at the theme's scale
	sideWScale float32          // the px factor sideW was computed at
	sideWAt    time.Time        // when the user last resized it (saved after a pause)
	// moreExpanded unfolds More's tools in the sidebar under 「··· 更多」,
	// which then reads 「收起」 (user, 11-01: a fold, not a menu);
	// moreAutoFor is the More page it unfolded for by itself.
	moreExpanded bool
	moreAutoFor  string
	railMore     bool   // … from the icon rail
	voicesTab    string // the Voices tab shown last: "discover", "mine" (voices_pages.go)
	sideSearchState
}

func (a *app) railMode() bool { return a.prefs.Appearance.Rail }

func (a *app) setRail(on bool) {
	a.updateSettings(func(s *settings.Settings) { s.Appearance.Rail = on })
}

// sectionOpen is the open state of a sidebar section, kept in the
// settings when the user closes it.
func (a *app) sectionOpen(id string) *bool {
	if a.navOpen == nil {
		a.navOpen = map[string]*bool{}
	}
	p, ok := a.navOpen[id]
	if !ok {
		open := !slices.Contains(a.prefs.Appearance.ClosedSections, id)
		p = &open
		a.navOpen[id] = p
	}
	return p
}

// saveClosedSections saves the sections the user closed or opened.
func (a *app) saveClosedSections() {
	var closed []string
	for _, g := range navGroups {
		if p, ok := a.navOpen[g.id]; ok && !*p && g.id != "" {
			closed = append(closed, g.id)
		}
	}
	if slices.Equal(closed, a.prefs.Appearance.ClosedSections) {
		return
	}
	a.updateSettings(func(s *settings.Settings) { s.Appearance.ClosedSections = closed })
}

// sidebarFrame lays out the sidebar and the page in a single persistent
// Row so toggling between the icon rail and the resizable full sidebar
// smoothly animates the sidebar pane's width without ever unmounting or
// rebuilding the page on the right.
func (a *app) sidebarFrame(page func()) {
	c := ui.Current()
	// The grounds follow the theme (the system's appearance as it
	// changes) without building the frame again.
	ground := func(pick func(*tokens) style.Color) func() style.Color {
		return func() style.Color { return pick(tok(c.Theme())) }
	}
	sideBg := ground(func(k *tokens) style.Color { return k.Sidebar })
	pageBg := ground(func(k *tokens) style.Color { return k.Bg })
	line := ground(func(k *tokens) style.Color { return k.Line })
	isRail := ui.NewMemo(func() bool {
		_ = a.rev.Get()
		_ = c.Size().Get()
		return a.railMode()
	})
	syncSideW := func(t *ui.Theme) float32 {
		scale := px(t, 1)
		if a.sideW == 0 || a.sideWScale != scale {
			w := a.prefs.Appearance.SidebarWidth
			if w == 0 {
				w = sidebarWidth
			}
			a.sideW, a.sideWScale = px(t, float32(w)), scale
		}
		return a.sideW
	}
	syncSideW(ui.Untrack(c.Theme))
	sideSig := usePtr(a, &a.sideW)
	hovered := ui.NewSignal(false)
	dragging := ui.NewSignal(false)
	var dragStartW, dragStartX float32

	// Keep a.sideW in sync with UI scale changes.
	ui.Watch(func() float32 { return px(c.Theme(), 1) }, func(_, _ float32) {
		prev := a.sideW
		if w := syncSideW(ui.Untrack(c.Theme)); w != prev {
			sideSig.Set(w)
		}
	})
	// Update headerInset before page rebuilds see it: when the icon rail
	// is narrower than the macOS traffic lights, page headers shift right.
	ui.Effect(func() {
		t := c.Theme()
		if isRail.Get() {
			headerInset = max(0, c.TitleBar().Get().Left-px(t, railWidth)-px(t, sp6)+px(t, sp3))
		} else {
			headerInset = 0
		}
	})

	saveSidebarWidth := func(scale float32) {
		if !a.sideWAt.IsZero() && time.Since(a.sideWAt) >= 500*time.Millisecond {
			a.sideWAt = time.Time{}
			sw := float64(a.sideW / scale)
			if sw != a.prefs.Appearance.SidebarWidth {
				a.updateSettings(func(s *settings.Settings) { s.Appearance.SidebarWidth = sw })
			}
		}
	}

	ui.Row().Key("sidebar-frame").Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		ui.Column().Key("sidebar-pane").Style(
			style.Width(func() float32 {
				t := c.Theme()
				if isRail.Get() {
					return px(t, railWidth)
				}
				return sideSig.Get()
			}),
			style.NoShrink(true),
			style.Overflow(style.Clip),
			style.Background(sideBg),
			style.Dynamic(func() style.Attr {
				_ = a.rev.Get()
				if dragging.Get() || motionOff(a) {
					return ui.Animate(nil)
				}
				return ui.Animate(sidebarWidthTransition)
			}),
		).Children(func() {
			ui.Dynamic(func() {
				if isRail.Get() {
					ui.Column().Key("sidebar-rail-body").Style(style.Grow(1), style.MinHeight(0), sidebarContentMotion(a)).Children(func() {
						ui.Dynamic(func() {
							_ = a.rev.Get()
							if a.uiCtx != c {
								return
							}
							a.navRail()
						})
					})
					return
				}
				ui.Column().Key("sidebar-full-body").Style(
					style.Grow(1),
					style.MinHeight(0),
					style.MinWidth(func() float32 { return sideSig.Get() }),
					sidebarContentMotion(a),
				).Children(func() {
					ui.Dynamic(func() {
						_ = a.rev.Get()
						t := c.Theme()
						if a.uiCtx != c {
							return
						}
						a.saveClosedSections()
						saveSidebarWidth(px(t, 1))
						a.sidebar()
					})
				})
			})
		})

		ui.Box().Key("sidebar-divider").Style(
			style.Width(1),
			style.NoShrink(true),
			style.Background(func() style.Color {
				if !isRail.Get() && (hovered.Get() || dragging.Get()) {
					return style.Palette.Accent
				}
				return line()
			}),
		).Children(func() {
			ui.Show(func() bool { return !isRail.Get() }, func() {
				ui.OnCleanup(func() {
					hovered.Set(false)
					dragging.Set(false)
				})
				grip := ui.Box().Key("sidebar-divider-grip").
					Role(ui.RoleSplitter).
					Label("Divider").
					Style(
						style.Position(style.Absolute),
						style.Left(-2.5),
						style.Width(6),
						style.Top(0),
						style.Bottom(0),
						style.Cursor(style.CursorResizeEW),
					)
				grip.OnHover(func(in bool) { hovered.Set(in) })
				grip.OnPointer(func(ev ui.PointerEvent) {
					if ev.Button != 0 && (ev.Kind == ui.PointerPress || ev.Kind == ui.PointerMove) {
						return
					}
					t := c.Theme()
					lo, hi := px(t, settings.MinSidebarWidth), px(t, settings.MaxSidebarWidth)
					scale := px(t, 1)
					switch ev.Kind {
					case ui.PointerPress:
						dragStartW = a.sideW
						dragStartX = ev.Window.X
						dragging.Set(true)
					case ui.PointerMove:
						if !dragging.Peek() {
							return
						}
						w := min(max(dragStartW+(ev.Window.X-dragStartX), lo), hi)
						if w == a.sideW {
							return
						}
						a.sideW = w
						sideSig.Set(w)
						a.sideWAt = time.Now()
						afterShown(600*time.Millisecond, func() { saveSidebarWidth(scale) })
					case ui.PointerRelease, ui.PointerCancel:
						dragging.Set(false)
					}
				})
			})
		})

		ui.Column().Key("sidebar-page").Style(style.Grow(1), style.MinWidth(0), style.Background(pageBg)).Children(page)
	})
}

// navRail is the sidebar as a column of icons; their titles show as
// tooltips, a badge as a dot. The foot's icons stand under the pages.
func (a *app) navRail() {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	if bar := c.TitleBar().Get(); bar.Left > 0 { // the rail is built again as it changes
		// The traffic lights sit at the top of the rail: the button goes
		// under them, in a row of its own.
		ui.Box().Style(style.Height(titleBarHeight), style.NoShrink(true)).DragWindow()
		ui.Row().Style(style.NoShrink(true), style.Justify(style.Center)).Children(func() {
			iconButtonBelow(icons.SidebarMinimalistic, i18n.T("Show the sidebar")).OnClick(func() {
				defer a.bump()
				a.setRail(false)
			})
		})
	} else {
		ui.Row().Style(style.Height(titleBarHeight), style.NoShrink(true), style.Align(style.End), style.Justify(style.Center), style.Padding(0, 0, px(t, sp1), 0)).DragWindow().Children(func() {
			iconButtonBelow(icons.SidebarMinimalistic, i18n.T("Show the sidebar")).OnClick(func() {
				defer a.bump()
				a.setRail(false)
			})
		})
	}
	scrollView(a, "nav-rail").Style(style.Grow(1)).Children(func() {
		ui.Column().Style(style.Align(style.Center), style.Gap(px(t, 2)), style.Padding(px(t, sp1), 0)).Children(func() {
			a.railSearch() // shell_search.go
			ui.Box().Style(style.Height(px(t, 4)), style.NoShrink(true))
			for gi, g := range navGroups {
				if gi > 0 {
					ui.Box().Style(style.Height(1), style.Width(px(t, 20)), style.Background(k.Line), style.Margin(px(t, 6), 0))
				}
				for _, p := range g.pages {
					a.railItem(p.path, p.icon, pageTitle(p.path))
				}
			}
			more := ui.Box().Key("rail-more-box").Children(func() {
				a.railButton("rail/more", icons.MenuDots, i18n.T("More"), i18n.T("More tools"), isMorePage(a.nav) || a.railMore, a.moreBadge(), func() {
					a.railMore = !a.railMore
					a.bump()
				})
			})
			sidePopover(more, usePtr(a, &a.railMore), func() { a.moreMenu(&a.railMore) })
		})
	})
	ui.Column().Style(style.Align(style.Center), style.Gap(px(t, 2)), style.Padding(px(t, 6), 0, px(t, 10))).Children(func() {
		a.updateRailButton() // updates_view.go
		for _, p := range footPages {
			a.railItem(p.path, p.icon, pageTitle(p.path))
		}
		a.railButton("rail/settings", icons.Settings, i18n.T("Settings"), tip(i18n.T("Settings"), "⌘,"), a.settingsOpen, "", func() { a.navigate("/settings") })
		a.tasksBell(true) // shell_bell.go
	})
}

// railItem is a page's icon in the rail.
func (a *app) railItem(path string, ic icons.Icon, title string) {
	tip := title
	if k := pageKeys(path); k != "" {
		tip += " (" + k + ")"
	}
	selected := !a.settingsOpen && a.nav == path
	a.railButton("rail"+path, ic, title, tip, selected, a.navBadge(path), func() { a.navigate(path) })
}

// railButton is a button of the rail: Bold on the pressed face while
// selected, a dot for a badge.
func (a *app) railButton(key string, ic icons.Icon, label, tip string, selected bool, badge string, click func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := ui.ButtonBase().Key(key).Style(
		style.Width(px(t, 36)),
		style.Height(px(t, 32)),
		style.Radius(px(t, radiusControl)),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Hover(style.Background(k.Hover)),
	).Tooltip(tip).Label(label)
	if selected {
		b.Style(style.Background(k.Pressed), style.Hover(style.Background(k.Pressed)))
	}
	b.Children(func() {
		col := k.Text2
		if selected {
			col = k.Text
		}
		ui.Icon(ic.Get(selected)).Style(style.Width(px(t, 18)), style.Height(px(t, 18)), style.TextColor(col))
		if badge != "" {
			ui.Box().Style(style.Position(style.Absolute), style.Top(px(t, 4)), style.Right(px(t, 5)), style.Width(px(t, 7)), style.Height(px(t, 7)), style.Radius(px(t, 4)), style.Background(k.Accent))
		}
	})
	b.OnClick(func() {
		defer a.bump()
		click()
	})
}

// syncNav makes the sidebar follow the router (Back, deep links, ⌘1…),
// but not undo a choice in the sidebar the router has not seen yet; once
// the Settings dialog closes, its item gives the choice back to the page.
func (a *app) syncNav(path string) {
	if p := navKey(path); p != a.navShown || (a.nav == "/settings" && !a.settingsOpen) {
		a.nav, a.navShown = p, p
	}
	switch {
	case isMorePage(a.nav) && a.moreAutoFor != a.nav:
		a.moreExpanded, a.moreAutoFor = true, a.nav
	case !isMorePage(a.nav):
		a.moreAutoFor = ""
	}
	if path == "/developers" || strings.HasPrefix(path, "/developers/") {
		if a.integNavPath != path {
			a.integNavPath = path
			a.refreshIntegStatus(false)
		}
	} else {
		a.integNavPath = ""
	}
}

func (a *app) sidebar() {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	ui.Row().Style(style.Height(titleBarHeight), style.NoShrink(true), style.Align(style.Center), style.Justify(style.End), style.Padding(0, px(t, sp2), 0, 0)).DragWindow().Children(func() {
		iconButtonBelow(icons.SidebarMinimalistic, i18n.T("Show icons only")).OnClick(func() {
			defer a.bump()
			a.setRail(true)
		})
	})
	a.sideSearch() // shell_search.go
	item := func(p navPage, badge string) ui.Element {
		sel := p.path == a.nav && !a.settingsOpen || p.path == "/settings" && a.settingsOpen
		it := navItem(p.path, p.icon.Get(sel), pageTitle(p.path), sel)
		if !sel {
			it.Style(style.TextColor(k.G[8]))
		}
		if keys := pageKeys(p.path); keys != "" {
			it.Tooltip(tip(pageTitle(p.path), keys))
		}
		if badge != "" {
			it.Children(func() { ui.Badge(badge) })
		}
		return it
	}
	navSig := usePtr(a, &a.nav)
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Sidebar(navSig, func() {
			for _, g := range navGroups {
				if g.id == "" {
					for _, p := range g.pages {
						item(p, a.navBadge(p.path))
					}
					continue
				}
				open := a.sectionOpen(g.id)
				openSig := usePtr(a, open)
				initCollapseState(openSig)
				ui.SidebarSection(groupTitle(g.id), openSig, func() {
					ui.Column().Key("nav-sec-body-"+g.id).Style(style.Gap(px(t, 2)), style.NoShrink(true), collapseMotion(a, openSig)).Children(func() {
						for _, p := range g.pages {
							item(p, a.navBadge(p.path))
						}
						a.moreFold(item)
					})
				}).Key("nav-"+g.id).
					// MyGo 1.0 pads a section after the first by 12 above: 0.10's had none.
					Style(style.Padding(0), style.Margin(px(t, 14), 0, 0, 0))
			}
		}).Style(style.Grow(1), style.MinHeight(0), style.Background(style.Transparent), style.Padding(0, px(t, 10), px(t, sp4))).Label(i18n.T("Sections")).OnChange(func() {
			a.pullPtr(&a.nav)
			if a.nav == "/more" {
				// Toggle More reactively via its signal so ui.Show plays its
				// enter/exit collapse transition without rebuilding the sidebar.
				a.moreExpanded = !a.moreExpanded
				usePtr(a, &a.moreExpanded).Set(a.moreExpanded)
				a.nav = a.navShown
				navSig.Set(a.navShown)
				return
			}
			defer a.bump()
			a.navClicked()
		})
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(px(t, 20)), ui.GradientFill(ui.LinearGradient{From: k.Sidebar.Alpha(0), To: k.Sidebar, Angle: 180})).PassThrough(true)
	})
	ui.Column().Style(style.NoShrink(true), style.Gap(px(t, sp1)), style.Padding(px(t, sp1), 0, px(t, 6))).Children(func() {
		ui.Column().Style(style.Padding(0, px(t, 10))).Children(func() {
			a.updateEntry()
		})
		ui.Row().Key("nav-foot").Style(style.Gap(px(t, 4)), style.Align(style.Center), style.Padding(0, px(t, 10))).Role(ui.RoleGroup).Label(i18n.T("Developers and Settings")).Children(func() {
			a.railButton("foot/settings", icons.Settings, i18n.T("Settings"), tip(i18n.T("Settings"), "⌘,"), a.settingsOpen, "", func() {
				a.openPage("/settings")
			})
			for _, p := range footPages {
				path := p.path
				title := pageTitle(path)
				tTip := title
				if keys := pageKeys(path); keys != "" {
					tTip = tip(title, keys)
				}
				a.railButton("foot"+path, p.icon, title, tTip, !a.settingsOpen && a.nav == path, a.navBadge(path), func() {
					a.openPage(path)
				})
			}
			ui.Spacer()
			a.tasksBell(false)
		})
	})
}

// navClicked follows a click in the sidebar: a page, More's menu, the
// Voices tab shown last, or Settings.
func (a *app) navClicked() {
	switch a.nav {
	case "/more":
		a.moreExpanded = !a.moreExpanded
		a.nav = a.navShown // the page shown stays chosen
		a.bump()
	default:
		a.openPage(a.nav)
	}
}

// openPage opens a page the user picked by name (the sidebar, ⌘1–8, the
// Go menu, the palette): Voices opens the tab its rule chooses
// (voicesTabPath), where navigate's old-path alias always opens Mine.
func (a *app) openPage(path string) {
	if path == "/voices" {
		path = "/voices/" + a.voicesTabPath()
	}
	a.navigate(path)
}

// moreBadge is the badge of "··· More": its pages' (a running batch, a
// live call), the first there is.
func (a *app) moreBadge() string {
	for _, p := range morePages {
		if b := a.navBadge(p.path); b != "" {
			return b
		}
	}
	return ""
}

// moreMenu is "··· More"'s menu: the tools the sidebar does not list,
// each with its icon, title and what it does; open closes it.
func (a *app) moreMenu(open *bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	about := map[string]string{
		"/align":     i18n.T("Align audio and text for word-level timestamps"),
		"/workflows": i18n.T("Chain steps: transcribe, translate, speak, export"),
		"/batch":     i18n.T("Dub many videos in one go"),
		"/calls":     i18n.T("Phone calls in a voice, through Twilio"),
	}
	ui.Column().Style(style.Width(px(t, 280)), style.Gap(px(t, 2)), style.Padding(px(t, 4))).Role(ui.RoleList).Label(i18n.T("More tools")).Children(func() {
		ui.Text(i18n.T("More tools")).Style(style.FontSize(px(t, fsMicro)), style.FontWeight(600), style.TextColor(k.Text3), style.Padding(px(t, 4), px(t, sp2)))
		for _, p := range morePages {
			title := pageTitle(p.path)
			row := ui.ButtonBase().Key("more"+p.path).Style(
				style.Gap(px(t, sp3)),
				style.Align(style.Center),
				style.Padding(px(t, 7), px(t, sp2)),
				style.Radius(px(t, radiusControl)),
				style.Hover(style.Background(k.Hover)),
			).Label(title)
			row.Children(func() {
				ui.Box().Style(style.Width(px(t, 30)), style.Height(px(t, 30)), style.Radius(px(t, radiusControl)), style.BorderWidth(1), style.BorderColor(k.Line), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Icon(p.icon.Linear).Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.TextColor(k.Text))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 1))).Children(func() {
					ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
						ui.Text(title).Style(style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
						if b := a.navBadge(p.path); b != "" {
							ui.Badge(b)
						}
					})
					ui.Text(about[p.path]).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				})
			})
			row.OnClick(func() {
				defer a.bump()
				*open = false
				a.navigate(p.path)
			})
		}
	})
}

// unreadNotices is how many notifications are unread (the bell's dot).
func (a *app) unreadNotices() int {
	n := 0
	for _, x := range a.notices {
		if !x.Read {
			n++
		}
	}
	return n
}

// navItem is a sidebar item: its icon in the secondary grey, the chosen
// page's in the text colour on the pressed grey, focused or not, hovered
// or not. MyGo 1.0 draws a SidebarItem's icon in the accent, the chosen
// one's in the accent's text colour (white) while the sidebar has the
// focus, with an accent ground under the pointer: 0.10 had a theme of the
// sidebar's own around the items for that (lost in the migration).
func navItem(id string, icon *ui.SVG, label string, chosen bool) ui.Element {
	t := curTheme(ui.Current())
	k := tok(t)
	it := ui.SidebarItem(id, icon, label).Style(style.Radius(px(t, radiusTag)), style.Padding(px(t, 5), px(t, sp2)))
	if chosen {
		return it.IconColor(k.Text).Style(style.Background(k.Pressed), style.FontWeight(600), style.TextColor(k.Text),
			style.Hover(style.Background(k.Pressed)), style.Pressed(style.Background(k.Pressed)))
	}
	return it.IconColor(k.Text2).Style(style.Background(style.Transparent), style.Hover(style.Background(k.G[2])), style.Pressed(style.Background(k.G[3])))
}
