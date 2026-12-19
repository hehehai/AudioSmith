package main

// The tasks bell (0.5 F1; at the sidebar's foot since 0.5 H).
// Mounted persistently in the sidebar footer so a.rev/a.live updates
// never tear down the bell button or its PopoverBase (no replayed fade-in
// animations or washed-out opacity while background jobs run).

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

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

type bellSummary struct {
	n      int
	unread int
	danger bool
}

func bellTooltip(st bellSummary) string {
	switch {
	case st.n > 0:
		return i18n.N(st.n, "%d in progress", "%d in progress", st.n)
	case st.unread > 0:
		return i18n.N(st.unread, "Notifications: %d unread", "Notifications: %d unread", st.unread)
	default:
		return i18n.T("Tasks and notifications")
	}
}

func (a *app) tasksBell(rail bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	winSize := c.Size()
	// Run the 1s activity clock only while an activity card asks for it,
	// without rebuilding the bell or its popover.
	ui.Show(func() bool {
		_ = a.rev.Get()
		return a.actTick
	}, func() {
		a.everySecond() // the cards' times (live.go)
	})
	summary := ui.NewMemo(func() bellSummary {
		_ = a.rev.Get()
		danger := false
		for _, cd := range a.actCards {
			danger = danger || cd.danger
		}
		return bellSummary{n: len(a.actCards), unread: a.unreadNotices(), danger: danger}
	})
	openSig := usePtr(a, &a.noticesOpen)
	b := ui.ButtonBase().Key("tasks-bell").Style(
		s.Height(px(t, 32)),
		s.MinWidth(px(t, 36)),
		s.Radius(px(t, radiusControl)),
		s.Padding(0, px(t, 8)),
		s.Gap(px(t, 4)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.TextColor(k.Text2),
		s.Hover(s.Background(k.Hover), s.TextColor(k.Text)),
		s.Pressed(s.Background(k.Pressed)),
		s.Dynamic(func() s.Attr {
			st := summary.Get()
			open := openSig.Get()
			var attrs []s.Attr
			if open {
				attrs = append(attrs, s.Background(k.Pressed), s.Hover(s.Background(k.Pressed)))
			}
			if st.n > 0 || st.unread > 0 {
				attrs = append(attrs, s.TextColor(k.Text))
			}
			return s.Of(attrs...)
		}),
	).Label(i18n.T("Tasks and notifications")).Tooltip(func() string {
		return bellTooltip(summary.Get())
	}).Checked(openSig.Get)
	if rail {
		b.Style(s.Width(px(t, 36)), s.Height(px(t, 32)), s.Padding(0))
	}
	b.Children(func() {
		ui.Dynamic(func() {
			st := summary.Get()
			label := bellTooltip(st)
			ui.Icon(bellIcon.Get(st.n > 0 || st.unread > 0)).Style(s.Width(px(t, 18)), s.Height(px(t, 18)))
			switch {
			case st.n > 0 && rail:
				face := k.Accent
				if st.danger {
					face = s.Palette.Danger
				}
				ui.Box().Style(s.Position(s.Absolute), s.Top(px(t, 4)), s.Right(px(t, 5)), s.Width(px(t, 7)), s.Height(px(t, 7)), s.Radius(px(t, 4)), s.Background(face))
			case st.n > 0:
				face := k.Accent
				if st.danger {
					face = s.Palette.Danger
				}
				ui.Text(itoa(st.n)).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.OnInk), s.Padding(0, px(t, 5)), s.Radius(px(t, 8)), s.Background(face), s.SingleLine(true)).Label(label)
			case st.unread > 0:
				ui.Box().Style(s.Position(s.Absolute), s.Top(px(t, 4)), s.Right(px(t, 5)), s.Width(px(t, 7)), s.Height(px(t, 7)), s.Radius(px(t, 4)), s.Background(k.Accent))
			}
		})
	})
	b.OnClick(func() {
		openSig.Set(!a.noticesOpen)
		a.pullPtr(&a.noticesOpen)
	})
	edge := px(t, sp3)
	ui.PopoverBase(b, openSig, func(panel ui.Element) {
		panel.Style(
			s.Padding(px(t, sp2)),
			s.MaxHeight(func() float32 { return max(winSize.Get().Height-edge*2, px(t, 160)) }),
			s.MaxWidth(func() float32 { return max(winSize.Get().Width-edge*2, px(t, 240)) }),
		).Label(i18n.T("Tasks and notifications"))
		popoverShell(t, panel)
		ui.Dynamic(func() {
			_ = a.rev.Get()
			a.tasksPopover()
		})
	}, ui.Placement{Side: ui.SideRight, Align: s.End, Offset: px(t, 8), EdgeMargin: edge})
}

func (a *app) tasksPopover() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	winSize := c.Size()
	hasTasks := len(a.actCards) > 0
	edge := px(t, sp3)
	ui.Column().Key("tasks-popover").Style(
		s.Width(func() float32 { return min(px(t, 380), max(winSize.Get().Width-edge*2-px(t, sp2)*2, px(t, 220))) }),
		s.MaxHeight(func() float32 { return max(winSize.Get().Height-edge*2-px(t, sp2)*2, px(t, 140)) }),
		s.MinHeight(0),
		s.Shrink(1),
		s.Gap(px(t, sp2)),
	).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center), s.Padding(0, px(t, 4)), s.NoShrink(true)).Children(func() {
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
		if !hasTasks {
			ui.Text(i18n.T("Nothing is running.")).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.Padding(px(t, 2), px(t, 4), px(t, sp1)), s.NoShrink(true))
		} else {
			scrollView(a, "bell-notices").Style(
				s.MaxHeight(func() float32 {
					avail := max(winSize.Get().Height-px(t, 152), px(t, 120))
					return min(px(t, 240), avail*0.45)
				}),
				s.MinHeight(0),
				s.Shrink(1),
			).Children(func() {
				ui.Column().Style(s.Gap(px(t, 2))).Role(ui.RoleList).Label(i18n.T("In progress")).Children(func() {
					for _, cd := range a.actCards {
						a.bellTaskRow(cd)
					}
				})
			})
		}
		ui.Divider()
		a.noticeCentreIn(func() float32 {
			if hasTasks {
				avail := max(winSize.Get().Height-px(t, 152), px(t, 120))
				return min(px(t, 280), avail*0.55)
			}
			return min(px(t, 300), max(winSize.Get().Height-px(t, 176), px(t, 100)))
		})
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
