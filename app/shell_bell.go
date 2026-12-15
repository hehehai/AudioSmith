package main

// The tasks bell (0.5 F1; at the sidebar's foot since 0.5 H).

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

func (a *app) tasksBell(rail bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	if a.actTick {
		a.everySecond() // the cards' times (live.go)
	}
	n := len(a.actCards)
	unread := a.unreadNotices()
	danger := false
	for _, cd := range a.actCards {
		danger = danger || cd.danger
	}
	label := i18n.T("Tasks and notifications")
	switch {
	case n > 0:
		label = i18n.N(n, "%d in progress", "%d in progress", n)
	case unread > 0:
		label = i18n.N(unread, "Notifications: %d unread", "Notifications: %d unread", unread)
	}
	b := ghostBase().Key("tasks-bell").Style(
		s.Height(px(t, 28)),
		s.MinWidth(px(t, 28)),
		s.Padding(0, px(t, 6)),
		s.Gap(px(t, 4)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.TextColor(k.Text2),
		s.Hover(s.TextColor(k.Text)),
	).Label(i18n.T("Tasks and notifications")).Tooltip(label).Checked(a.noticesOpen)
	if rail {
		b.Style(s.Width(px(t, 36)), s.Height(px(t, 32)), s.Padding(0))
	}
	if a.noticesOpen {
		b.Style(s.Background(k.Pressed))
	}
	if n > 0 || unread > 0 {
		b.Style(s.TextColor(k.Text))
	}
	b.Children(func() {
		ui.Icon(bellIcon.Get(n > 0 || unread > 0)).Style(s.Width(px(t, 16)), s.Height(px(t, 16)))
		switch {
		case n > 0 && rail:
			face := k.Accent
			if danger {
				face = s.Palette.Danger
			}
			ui.Box().Style(s.Position(s.Absolute), s.Top(px(t, 4)), s.Right(px(t, 5)), s.Width(px(t, 7)), s.Height(px(t, 7)), s.Radius(px(t, 4)), s.Background(face))
		case n > 0:
			face := k.Accent
			if danger {
				face = s.Palette.Danger
			}
			ui.Text(itoa(n)).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.OnInk), s.Padding(0, px(t, 5)), s.Radius(px(t, 8)), s.Background(face), s.SingleLine(true)).Label(label)
		case unread > 0:
			ui.Box().Style(s.Position(s.Absolute), s.Top(px(t, 4)), s.Right(px(t, 4)), s.Width(px(t, 7)), s.Height(px(t, 7)), s.Radius(px(t, 4)), s.Background(k.Accent))
		}
	})
	openSig := usePtr(a, &a.noticesOpen)
	b.OnClick(func() {
		a.noticesOpen = !a.noticesOpen
		openSig.Set(a.noticesOpen)
		a.bump()
	})
	ui.PopoverBase(b, openSig, func(panel ui.Element) {
		panel.Style(s.Padding(px(t, sp2))).Label(i18n.T("Tasks and notifications"))
		popoverShell(t, panel)
		a.tasksPopover()
	}, ui.Placement{Side: ui.SideRight, Align: s.End, Offset: px(t, 8)})
}

func (a *app) tasksPopover() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Column().Key("tasks-popover").Style(s.Width(px(t, 380)), s.Gap(px(t, sp2))).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center), s.Padding(0, px(t, 4))).Children(func() {
			sectionHeading(i18n.T("In progress")).Style(s.Grow(1))
			all := ghostBase().Key("view-all").Style(s.Padding(px(t, 2), px(t, 6))).Label(i18n.T("View all"))
			all.Children(func() {
				ui.Text(i18n.T("View all")+" ›").Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.SingleLine(true))
			})
			all.OnClick(func() {
				defer a.bump()
				a.noticesOpen = false
				a.navigate("/tasks")
			})
		})
		if len(a.actCards) == 0 {
			ui.Text(i18n.T("Nothing is running.")).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.Padding(px(t, 2), px(t, 4), px(t, sp1)))
		} else {
			scrollView(a, "bell-notices").Style(s.MaxHeight(func() float32 { return min(px(t, 260), c.Size().Get().Height*0.35) })).Children(func() {
				ui.Column().Style(s.Gap(px(t, 2))).Role(ui.RoleList).Label(i18n.T("In progress")).Children(func() {
					for _, cd := range a.actCards {
						a.bellTaskRow(cd)
					}
				})
			})
		}
		ui.Divider()
		a.noticeCentreIn(func() float32 { return min(px(t, 300), c.Size().Get().Height*0.35) })
	})
}

func (a *app) bellTaskRow(cd actCard) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("task-"+cd.key).Style(s.Gap(px(t, sp1)), s.Align(s.Center)).Children(func() {
		label := cd.title
		if cd.detail != "" {
			label += " · " + cd.detail
		}
		b := ui.ButtonBase().Key("open").Style(
			s.Grow(1),
			s.MinWidth(0),
			s.Gap(px(t, sp2)),
			s.Align(s.Center),
			s.Padding(px(t, 6), px(t, 6)),
			s.Radius(px(t, radiusControl)),
			s.Hover(s.Background(k.Hover)),
		).Label(label).OnClick(func() {
			if cd.open != nil {
				a.noticesOpen = false
				cd.open()
				a.bump()
			}
		})
		key := cd.key
		b.Children(func() {
			// Its detail and bar are live (live.go).
			a.liveRegion(func() {
				if cur, ok := a.actCardOf(key); ok {
					taskCardFace(cur, true)
				}
			})
		})
		if cd.action != nil {
			iconButton(cd.action.icon, cd.action.tip).Key("action").OnClick(func() {
				cd.action.run()
				a.bump()
			})
		}
	})
}
