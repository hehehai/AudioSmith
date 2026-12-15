package main

// Reusable MyGo 1.0 native transition helpers for tabs/segmented controls,
// collapsible sections, sidebar expand/collapse, and in-window menus.
// Every helper respects motionOff (OS ReduceMotion, Appearance.ReduceMotion,
// and headless tests unless a.testMotion is set) and adds zero overhead or
// rebuilds when the main window is hidden.

import (
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	motionTabIndicatorDur = 180 * time.Millisecond
	motionTabPanelDur     = 150 * time.Millisecond
	motionCollapseDur     = 190 * time.Millisecond
	motionChevronDur      = 170 * time.Millisecond
	motionSidebarMatchDur = 200 * time.Millisecond
)

var (
	tabColorTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionTabIndicatorDur, Ease: ui.EaseOut},
		Colors:    true,
	}
	tabPanelTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionTabPanelDur, Ease: ui.EaseOut},
		Opacity:   true,
		Pose:      true,
	}
	collapseTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionCollapseDur, Ease: ui.EaseOut},
		Opacity:   true,
	}
	chevronTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionChevronDur, Ease: ui.EaseOut},
		Pose:      true,
	}
	sidebarShellMatchTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionSidebarMatchDur, Ease: ui.EaseOut},
		Match:     sidebarShellMatchKey{},
		Size:      true,
		Colors:    true,
	}
	sidebarContentTransition = &ui.Transition{
		Animation: ui.Animation{Duration: motionSidebarDur, Ease: ui.EaseOut},
		Opacity:   true,
		Pose:      true,
	}
)

// Typed Transition.Match keys scoped to AudioSmith so they never collide
// with other Match transitions in the window.
type (
	tabIndicatorMatchKey struct {
		sig *ui.Signal[int]
		key string
	}
	underlineMatchKey struct {
		sig *ui.Signal[int]
		key string
	}
	sidebarShellMatchKey struct{}
	tabMatchEpochKey     struct {
		base  any
		epoch int
	}
	tabMatchEntry struct {
		idx   int
		epoch int
	}
)

// tabSlideState remembers the last active tab per keyed panel so switching
// tabs slides in from the movement direction while unrelated a.bump()
// rebuilds on the same tab do not re-trigger an enter animation.
var tabSlideMu sync.Mutex
var tabSlideLast = map[string]int{}

var tabMatchMu sync.Mutex
var tabMatchState = map[any]tabMatchEntry{}

var collapseMu sync.Mutex
var collapseOpen = map[*ui.Signal[bool]]bool{}

// tabIndicatorAnim returns a MyGo Transition.Match attribute that glides the
// active indicator pill or underline smoothly between segments/tabs. When an
// unrelated a.bump() rebuilds the same active tab (idx unchanged), the Match
// epoch bumps so MyGo records the new node's box without starting a no-op
// 200ms animation; the next real tab switch keeps that epoch and glides.
func tabIndicatorAnim(matchKey any, idx int) style.Attr {
	if motionOff(headerNav.app) {
		return style.Attr{}
	}
	tabMatchMu.Lock()
	e, seen := tabMatchState[matchKey]
	if !seen {
		e = tabMatchEntry{idx: idx, epoch: 0}
	} else if e.idx == idx {
		e.epoch++
	} else {
		e.idx = idx
	}
	tabMatchState[matchKey] = e
	tabMatchMu.Unlock()
	return ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: motionTabIndicatorDur, Ease: ui.EaseOut},
		Match:     tabMatchEpochKey{base: matchKey, epoch: e.epoch},
		Colors:    true,
		Radius:    true,
		Shadow:    true,
	})
}

// tabColorMotion smoothly transitions tab/segment label colors on selection.
func tabColorMotion() style.Attr {
	if motionOff(headerNav.app) {
		return style.Attr{}
	}
	return ui.Animate(tabColorTransition)
}

// tabPanelMotion returns a subtle directional slide+fade enter transition
// only when active changed from the previous tab for key. Returns an empty
// Attr on the first build, on same-tab rebuilds, or when motion is off.
func tabPanelMotion(key string, active int) style.Attr {
	tabSlideMu.Lock()
	prev, seen := tabSlideLast[key]
	tabSlideLast[key] = active
	tabSlideMu.Unlock()
	if !seen || prev == active || motionOff(headerNav.app) {
		return style.Attr{}
	}
	dx := float32(10)
	if active < prev {
		dx = -10
	}
	return style.Of(
		style.Enter(style.Opacity(0), style.X(dx)),
		ui.Animate(tabPanelTransition),
	)
}

// animatedTabContent wraps a tab panel's body in a keyed column that slides
// and fades smoothly when active changes, without re-animating on unrelated
// rebuilds of the same tab.
func animatedTabContent(key string, active int, body func()) ui.Element {
	return ui.Column().Key(key+"-"+itoa(active)).Style(
		style.MinWidth(0),
		tabPanelMotion(key, active),
	).Children(body)
}

// initCollapseState records the initial open state of a folding panel's signal
// before its conditional child mounts, so an already-open panel does not replay
// its enter animation on unrelated a.bump() rebuilds, while an initially-closed
// panel animates smoothly on its very first expansion.
func initCollapseState(open *ui.Signal[bool]) {
	if open == nil {
		return
	}
	collapseMu.Lock()
	if _, seen := collapseOpen[open]; !seen {
		collapseOpen[open] = open.Peek()
	}
	collapseMu.Unlock()
}

// collapseMotion returns MyGo's native Collapse+Opacity enter/exit transition
// for folding panels (Advanced, Collapsible, sidebar Tools/More, model picker
// "Show all models"). Enter animation is attached only when open transitioned
// from false to true, preventing flicker on unrelated a.bump() rebuilds.
func collapseMotion(a *app, open *ui.Signal[bool]) style.Attr {
	if a == nil {
		a = headerNav.app
	}
	if motionOff(a) {
		return style.Attr{}
	}
	animateEnter := true
	if open != nil {
		collapseMu.Lock()
		wasOpen, seen := collapseOpen[open]
		collapseOpen[open] = true
		collapseMu.Unlock()
		animateEnter = seen && !wasOpen
		ui.OnCleanup(func() {
			if !open.Peek() {
				collapseMu.Lock()
				collapseOpen[open] = false
				collapseMu.Unlock()
			}
		})
	}
	if animateEnter {
		return style.Of(
			style.Enter(style.Collapse(true), style.Opacity(0)),
			style.Exit(style.Collapse(true), style.Opacity(0)),
			ui.Animate(collapseTransition),
		)
	}
	return style.Of(
		style.Exit(style.Collapse(true), style.Opacity(0)),
		ui.Animate(collapseTransition),
	)
}

// chevronMotion animates chevron rotation (0° <-> 90°) smoothly.
func chevronMotion() style.Attr {
	if motionOff(headerNav.app) {
		return style.Attr{}
	}
	return ui.Animate(chevronTransition)
}

// sidebarShellMotion smoothly animates the sidebar container's width when
// toggling between the collapsed icon rail and the expanded full sidebar via
// MyGo's Transition.Match.
func sidebarShellMotion(a *app) style.Attr {
	if motionOff(a) {
		return style.Attr{}
	}
	return ui.Animate(sidebarShellMatchTransition)
}

// sidebarContentMotion fades and nudges sidebar labels/icons gently when
// switching between rail and full sidebar layouts.
func sidebarContentMotion(a *app) style.Attr {
	if motionOff(a) {
		return style.Attr{}
	}
	return style.Of(
		style.Enter(style.Opacity(0), style.X(-4)),
		ui.Animate(sidebarContentTransition),
	)
}

// styleMenu attaches pop-in/out motion to an in-window MyGo Menu (ignored
// when the platform uses native OS menus, no-op when motion is reduced).
func styleMenu(m *ui.Menu) {
	if m == nil || motionOff(headerNav.app) {
		return
	}
	m.Style(popoverMotion())
}

// animatedSegmented builds a segmented control on ui.SegmentedBase with a
// sliding active pill powered by MyGo's Transition.Match. off and tips may
// be nil; matchKey identifies the sliding pill across frames.
func animatedSegmented(selected *ui.Signal[int], matchKey any, labels []string, off []bool, tips []string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	parts := ui.SegmentedBase(selected)
	tr := parts.Group.Style(
		style.Direction(style.Horizontal),
		style.Align(style.Stretch),
		style.Padding(px(t, 2)),
		style.Gap(px(t, 2)),
		style.Radius(px(t, radiusControl)),
		style.Background(k.G[2]),
		style.NoShrink(true),
	)
	colorAnim := tabColorMotion()
	tr.Children(func() {
		for i, label := range labels {
			idx := i
			dis := i < len(off) && off[i]
			seg := parts.Segment().Style(
				style.Direction(style.Horizontal),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Padding(t.Space(1), t.Space(3)),
				style.Radius(px(t, radiusControl-2)),
				style.NoShrink(true),
				colorAnim,
			).Label(label)
			if dis {
				seg.Disabled(true)
			} else {
				seg.Style(
					style.Hover(style.Background(k.Hover)),
					style.Pressed(style.Background(k.Pressed)),
				)
			}
			if i < len(tips) && tips[i] != "" {
				seg.Tooltip(tips[i])
			}
			seg.Children(func() {
				ui.Show(func() bool { return selected.Get() == idx }, func() {
					activeBg := func() style.Color {
						th := c.Theme()
						if th.Dark {
							return tok(th).G[3]
						}
						return tok(th).Bg
					}
					ui.Box().Style(
						style.Position(style.Absolute),
						style.Top(0),
						style.Right(0),
						style.Bottom(0),
						style.Left(0),
						style.Radius(px(t, radiusControl-2)),
						style.Background(activeBg),
						style.Shadow(style.BoxShadow{Y: 1, Blur: 3, Color: style.RGBA(0, 0, 0, 0.14)}),
						tabIndicatorAnim(matchKey, idx),
					).PassThrough(true)
				})
				tx := ui.Text(label).Style(
					style.SingleLine(true),
					style.TextColor(func() style.Color {
						if dis {
							return tok(c.Theme()).Text3
						}
						if selected.Get() == idx {
							return tok(c.Theme()).Text
						}
						return tok(c.Theme()).Text2
					}),
					style.FontWeight(func() style.Weight {
						if selected.Get() == idx {
							return 500
						}
						return 400
					}),
					colorAnim,
				)
				_ = tx
			})
		}
	})
	return tr
}

// segmentedTabs returns an animated segmented control with an explicit stable
// key used both as its element Key and its Transition.Match identity, so
// route-backed tabs (like Voices Discover | Mine) slide smoothly across
// navigation.
func segmentedTabs(key string, selected *ui.Signal[int], labels ...string) ui.Element {
	return animatedSegmented(selected, tabIndicatorMatchKey{key: key}, labels, nil, nil).Key(key)
}

// defaultSegMatchKey derives a stable Match key from selected (when backed by
// a persistent pointer signal) and labels.
func defaultSegMatchKey(selected *ui.Signal[int], labels []string) tabIndicatorMatchKey {
	return tabIndicatorMatchKey{sig: selected, key: strings.Join(labels, "\x00")}
}

// defaultUnderlineMatchKey derives a stable Match key for underlineTabs.
func defaultUnderlineMatchKey(selected *ui.Signal[int], labels []string) underlineMatchKey {
	return underlineMatchKey{sig: selected, key: strings.Join(labels, "\x00")}
}
