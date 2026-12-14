package main

// The kit's forms and dialogs (ui_kit.go): segmented controls, the number
// input, popovers with a footer, and the dialog frame.

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// selectValue shows labels but commits the corresponding ID. An unknown
// ID displays the first option without editing the model. Only the label
// is local to this mount; no pointer binding or change watcher is needed.
func selectValue[T comparable](key, label string, current T, ids []T, labels []string, set func(T)) ui.Element {
	n := min(len(ids), len(labels))
	if n == 0 {
		return ui.Select(ui.NewSignal(""), []string{}).Key(key).Label(label).Disabled(true)
	}
	ids, labels = ids[:n], labels[:n]
	selected := ui.NewSignal(labels[max(slices.Index(ids, current), 0)])
	return ui.Select(selected, labels).Key(key).Label(label).OnChange(func() {
		if i := slices.Index(labels, selected.Peek()); i >= 0 {
			set(ids[i])
		}
	})
}

func selectField[T comparable](key, label string, locked bool, current T, ids []T, labels []string, set func(T)) {
	ui.Field(label, func() {
		field := selectValue(key, label, current, ids, labels, set)
		if locked {
			field.Disabled(true)
		}
	})
}

// switchValue and segmentedValue are for settings saved on change. As
// with selectValue, the model is authoritative when the form reopens.
func switchValue(key, label string, current bool, set func(bool)) {
	value := ui.NewSignal(current)
	ui.Switch(value, "").Key(key).Label(label).OnChange(func() { set(value.Peek()) })
}

func segmentedValue[T comparable](key, label string, current T, ids []T, labels []string, set func(T)) {
	selected := ui.NewSignal(max(slices.Index(ids, current), 0))
	ui.Segmented(selected, labels...).Key(key).Label(label).OnChange(func() {
		if i := selected.Peek(); i >= 0 && i < len(ids) {
			set(ids[i])
		}
	})
}

// segmentedFit is ui.Segmented as wide as its segments, for a form's
// column: there a plain Segmented stretches across, its segments keeping
// their width and leaving the rest of the track empty.
func segmentedFit(selected *ui.Signal[int], labels ...string) ui.Element {
	return ui.Segmented(selected, labels...).Style(style.AlignSelf(style.Start))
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
		in := ui.TextInput(text)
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
					ui.Icon(ic.Linear()).Style(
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
	c := ui.Current()
	t := curTheme(c)
	parts := ui.SegmentedBase(selected)
	tr := parts.Group.Style(
		style.AlignSelf(style.Start),
		style.Shrink(0),
		style.Align(style.Stretch),
		style.Padding(t.Space(0.5)),
		style.Gap(t.Space(0.5)),
		style.Radius(t.Radius),
		style.Background(style.Palette.Surface),
		style.BorderWidth(1),
		style.BorderColor(style.Palette.Border),
	)
	tr.Children(func() {
		for i, label := range labels {
			idx := i
			dis := i < len(off) && off[i]
			seg := parts.Segment().Style(
				style.Padding(t.Space(1), t.Space(3)),
				style.Radius(max(t.Radius-t.Space(0.5), 0)),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Dynamic(func() style.Attr {
					if selected.Get() == idx {
						face := style.Palette.Background
						if c.Theme().Dark {
							face = style.Palette.SurfacePressed
						}
						return style.Of(
							style.Background(face),
							style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: style.RGBA(0, 0, 0, 0.12)}),
						)
					}
					return style.Attr{}
				}),
			).Label(label)
			if dis {
				seg.Disabled(true)
			} else {
				seg.Style(
					style.Hover(style.Background(style.Palette.SurfaceHover)),
					style.Pressed(style.Background(style.Palette.SurfacePressed)),
				)
			}
			if i < len(tips) && tips[i] != "" {
				seg.Tooltip(tips[i])
			}
			seg.Children(func() {
				tx := ui.Text(label).Style(style.SingleLine(true))
				if dis {
					tx.Style(style.TextColor(tok(t).Text3))
				}
			})
		}
	})
	return tr
}

// dialogFrame is a dialog in the look of the Settings dialog: a panel
// over the dimmed page, at most width wide and as tall as its content up
// to the window's height less margins, with a title row (title, a
// caption under it, "" for none, and ×), body in a scroll, and footer
// pinned under a hairline. Escape, a click beside it or × close it.
func dialogFrame(key string, open *ui.Signal[bool], title, sub string, width float32, body, footer func()) {
	c := ui.Current()
	winSize := c.Size()
	t := c.Theme()
	k := tok(t)
	margin := px(t, sp6)
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.32)))
		panel.Key(key).Style(
			style.Width(func() float32 { return min(winSize.Get().Width-2*margin, width) }),
			style.MaxHeight(func() float32 { return winSize.Get().Height - 2*margin }),
			style.Radius(px(t, radiusDialog)),
			style.Background(k.Bg),
			style.Overflow(style.Clip),
			style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 48, Spread: 0, Color: style.RGBA(0, 0, 0, 0.28)}),
		).Label(title)
		ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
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
			ui.ScrollView().Key(key+"-body").Style(style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Padding(px(t, sp2), px(t, sp6), px(t, sp4)), style.Gap(px(t, sp2))).Children(body)
			})
			ui.Box().Style(style.Height(1), style.Background(k.Line), style.NoShrink(true))
			ui.Row().Key(key+"-footer").Style(style.NoShrink(true), style.Align(style.Center), style.Padding(px(t, sp3), px(t, sp6)), style.Gap(px(t, sp2))).Children(footer)
		})
	})
}
