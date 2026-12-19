package main

// Pieces of the kit the 0.5 structure needs (F1: Home, Voices, New
// voice), in the current tokens: underline tabs, the tool tile, the round
// submit of a composer, the entry card, and ghost rows.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// underlineTabs is a row of tabs, of which selected is the chosen one,
// with a sliding indicator underline powered by MyGo Transition.Match.
func underlineTabs(selected *ui.Signal[int], labels ...string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	tabs := ui.TabsBase(selected)
	list := tabs.List.Style(
		s.Gap(px(t, sp5)),
		s.Align(s.Stretch),
		s.Shrink(0),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(k.Line),
	)
	matchKey := defaultUnderlineMatchKey(selected, labels)
	colorAnim := tabColorMotion()
	barH := px(t, 3)
	list.Children(func() {
		for i, label := range labels {
			idx := i
			tab := tabs.Tab().Style(
				s.Padding(px(t, 7), px(t, 2), px(t, 9)),
				s.TextColor(func() s.Color {
					if selected.Get() == idx {
						return k.Text
					}
					return k.Text2
				}),
				s.Hover(s.TextColor(k.Text)),
				colorAnim,
			).Label(label)
			tab.Children(func() {
				ui.Text(label).Style(
					s.SingleLine(true),
					s.FontWeight(func() s.Weight {
						if selected.Get() == idx {
							return 600
						}
						return 400
					}),
				)
				ui.Show(func() bool { return selected.Get() == idx }, func() {
					ui.Box().Style(
						s.Position(s.Absolute),
						s.Left(0),
						s.Right(0),
						s.Bottom(0),
						s.Height(barH),
						s.Radius(barH/2),
						s.Background(k.Ink),
						tabIndicatorAnim(matchKey, idx),
					).PassThrough(true)
				})
			})
		}
	})
	return list
}

// toolTile is a tool to open (Speech, Clone, Dub…): its icon in a 44 px
// outlined square, and one word under it.
func toolTile(ic icons.Icon, label string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	hov := ui.NewSignal(false)
	b := ui.ButtonBase().Style(
		s.Direction(s.Vertical),
		s.Gap(px(t, 6)),
		s.Align(s.Center),
		s.Width(px(t, 64)),
		s.NoShrink(true),
	).Label(label).OnHover(func(in bool) { hov.Set(in) })
	b.Children(func() {
		sq := ui.Box().Style(
			s.Width(px(t, 44)),
			s.Height(px(t, 44)),
			s.Radius(px(t, radiusCard)),
			s.BorderWidth(1),
			s.BorderColor(k.Line),
			s.Background(func() s.Color {
				if hov.Get() {
					return k.Hover
				}
				return k.Bg
			}),
			s.Align(s.Center),
			s.Justify(s.Center),
		)
		sq.Children(func() {
			ui.Icon(ic.Linear).Style(s.Width(px(t, 20)), s.Height(px(t, 20)), s.TextColor(k.Text))
		})
		ui.Text(label).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(px(t, 64)))
	})
	return b
}

// submitButton is the round submit button at the right end of a composer.
func submitButton(tip string, ready bool) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	d := headerControlH(t)
	face, fg := k.G[3], k.Text3
	b := ui.ButtonBase().Style(
		s.Width(d),
		s.Height(d),
		s.Radius(d/2),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	).Label(tip).Tooltip(tip).Disabled(!ready)
	if ready {
		face, fg = k.Ink, k.OnInk
		b.Style(
			s.Background(face),
			s.Hover(s.Background(k.InkHover)),
			s.Pressed(s.Background(k.InkPressed)),
		)
	} else {
		b.Style(s.Background(face))
	}
	b.Children(func() {
		ui.Icon(icons.ArrowUp.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)), s.TextColor(fg))
	})
	return b
}

// ghostRows is the empty state of a list: rows of grey bars.
func ghostRows(rows int, ic icons.Icon, title, body string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	bar := k.G[3]
	return ui.Column().Style(s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
		for i := range rows {
			fade := 1 - float32(i)/float32(rows)
			ui.Row().Key(i).Style(s.Height(px(t, listRowH)), s.Gap(px(t, sp3)), s.Align(s.Center), s.Padding(0, px(t, sp2)), s.Radius(px(t, radiusControl)), s.Opacity(fade)).Children(func() {
				ui.Box().Style(s.Width(px(t, listThumbD)), s.Height(px(t, listThumbD)), s.Radius(px(t, radiusControl)), s.Background(bar), s.NoShrink(true))
				ui.Column().Style(s.Gap(px(t, 6)), s.Grow(1)).Children(func() {
					ui.Box().Style(s.Height(px(t, 8)), s.Width(px(t, float32(150-20*(i%3)))), s.Radius(px(t, 4)), s.Background(bar))
					ui.Box().Style(s.Height(px(t, 6)), s.Width(px(t, float32(90+25*(i%2)))), s.Radius(px(t, 3)), s.Background(bar))
				})
				ui.Box().Style(s.Height(px(t, 8)), s.Width(px(t, 56)), s.Radius(px(t, 4)), s.Background(bar), s.NoShrink(true))
			})
		}
		ui.Column().Style(s.Gap(px(t, 6)), s.Align(s.Center), s.Padding(px(t, sp4), px(t, sp6))).Children(func() {
			ui.Icon(ic.Linear).Style(s.Width(px(t, 22)), s.Height(px(t, 22)), s.TextColor(k.Text3))
			ui.Text(title).Style(s.FontWeight(600), s.TextAlign(s.Center))
			if body != "" {
				ui.Text(body).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.TextAlign(s.Center), s.MaxWidth(px(t, 420)))
			}
		})
	})
}

// selectorRowFace is the inside of a selector row.
func selectorRowFace(id, name, sub string, img *ui.Bitmap, warn bool, hover *ui.Signal[bool]) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	voiceAvatar(voiceOrbOpts{ID: id, Name: name, Img: img, Size: 24, Hover: hover})
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
		tx := ui.Text(name).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
		if warn {
			tx.Style(s.TextColor(s.Palette.Warning))
		}
		if sub != "" {
			ui.Text(sub).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text2), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
		}
	})
	ui.Icon(icons.AltArrowRight.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text2), s.NoShrink(true))
}

// stepper is a guided flow's step indicator.
func stepper(key string, labels []string, cur int, back func(i int)) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key(key).Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true), s.NoShrink(true)).Role(ui.RoleGroup).Label(i18n.T("Steps")).Children(func() {
		for i, label := range labels {
			idx := i
			if i > 0 {
				ui.Box().Style(s.Width(px(t, 24)), s.Height(1), s.Background(k.Line), s.NoShrink(true))
			}
			done, on := i < cur, i == cur
			face := func() {
				d := px(t, 22)
				dot := ui.Box().Style(s.Width(d), s.Height(d), s.Radius(d/2), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
				col := k.Text2
				switch {
				case on:
					dot.Style(s.Background(k.Ink))
				case done:
					dot.Style(s.Background(k.Pressed))
					col = k.Text
				default:
					dot.Style(s.BorderWidth(1), s.BorderColor(k.Line))
				}
				dot.Children(func() {
					switch {
					case done:
						ui.Icon(icons.Check.Linear).Style(s.Width(px(t, 12)), s.Height(px(t, 12)), s.TextColor(col))
					case on:
						ui.Text(itoa(idx+1)).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.OnInk))
					default:
						ui.Text(itoa(idx+1)).Style(s.FontSize(px(t, fsMicro)), s.TextColor(col))
					}
				})
				tx := ui.Text(label).Style(s.FontSize(px(t, fsCaption)), s.SingleLine(true))
				if on {
					tx.Style(s.FontWeight(600))
				} else {
					tx.Style(s.TextColor(k.Text2))
				}
			}
			if done && back != nil {
				b := ui.ButtonBase().Key(idx).Style(
					s.Gap(px(t, 6)),
					s.Align(s.Center),
					s.Hover(s.TextColor(k.Text), s.Underline(true)),
				).Label(i18n.T("Back to “%s”", label)).OnClick(func() {
					back(idx)
				})
				b.Children(face)
				continue
			}
			row := ui.Row().Key(idx).Style(s.Gap(px(t, 6)), s.Align(s.Center))
			if on {
				row.Role(ui.RoleGroup).Label(i18n.T("Step %d of %d: %s", idx+1, len(labels), label))
			}
			row.Children(face)
		}
	})
}
