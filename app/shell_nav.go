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

// sidebarChromeKey rebuilds the sidebar skeleton only when locale,
// appearance, or UI scale changes — never on routine a.rev bumps.
type sidebarChromeKey struct {
	locale string
	dark   bool
	scale  float32
}

// navSelKey rebuilds the ui.Sidebar items only when the active nav item
// or Settings dialog state changes (so progress/status/log bumps never
// tear down SidebarItem nodes mid-click).
type navSelKey struct {
	nav      string
	settings bool
}

// railMode reports whether the icon rail is active.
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
	chromeKey := ui.NewMemo(func() sidebarChromeKey {
		_ = a.rev.Get()
		t := c.Theme()
		return sidebarChromeKey{locale: i18n.Locale(), dark: t.Dark, scale: px(t, 1)}
	})
	ui.Effect(func() {
		_ = a.rev.Get()
		if a.uiCtx != c || isRail.Get() {
			return
		}
		a.saveClosedSections()
		saveSidebarWidth(px(ui.Untrack(c.Theme), 1))
	})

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
							_ = chromeKey.Get()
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
						_ = chromeKey.Get()
						if a.uiCtx != c {
							return
						}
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
	t := curTheme(c)
	k := tok(t)
	hasTraffic := ui.NewMemo(func() bool { return c.TitleBar().Get().Left > 0 })
	ui.Dynamic(func() {
		if hasTraffic.Get() {
			// The traffic lights sit at the top of the rail: the button goes
			// under them, in a row of its own.
			ui.Box().Style(style.Height(titleBarHeight), style.NoShrink(true)).DragWindow()
			ui.Row().Style(style.NoShrink(true), style.Justify(style.Center)).Children(func() {
				iconButtonBelow(icons.SidebarMinimalistic, i18n.T("Show the sidebar")).OnClick(func() {
					defer a.bump()
					a.setRail(false)
				})
			})
			return
		}
		ui.Row().Style(style.Height(titleBarHeight), style.NoShrink(true), style.Align(style.End), style.Justify(style.Center), style.Padding(0, 0, px(t, sp1), 0)).DragWindow().Children(func() {
			iconButtonBelow(icons.SidebarMinimalistic, i18n.T("Show the sidebar")).OnClick(func() {
				defer a.bump()
				a.setRail(false)
			})
		})
	})
	moreOpen := usePtr(a, &a.railMore)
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
				a.railButtonDyn("rail/more", icons.MenuDots, i18n.T("More"), i18n.T("More tools"),
					func() bool { _ = a.rev.Get(); return isMorePage(a.nav) || moreOpen.Get() },
					func() string { _ = a.rev.Get(); return a.moreBadge() },
					func() {
						moreOpen.Set(!a.railMore)
						a.pullPtr(&a.railMore)
					})
			})
			sidePopover(more, moreOpen, func() {
				ui.Dynamic(func() {
					_ = a.rev.Get()
					a.moreMenu(&a.railMore)
				})
			})
		})
	})
	updateText := ui.NewMemo(func() string {
		_ = a.rev.Get()
		return a.updateLine()
	})
	ui.Column().Style(style.Align(style.Center), style.Gap(px(t, 2)), style.Padding(px(t, 6), 0, px(t, 10))).Children(func() {
		ui.Dynamic(func() {
			if updateText.Get() != "" {
				a.updateRailButton() // updates_view.go
			}
		})
		for _, p := range footPages {
			a.railItem(p.path, p.icon, pageTitle(p.path))
		}
		a.railButtonDyn("rail/settings", icons.Settings, i18n.T("Settings"), tip(i18n.T("Settings"), "⌘,"),
			func() bool { _ = a.rev.Get(); return a.settingsOpen },
			nil,
			func() { a.navigate("/settings") })
		a.tasksBell(true) // shell_bell.go
	})
}

// railItem is a page's icon in the rail.
func (a *app) railItem(path string, ic icons.Icon, title string) {
	tipText := title
	if k := pageKeys(path); k != "" {
		tipText += " (" + k + ")"
	}
	a.railButtonDyn("rail"+path, ic, title, tipText,
		func() bool { _ = a.rev.Get(); return !a.settingsOpen && a.nav == path },
		func() string { _ = a.rev.Get(); return a.navBadge(path) },
		func() { a.openPage(path) })
}

// railButton is a static-state wrapper around railButtonDyn.
func (a *app) railButton(key string, ic icons.Icon, label, tip string, selected bool, badge string, click func()) {
	a.railButtonDyn(key, ic, label, tip,
		func() bool { return selected },
		func() string { return badge },
		func() {
			defer a.bump()
			click()
		})
}

// railButtonDyn is a persistent button of the rail or sidebar footer:
// Bold on the pressed face while selected, a dot for a badge, reactive
// without tearing down the button node on routine a.rev bumps.
func (a *app) railButtonDyn(key string, ic icons.Icon, label, tip string, selected func() bool, badge func() string, click func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	selMemo := ui.NewMemo(func() bool {
		if selected == nil {
			return false
		}
		return selected()
	})
	badgeMemo := ui.NewMemo(func() string {
		if badge == nil {
			return ""
		}
		return badge()
	})
	b := ui.ButtonBase().Key(key).Style(
		style.Width(px(t, 36)),
		style.Height(px(t, 32)),
		style.Radius(px(t, radiusControl)),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Hover(style.Background(k.Hover)),
		style.Dynamic(func() style.Attr {
			if selMemo.Get() {
				return style.Of(style.Background(k.Pressed), style.Hover(style.Background(k.Pressed)))
			}
			return style.Attr{}
		}),
	).Tooltip(tip).Label(label)
	b.Children(func() {
		ui.Dynamic(func() {
			sel := selMemo.Get()
			col := k.Text2
			if sel {
				col = k.Text
			}
			ui.Icon(ic.Get(sel)).Style(style.Width(px(t, 18)), style.Height(px(t, 18)), style.TextColor(col))
		})
		ui.Dynamic(func() {
			if badgeMemo.Get() != "" {
				ui.Box().Style(style.Position(style.Absolute), style.Top(px(t, 4)), style.Right(px(t, 5)), style.Width(px(t, 7)), style.Height(px(t, 7)), style.Radius(px(t, 4)), style.Background(k.Accent))
			}
		})
	})
	b.OnClick(click)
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
	t := curTheme(c)
	k := tok(t)
	ui.Row().Style(style.Height(titleBarHeight), style.NoShrink(true), style.Align(style.Center), style.Justify(style.End), style.Padding(0, px(t, sp2), 0, 0)).DragWindow().Children(func() {
		iconButtonBelow(icons.SidebarMinimalistic, i18n.T("Show icons only")).OnClick(func() {
			defer a.bump()
			a.setRail(true)
		})
	})
	a.sideSearch() // shell_search.go
	navSig := usePtr(a, &a.nav)
	selKey := ui.NewMemo(func() navSelKey {
		_ = a.rev.Get()
		return navSelKey{nav: a.nav, settings: a.settingsOpen}
	})
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Dynamic(func() {
			cur := selKey.Get()
			item := func(p navPage) ui.Element {
				sel := p.path == cur.nav && !cur.settings || p.path == "/settings" && cur.settings
				it := navItem(p.path, p.icon.Get(sel), pageTitle(p.path), sel)
				if !sel {
					it.Style(style.TextColor(k.G[8]))
				}
				if keys := pageKeys(p.path); keys != "" {
					it.Tooltip(tip(pageTitle(p.path), keys))
				}
				path := p.path
				badgeSig := ui.NewMemo(func() string {
					_ = a.rev.Get()
					return a.navBadge(path)
				})
				it.Children(func() {
					ui.Dynamic(func() {
						if b := badgeSig.Get(); b != "" {
							ui.Badge(b)
						}
					})
				})
				return it
			}
			ui.Sidebar(navSig, func() {
				for _, g := range navGroups {
					if g.id == "" {
						for _, p := range g.pages {
							item(p)
						}
						continue
					}
					open := a.sectionOpen(g.id)
					openSig := usePtr(a, open)
					initCollapseState(openSig)
					ui.SidebarSection(groupTitle(g.id), openSig, func() {
						ui.Column().Key("nav-sec-body-"+g.id).Style(style.Gap(px(t, 2)), style.NoShrink(true), collapseMotion(a, openSig)).Children(func() {
							for _, p := range g.pages {
								item(p)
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
		})
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(px(t, 20)), ui.GradientFill(ui.LinearGradient{From: k.Sidebar.Alpha(0), To: k.Sidebar, Angle: 180})).PassThrough(true)
	})
	updateText := ui.NewMemo(func() string {
		_ = a.rev.Get()
		return a.updateLine()
	})
	ui.Column().Style(style.NoShrink(true), style.Gap(px(t, sp1)), style.Padding(px(t, sp1), 0, px(t, 6))).Children(func() {
		ui.Column().Style(style.Padding(0, px(t, 10))).Children(func() {
			ui.Dynamic(func() {
				if updateText.Get() != "" {
					a.updateEntry()
				}
			})
		})
		ui.Row().Key("nav-foot").Style(style.Gap(px(t, 4)), style.Align(style.Center), style.Padding(0, px(t, 10))).Role(ui.RoleGroup).Label(i18n.T("Developers and Settings")).Children(func() {
			a.railButtonDyn("foot/settings", icons.Settings, i18n.T("Settings"), tip(i18n.T("Settings"), "⌘,"),
				func() bool { _ = a.rev.Get(); return a.settingsOpen },
				nil,
				func() { a.openPage("/settings") })
			for _, p := range footPages {
				path := p.path
				title := pageTitle(path)
				tTip := title
				if keys := pageKeys(path); keys != "" {
					tTip = tip(title, keys)
				}
				a.railButtonDyn("foot"+path, p.icon, title, tTip,
					func() bool { _ = a.rev.Get(); return !a.settingsOpen && a.nav == path },
					func() string { _ = a.rev.Get(); return a.navBadge(path) },
					func() { a.openPage(path) })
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
