package main

// Global motion and transition helpers (MyGo 1.0 native motion APIs).
// Every transition respects both the OS ReduceMotion preference and
// AudioSmith's Appearance.ReduceMotion setting (and disables motion in
// headless tests unless a.testMotion is set).

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const (
	motionModalDur   = 180 * time.Millisecond
	motionPopoverDur = 130 * time.Millisecond
	motionSidebarDur = 190 * time.Millisecond
	motionPageDur    = 150 * time.Millisecond

	tooltipDelay   = 750 * time.Millisecond
	tooltipFadeIn  = 180 * time.Millisecond
	tooltipFadeOut = 120 * time.Millisecond

	// modalBackdropBlur is the native backdrop blur sigma (DIPs) behind
	// modal dialogs and sheets.
	modalBackdropBlur float32 = 6
)

// modalBackdropShader blurs the window content behind a modal scrim and
// composites a soft dimming tint over it (premultiplied RGBA output).
var modalBackdropShader = shader.MustCompile(`package main

var Tint vec4

func Fragment(dst vec4, pos vec2) vec4 {
	b := backdropSample(pos)
	return vec4(b.rgb*(1-Tint.a)+Tint.rgb*Tint.a, b.a*(1-Tint.a)+Tint.a)
}
`)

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
		style.Enter(style.Opacity(0), style.Scale(0.96), style.Y(8)),
		style.Exit(style.Opacity(0), style.Scale(0.97), style.Y(6)),
		ui.Animate(modalTransition),
	)
}

// modalBackdropTint returns the soft dimming veil color for modal
// backdrops in the current theme.
func modalBackdropTint(t *ui.Theme) style.Color {
	if t != nil && t.Dark {
		return style.RGBA(0, 0, 0, 0.44)
	}
	return style.RGBA(0, 0, 0, 0.26)
}

// applyModalBackdrop draws a softly dimmed, natively blurred backdrop
// mask behind a modal dialog. The backdrop's Background is left unset so
// backdropSample reads the window content underneath; opacity transitions
// on the backdrop fade the blur+scrim smoothly with the panel.
func applyModalBackdrop(backdrop ui.Element, tint ...style.Color) {
	c := ui.Current()
	backdrop.Draw(func(p *ui.Painter, r ui.Rect) {
		col := modalBackdropTint(c.Theme())
		if len(tint) > 0 && tint[0].IsSet() {
			col = tint[0]
		}
		modalBackdropShader.Draw(p, r, shader.Options{
			BackdropBlur: modalBackdropBlur,
			Uniforms:     map[string]any{"Tint": col},
		})
	})
}

// modalDialogBase opens a modal layer with the unified blurred backdrop
// mask. Callers style the panel (including modalMotion) and any backdrop
// alignment/padding.
func modalDialogBase(open *ui.Signal[bool], fn func(backdrop, panel ui.Element)) {
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		applyModalBackdrop(backdrop)
		fn(backdrop, panel)
	})
}

// modalDialog opens a standard themed dialog with the unified blurred
// backdrop mask and enter/exit transition.
func modalDialog(open *ui.Signal[bool], fn func(panel ui.Element)) {
	c := ui.Current()
	modalDialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Padding(24))
		panel.Style(
			style.Dynamic(func() style.Attr {
				t := c.Theme()
				return style.Of(
					style.MinWidth(280), style.MaxWidth(560),
					style.Padding(20), style.Gap(12),
					style.Radius(px(t, radiusDialog)),
					style.Background(style.Palette.Background),
					style.BorderWidth(1), style.BorderColor(style.Palette.Border),
					style.Shadow(style.BoxShadow{Y: 12, Blur: 40, Color: style.RGBA(0, 0, 0, 0.25)}),
				)
			}),
			modalMotion(),
		)
		fn(panel)
	})
}

// modalAlertDialog shows a confirmation dialog with the unified blurred
// backdrop mask and enter/exit transition, preserving AlertDialog's
// accessible role, default/destructive button styling, and Escape close.
func modalAlertDialog(open *ui.Signal[bool], title, message string, buttons ...ui.AlertButton) {
	modalAlertDialogDynamic(open, func() (string, string, []ui.AlertButton) {
		return title, message, buttons
	})
}

// modalAlertDialogDynamic is modalAlertDialog for persistent dialogs
// whose title, message, or buttons depend on live app state.
func modalAlertDialogDynamic(open *ui.Signal[bool], build func() (title, message string, buttons []ui.AlertButton)) {
	c := ui.Current()
	a := headerNav.app
	modalDialogBase(open, func(backdrop, panel ui.Element) {
		size := c.Size()
		backdrop.Style(style.Padding(24))
		initTitle, _, _ := build()
		panel.Role(ui.RoleAlertDialog).Label(initTitle).Style(
			style.Dynamic(func() style.Attr {
				t := c.Theme()
				room := max(size.Get().Width-48, 0)
				return style.Of(
					style.MinWidth(min(280, room)), style.MaxWidth(min(420, room)),
					style.Padding(20), style.Gap(12),
					style.Radius(px(t, radiusDialog)),
					style.Background(style.Palette.Background),
					style.BorderWidth(1), style.BorderColor(style.Palette.Border),
					style.Shadow(style.BoxShadow{Y: 12, Blur: 40, Color: style.RGBA(0, 0, 0, 0.25)}),
				)
			}),
			modalMotion(),
		)
		ui.Dynamic(func() {
			if a != nil && a.rev != nil {
				_ = a.rev.Get()
			}
			title, message, buttons := build()
			def := -1
			for i, b := range buttons {
				if !b.Destructive {
					def = i
				}
			}
			t := c.Theme()
			ui.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(t.FontSize+2))
			if message != "" {
				ui.Text(message).Style(style.TextColor(style.Palette.TextMuted))
			}
			ui.Row().Style(style.Gap(8), style.Wrap(true), style.Justify(style.End), style.Padding(8, 0, 0, 0)).Children(func() {
				for i, b := range buttons {
					btn := b
					var el ui.Element
					if i == def {
						el = ui.PrimaryButton(btn.Label).AutoFocus()
					} else {
						el = ui.Button(btn.Label)
					}
					el.Style(style.MaxWidth(style.Fill))
					if btn.Destructive {
						el.Style(style.TextColor(style.Palette.Danger))
					}
					el.OnClick(func() {
						open.Set(false)
						if btn.OnClick != nil {
							btn.OnClick()
						}
					})
				}
			})
		})
	})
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
