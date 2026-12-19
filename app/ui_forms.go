package main

// The kit's forms and dialogs (ui_kit.go): segmented controls, the number
// input, popovers with a footer, and the dialog frame.

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// segmentedStyle returns a styled segmented control with a sliding active
// indicator pill (ui_transitions.go), unified corner radii and crisp active
// contrast.
func segmentedStyle(selected *ui.Signal[int], labels ...string) ui.Element {
	return animatedSegmented(selected, defaultSegMatchKey(selected, labels), labels, nil, nil)
}

// segmentedFit is a styled ui.Segmented as wide as its segments, for a
// form's column: there a plain Segmented stretches across, its segments
// keeping their width and leaving the rest of the track empty.
func segmentedFit(selected *ui.Signal[int], labels ...string) ui.Element {
	return segmentedStyle(selected, labels...).Style(style.AlignSelf(style.Start))
}

// numOpts configure numberInput (set before it is built: Disabled also
// disables its steps). Width is the whole control's.
type numOpts struct {
	Label, Tooltip string
	Width          float32 // of the whole control; 0 for the default
	Disabled       bool
	Grow           bool // take the width the row leaves
	OnChange       func(float64)
}

// numberInput is a field for value in [lo, hi] by step, with a − and +
// as one stepper beside it, the field's height and in Solar's icons.
func numberInput(value *ui.Signal[float64], lo, hi, step float64, o numOpts) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	decimals := 0
	if s := strconv.FormatFloat(step, 'f', -1, 64); strings.Contains(s, ".") {
		decimals = len(s) - strings.IndexByte(s, '.') - 1
	}
	format := func(v float64) string { return strconv.FormatFloat(v, 'f', decimals, 64) }
	set := func(v float64) {
		v = math.Max(lo, math.Min(hi, v))
		p := math.Pow(10, float64(decimals))
		v = math.Round(v*p) / p
		if v != value.Peek() {
			value.Set(v)
			if o.OnChange != nil {
				o.OnChange(v)
			}
		}
	}
	text := ui.NewSignal(format(value.Peek()))
	row := ui.Row().Style(style.Gap(px(t, 4)), style.Align(style.Stretch), style.NoShrink(true))
	row.Children(func() {
		w := px(t, 80)
		if o.Width > 0 {
			w = max(o.Width-px(t, 4+28*2+3), px(t, 56))
		}
		in := uiTextInput(text)
		in.Key("field").Label(o.Label).Disabled(o.Disabled).Style(
			style.Grow(1),
			style.Shrink(1),
			style.MinWidth(px(t, 56)),
			style.Width(w),
		).OnChange(func() {
			if v, err := strconv.ParseFloat(strings.TrimSpace(text.Peek()), 64); err == nil && v >= lo && v <= hi {
				set(v)
			}
		}).OnShortcut(0, ui.KeyUp, func() {
			set(value.Peek() + step)
			text.Set(format(value.Peek()))
		}).OnShortcut(0, ui.KeyDown, func() {
			set(value.Peek() - step)
			text.Set(format(value.Peek()))
		}).OnFocus(func(focused bool) {
			if !focused {
				text.Set(format(value.Peek()))
			}
		})
		ui.Watch(func() string {
			v := value.Get()
			if in.Focused() {
				return text.Peek()
			}
			return format(v)
		}, func(s, _ string) {
			if text.Peek() != s {
				text.Set(s)
			}
		})
		ui.Row().Key("steps").Style(style.Align(style.Stretch), style.Radius(px(t, radiusControl)), style.BorderWidth(1), style.BorderColor(k.Line), style.NoShrink(true)).Children(func() {
			step1 := func(key string, ic icons.Icon, label string, delta float64, atLimit func() bool) {
				b := ui.ButtonBase().Key(key).Style(
					style.Width(px(t, 28)),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Hover(style.Background(k.Hover)),
					style.Pressed(style.Background(k.Pressed)),
				).Label(label).Tooltip(label).Disabled(func() bool {
					return o.Disabled || atLimit()
				}).OnClick(func() {
					set(value.Peek() + delta)
					text.Set(format(value.Peek()))
				})
				b.Children(func() {
					ui.Icon(ic.Linear).Style(
						style.Width(px(t, 14)),
						style.Height(px(t, 14)),
						style.TextColor(func() style.Color {
							if o.Disabled || atLimit() {
								return k.Text3
							}
							return k.Text2
						}),
					)
				})
			}
			step1("minus", icons.Minus, i18n.T("Decrease"), -step, func() bool { return value.Get() <= lo })
			ui.Box().Style(style.Width(1), style.Background(k.Line))
			step1("plus", icons.Add, i18n.T("Increase"), step, func() bool { return value.Get() >= hi })
		})
	})
	if o.Tooltip != "" {
		row.Tooltip(o.Tooltip)
	}
	if o.Grow {
		row.Style(style.Grow(1), style.MinWidth(0))
	}
	return row
}

// segmentedSome is ui.Segmented (as wide as its segments, as
// segmentedFit) whose segments may be off: off[i] true greys segment i
// out, and tips[i] ("" for none) says why, as its tooltip.
func segmentedSome(selected *ui.Signal[int], labels []string, off []bool, tips []string) ui.Element {
	return animatedSegmented(selected, defaultSegMatchKey(selected, labels), labels, off, tips).Style(style.AlignSelf(style.Start))
}

// dialogFrameDynamic is a dialog in the look of the Settings dialog: a
// panel over the blurred, dimmed page, at most width wide and as tall as
// its content up to the window's height less margins, with a title row
// (title, a caption under it, "" for none, and ×), body in a scroll, and
// footer pinned under a hairline. Header, body, and footer refresh
// reactively while the outer DialogBase stays mounted (avoiding
// enter-animation flicker on a.bump). Escape, a click beside it or ×
// close it.
func dialogFrameDynamic(key string, open *ui.Signal[bool], header func() (string, string), width func(*ui.Theme) float32, body, footer func()) {
	c := ui.Current()
	winSize := c.Size()
	a := headerNav.app
	modalDialogBase(open, func(backdrop, panel ui.Element) {
		initTitle, _ := header()
		panel.Key(key).Style(
			style.Dynamic(func() style.Attr {
				t := c.Theme()
				k := tok(t)
				sz := winSize.Get()
				margin := px(t, sp6)
				return style.Of(
					style.Width(min(sz.Width-2*margin, width(t))),
					style.MaxHeight(sz.Height-2*margin),
					style.Radius(px(t, radiusDialog)),
					style.Background(k.Bg),
					style.Overflow(style.Clip),
					style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 48, Spread: 0, Color: style.RGBA(0, 0, 0, 0.28)}),
				)
			}),
			modalMotion(),
		).Label(initTitle)
		ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				if a != nil && a.rev != nil {
					_ = a.rev.Get()
				}
				t := c.Theme()
				k := tok(t)
				title, sub := header()
				ui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Padding(px(t, sp4), px(t, sp3), px(t, sp2), px(t, sp6)), style.Gap(px(t, sp2))).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2))).Children(func() {
						sectionHeading(title)
						if sub != "" {
							truncText(sub).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
						}
					})
					iconButton(icons.Close, i18n.T("Close")).Key("close").OnClick(func() {
						open.Set(false)
					})
				})
			})
			scrollView(a, key+"-body").Style(style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
				ui.Dynamic(func() {
					if a != nil && a.rev != nil {
						_ = a.rev.Get()
					}
					t := c.Theme()
					ui.Column().Style(style.Padding(px(t, sp2), px(t, sp6), px(t, sp4)), style.Gap(px(t, sp2))).Children(body)
				})
			})
			ui.Box().Style(style.Height(1), style.Dynamic(func() style.Attr { return style.Background(tok(c.Theme()).Line) }), style.NoShrink(true))
			ui.Dynamic(func() {
				if a != nil && a.rev != nil {
					_ = a.rev.Get()
				}
				t := c.Theme()
				ui.Row().Key(key+"-footer").Style(style.NoShrink(true), style.Align(style.Center), style.Padding(px(t, sp3), px(t, sp6)), style.Gap(px(t, sp2))).Children(footer)
			})
		})
	})
}

// confirmAlertSig shows a two-button confirmation AlertDialog driven by open.
// When destructive is true, the action button uses danger styling and Cancel
// keeps default keyboard focus.
func (a *app) confirmAlertSig(open *ui.Signal[bool], title, body, action string, destructive bool, onCancel, onConfirm func()) {
	ui.AlertDialog(open, title, body,
		ui.AlertButton{Label: i18n.T("Cancel"), OnClick: onCancel},
		ui.AlertButton{Label: action, Destructive: destructive, OnClick: onConfirm},
	)
}

// confirmAlert shows a two-button confirmation AlertDialog bound to *open.
// Closing clears *open and refreshes the view; confirming also runs onConfirm.
func (a *app) confirmAlert(open *bool, title, body, action string, destructive bool, onConfirm func()) {
	a.confirmAlertSig(usePtr(a, open), title, body, action, destructive,
		func() {
			*open = false
			a.bump()
		},
		func() {
			*open = false
			if onConfirm != nil {
				onConfirm()
			}
			a.bump()
		},
	)
}
