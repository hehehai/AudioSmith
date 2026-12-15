package main

// Global motion and transition helpers (MyGo 1.0 native motion APIs).
// Every transition respects both the OS ReduceMotion preference and
// AudioSmith's Appearance.ReduceMotion setting (and disables motion in
// headless tests unless a.testMotion is set).

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	motionModalDur   = 170 * time.Millisecond
	motionPopoverDur = 130 * time.Millisecond
	motionSidebarDur = 190 * time.Millisecond
	motionPageDur    = 150 * time.Millisecond

	tooltipDelay   = 750 * time.Millisecond
	tooltipFadeIn  = 180 * time.Millisecond
	tooltipFadeOut = 120 * time.Millisecond
)

var (
	modalTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionModalDur, Ease: ui.EaseOut},
		Opacity:   true,
		Pose:      true,
	}
	popoverTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionPopoverDur, Ease: ui.EaseOut},
		Opacity:   true,
		Pose:      true,
		Flip:      true,
	}
	sidebarTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionSidebarDur, Ease: ui.EaseOut},
		Opacity:   true,
		Pose:      true,
		Size:      true,
	}
	pageAnimation = &ui.Animation{
		Duration: motionPageDur,
		Ease:     ui.EaseOut,
	}
)

// motionOff reports whether transitions should be suppressed for the
// current context/app (OS ReduceMotion, app ReduceMotion setting, or a
// headless test without testMotion).
func motionOff(a *app) bool {
	if a != nil {
		if a.uiCtx != nil && a.uiCtx.Preferences().ReduceMotion {
			return true
		}
		if a.prefs.Appearance.ReduceMotion {
			return true
		}
		if a.win == nil && !a.testMotion {
			return true
		}
		return false
	}
	if c := ui.Current(); c != nil && c.Preferences().ReduceMotion {
		return true
	}
	return false
}

// modalMotion returns the subtle fade+scale+lift enter/exit transition
// for modals, dialogs, and sheets. Returns an empty Attr when motion is
// reduced.
func modalMotion() style.Attr {
	if motionOff(headerNav.app) {
		return style.Attr{}
	}
	return style.Of(
		style.Enter(style.Opacity(0), style.Scale(0.97), style.Y(8)),
		style.Exit(style.Opacity(0), style.Scale(0.97), style.Y(6)),
		ui.Animate(modalTransition),
	)
}

// popoverMotion returns the crisp pop-in enter/exit transition for
// menus, popovers, dropdowns, and pickers. Returns an empty Attr when
// motion is reduced.
func popoverMotion() style.Attr {
	if motionOff(headerNav.app) {
		return style.Attr{}
	}
	return style.Of(
		style.Enter(style.Opacity(0), style.Scale(0.97), style.Y(-4)),
		style.Exit(style.Opacity(0), style.Scale(0.97), style.Y(-4)),
		ui.Animate(popoverTransition),
	)
}

// sidebarMotion returns the smooth enter transition used when toggling
// between the expanded sidebar and the collapsed icon rail.
func sidebarMotion(a *app) style.Attr {
	if motionOff(a) {
		return style.Attr{}
	}
	return style.Of(
		style.Enter(style.Opacity(0), style.X(-6)),
		ui.Animate(sidebarTransition),
	)
}

// applyRouterMotion configures page transitions on a's main router and
// Settings section router, respecting ReduceMotion.
// Main router uses PageAuto (slides deeper/back, fades across top-level
// pages); Settings uses PageFade across peer sections.
func (a *app) applyRouterMotion() {
	if a == nil {
		return
	}
	off := motionOff(a)
	if a.router != nil {
		if off {
			a.router.Transition = ui.PageNone
			a.router.Animation = nil
		} else {
			a.router.Transition = ui.PageAuto
			a.router.Animation = nil // MyGo's tuned 250ms slide / 150ms fade
		}
	}
	if a.setRouter != nil {
		if off {
			a.setRouter.Transition = ui.PageNone
			a.setRouter.Animation = nil
		} else {
			a.setRouter.Transition = ui.PageFade
			a.setRouter.Animation = pageAnimation
		}
	}
}
