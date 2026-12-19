package main

// The tasks bell (0.5 F1; at the sidebar's foot since 0.5 H).
// Mounted persistently in the sidebar footer so a.rev/a.live updates
// never tear down the bell button or its PopoverBase (no replayed fade-in
// animations or washed-out opacity while background jobs run).

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// Sidebar footer (compact) and collapsed-rail icon button metrics, shared by
// Settings, Developers and the Tasks bell so all three stay identical in size.
const (
	footBtnW    = 28
	footBtnH    = 28
	footIconSz  = 15
	footDotSz   = 6
	footDotTop  = 3
	footDotSide = 3

	railBtnW    = 36
	railBtnH    = 32
	railIconSz  = 18
	railDotSz   = 7
	railDotTop  = 4
	railDotSide = 5
)

// sideIconButtonDyn is a persistent icon button for the sidebar footer
// (compact=true: 28×28, 15px icon) or collapsed rail (compact=false: 36×32,
// 18px icon): Bold on the pressed face while selected, a dot for a badge,
// reactive without tearing down the button node on routine a.rev bumps.
func (a *app) sideIconButtonDyn(key string, ic icons.Icon, label, tip string, compact bool, selected func() bool, badge func() string, click func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	w, h, r, icSz := float32(railBtnW), float32(railBtnH), float32(radiusControl), float32(railIconSz)
	dotSz, dotTop, dotSide := float32(railDotSz), float32(railDotTop), float32(railDotSide)
	if compact {
		w, h, r, icSz = footBtnW, footBtnH, radiusTag, footIconSz
		dotSz, dotTop, dotSide = footDotSz, footDotTop, footDotSide
	}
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
		s.Width(px(t, w)),
		s.Height(px(t, h)),
		s.Radius(px(t, r)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Hover(s.Background(k.Hover)),
		s.Dynamic(func() s.Attr {
			if selMemo.Get() {
				return s.Of(s.Background(k.Pressed), s.Hover(s.Background(k.Pressed)))
			}
			return s.Attr{}
		}),
	).Tooltip(tip).Label(label)
	b.Children(func() {
		ui.Dynamic(func() {
			sel := selMemo.Get()
			col := k.Text2
			if sel {
				col = k.Text
			}
			ui.Icon(ic.Get(sel)).Style(s.Width(px(t, icSz)), s.Height(px(t, icSz)), s.TextColor(col))
		})
		ui.Dynamic(func() {
			if badgeMemo.Get() != "" {
				ui.Box().Style(s.Position(s.Absolute), s.Top(px(t, dotTop)), s.Right(px(t, dotSide)), s.Width(px(t, dotSz)), s.Height(px(t, dotSz)), s.Radius(px(t, dotSz/2)), s.Background(k.Accent))
			}
		})
	})
	b.OnClick(click)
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
	btnH, btnW, btnR, icSz := float32(footBtnH), float32(footBtnW), float32(radiusTag), float32(footIconSz)
	dotSz, dotTop, dotSide := float32(footDotSz), float32(footDotTop), float32(footDotSide)
	if rail {
		btnH, btnW, btnR, icSz = railBtnH, railBtnW, radiusControl, railIconSz
		dotSz, dotTop, dotSide = railDotSz, railDotTop, railDotSide
	}
	b := ui.ButtonBase().Key("tasks-bell").Style(
		s.Height(px(t, btnH)),
		s.MinWidth(px(t, btnW)),
		s.Radius(px(t, btnR)),
		s.Padding(0, px(t, 6)),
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
		b.Style(s.Width(px(t, btnW)), s.Height(px(t, btnH)), s.Padding(0))
	}
	b.Children(func() {
		ui.Dynamic(func() {
			st := summary.Get()
			label := bellTooltip(st)
			ui.Icon(bellIcon.Get(st.n > 0 || st.unread > 0)).Style(s.Width(px(t, icSz)), s.Height(px(t, icSz)))
			switch {
			case st.n > 0 && rail:
				face := k.Accent
				if st.danger {
					face = s.Palette.Danger
				}
				ui.Box().Style(s.Position(s.Absolute), s.Top(px(t, dotTop)), s.Right(px(t, dotSide)), s.Width(px(t, dotSz)), s.Height(px(t, dotSz)), s.Radius(px(t, dotSz/2)), s.Background(face))
			case st.n > 0:
				face := k.Accent
				if st.danger {
					face = s.Palette.Danger
				}
				ui.Text(itoa(st.n)).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.OnInk), s.Padding(0, px(t, 5)), s.Radius(px(t, 8)), s.Background(face), s.SingleLine(true)).Label(label)
			case st.unread > 0:
				ui.Box().Style(s.Position(s.Absolute), s.Top(px(t, dotTop)), s.Right(px(t, dotSide)), s.Width(px(t, dotSz)), s.Height(px(t, dotSz)), s.Radius(px(t, dotSz/2)), s.Background(k.Accent))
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
