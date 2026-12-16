package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/store"
	"github.com/hehehai/AudioSmith/internal/telephony"
)

// callsHistoryWidth is the recent calls' column.
const callsHistoryWidth = 280

// callsPage is /calls: recent calls, the call shown, a new call. The
// recent calls are a drawer when the window is narrow; the new call is a
// third column when it is wide, else a tab beside the call.
func (a *app) callsPage() {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	pw := a.pageWidth()
	histInline := pw-px(t, callsHistoryWidth) >= px(t, 480)
	wide := histInline && pw-px(t, callsHistoryWidth+380) >= px(t, 480)
	pageHeader(i18n.T("Calls"), func() {
		if !histInline {
			tip := i18n.T("Show recent calls")
			if a.callHistOn {
				tip = i18n.T("Hide recent calls")
			}
			panelToggle(icons.PanelLeft, a.callHistOn, tip).OnClick(func() {
				defer a.bump()
				a.callHistOn = !a.callHistOn
			})
		}
		labelOrIcon(icons.PhoneCallingRounded, i18n.T("Incoming calls"), pw < px(t, 640)).OnClick(func() {
			defer a.bump()
			a.openInbound()
		})
		iconButton(icons.Settings, i18n.T("Set up Twilio")).OnClick(func() {
			defer a.bump()
			a.navigate("/calls/setup")
		})
	})
	// Beside the docked recent calls the call's column starts after a
	// line, not on the page's edge.
	lead := gutterL(t)
	if histInline {
		lead = px(t, sp6)
	}
	main := func() {
		if wide {
			scrollView(a, "calls-call").Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Column().Style(s.Padding(bodyTop(t), px(t, sp6), px(t, sp6), lead), s.Gap(px(t, sp3))).Children(func() {
					a.callsBanner()
					a.callView()
				})
			})
			ui.Box().Style(s.Width(1), s.Background(k.Line))
			scrollView(a, "calls-new").Style(s.Width(px(t, 380)), s.NoShrink(true)).Children(func() {
				ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), px(t, sp5))).Children(func() { a.newCallForm() })
			})
			return
		}
		scrollView(a, "calls-main").Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), lead), s.Gap(px(t, sp3))).Children(func() {
				a.callsBanner()
				ui.Row().Children(func() {
					segmentedTabs("calls-tab", usePtr(a, &a.callTab), i18n.T("New call"), i18n.T("Call")).Label(i18n.T("Show"))
				})
				animatedTabContent("calls-body-tab", a.callTab, func() {
					if a.callTab == 0 {
						ui.Column().Style(s.Padding(px(t, sp1), 0, px(t, sp4), 0)).Children(func() { a.newCallForm() })
					} else {
						a.callView()
					}
				})
			})
		})
	}
	ui.Row().Key("calls-body").Ref(&a.callPageH).Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		if histInline {
			ui.Column().Key("calls-history").Style(s.Width(px(t, callsHistoryWidth)), s.NoShrink(true), s.Background(k.Subtle)).Children(func() {
				a.callHistory(true)
			})
			ui.Box().Style(s.Width(1), s.Background(k.Line))
		}
		main()
		// Too narrow for the column: a floating list from the left.
		a.floating(floatPanel{key: "calls-history-drawer", label: i18n.T("Recent calls"), w: px(t, callsHistoryWidth), left: true, fill: true, x: true,
			close: func() { a.callHistOn = false }}, !histInline && a.callHistOn, func() { a.callHistory(false) })
	})
}

// callsBanner lists what is missing before calls can be placed.
func (a *app) callsBanner() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	checks := a.callChecks()
	ready, n := callsReady(checks)
	if ready {
		return
	}
	fillCard().Style(s.Gap(px(t, sp2)), s.Padding(px(t, sp3), px(t, sp4))).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.DangerTriangle.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)), s.TextColor(s.Palette.Warning))
			ui.Text(i18n.T("Finish setup to place calls")).Style(s.FontWeight(600), s.Grow(1), s.MinWidth(0))
			caption(i18n.T("%d of %d ready", n, len(checks))).Style(s.SingleLine(true))
			iconButton(icons.Refresh, i18n.T("Check again")).Disabled(a.tw.checking).OnClick(func() {
				defer a.bump()
				a.checkTwilioAccount()
			})
		})
		for _, ck := range checks {
			if ck.ok {
				continue
			}
			ui.Row().Key("ck-"+ck.id).Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
				statusDot(s.Palette.Warning)
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(ck.title)
					ui.Text(ck.detail).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2))
				})
				ghostButton(i18n.T("Fix")).OnClick(func() {
					defer a.bump()
					a.navigate(ck.fix)
				})
			})
		}
	})
}

// callHistory is the recent calls; docked, in the column at the page's
// left, whose title, note and rows' bands start on the page gutter
// (ui_page_header.go), else in the floating list.
func (a *app) callHistory(docked bool) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	lead, rows := px(t, sp4), px(t, sp2)
	if docked {
		lead, rows = gutterL(t), gutterL(t)
	}
	ui.Row().Style(s.Padding(bodyTop(t), px(t, sp2), px(t, sp1), lead), s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		live, max := 0, 1
		if a.callSvc != nil {
			live, max = a.callSvc.Running()
		}
		ui.Text(i18n.T("Recent calls")).Style(s.FontSize(px(t, fsCaption)), s.FontWeight(600), s.TextColor(k.Text2), s.Grow(1), s.SingleLine(true))
		ui.Text(i18n.T("%d of %d lines in use", live, max)).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
		iconButton(icons.Refresh, i18n.T("Refresh")).OnClick(func() {
			defer a.bump()
			a.loadCalls()
		})
	})
	if len(a.callList) == 0 {
		ui.Column().Style(s.Padding(px(t, sp4), px(t, sp4), px(t, sp4), lead)).Children(func() {
			caption(i18n.T("No calls yet. Your calls will show up here.")).Style(s.Wrap(true))
		})
		return
	}
	scrollView(a, "calls-list").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(px(t, sp1), px(t, sp2), px(t, sp1), rows), s.Gap(px(t, 2))).Children(func() {
			for _, r := range a.callList {
				a.callRow(r)
			}
		})
	})
}

// callRow is a call in the list.
func (a *app) callRow(r store.CallRecord) {
	c := ui.Current()
	t := curTheme(c)
	sel := a.callSel == r.ID
	k := tok(t)
	b := ui.ButtonBase().Key("call-"+r.ID).Style(s.Padding(px(t, sp2), px(t, 10)), s.Radius(px(t, radiusControl))).Label(i18n.T("Open %s", r.Title))
	if sel {
		b.Style(s.Background(k.Selected))
	} else {
		b.Style(s.Hover(s.Background(k.Hover)))
	}
	b.Children(func() {
		ui.Column().Style(s.Gap(px(t, 2)), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
				ic, tip := icons.ArrowRightUp, i18n.T("Outgoing")
				if r.Direction == services.CallInbound {
					ic, tip = icons.ArrowLeftDown, i18n.T("Incoming")
				}
				iconMark(ic, k.Text2, tip)
				ui.Text(telephony.MaskNumber(r.Number)).Style(s.FontWeight(600), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
				a.callBadge(r.Status, r.Outcome)
			})
			title := r.Title
			if title == "" {
				title = i18n.T("No task")
			}
			ui.Text(title).Style(s.FontSize(px(t, fsCaption)), s.MaxLines(2), s.Ellipsis("…"))
			meta := i18n.DateTime(r.CreatedAt)
			if r.Duration > 0 {
				meta += " · " + callClock(time.Duration(r.Duration*float64(time.Second)))
			}
			ui.Text(meta).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3))
		})
	})
	b.OnClick(func() {
		defer a.bump()
		a.selectCall(r.ID)
	})
}

// callBadge is "Live" or the outcome.
func (a *app) callBadge(phase, outcome string) {
	c := ui.Current()
	t := curTheme(c)
	switch {
	case phase == services.CallDialing || phase == services.CallRinging || phase == services.CallLive:
		ui.Row().Style(s.Gap(px(t, 4)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			statusDot(s.Palette.Success)
			ui.Text(i18n.T("Live")).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(s.Palette.Success))
		})
	case outcome != "":
		col := tok(t).Text2
		switch outcome {
		case telephony.OutcomeBooked, telephony.OutcomeDone:
			col = s.Palette.Success
		case telephony.OutcomeNeedsYou:
			col = s.Palette.Warning
		case telephony.OutcomeFailed:
			col = s.Palette.Danger
		}
		ui.Text(callOutcomeText(outcome)).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(col), s.SingleLine(true), s.NoShrink(true))
	}
}
