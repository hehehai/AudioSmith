package main

// Shared 650-language searchable selector Popover used by Studio,
// Transcribe, and Time alignment.

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/lang"
)

type langPickerSpec struct {
	keyPrefix     string
	btn           ui.Element
	open          *bool
	query         *string
	selected      string
	width         float32
	listHeight    float32
	supported     []string
	allSupported  bool
	recentRow     bool
	recents       []string
	unsupportedBy string
	onAuto        func()
	onChoose      func(o lang.Option)
}

func (a *app) langPicker(sp langPickerSpec) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	sp.btn.OnClick(func() {
		defer a.bump()
		*sp.open = !*sp.open
	})
	ui.Popover(sp.btn, usePtr(a, sp.open), func(panel ui.Element) {
		panel.Style(popoverMotion())
		langs := lang.All()
		if q := strings.TrimSpace(*sp.query); q != "" {
			langs = lang.Search(q)
		}
		opts := lang.Annotate(langs, sp.supported)
		if sp.allSupported {
			for i := range opts {
				opts[i].Supported, opts[i].ModelCode = true, opts[i].Code
			}
		} else {
			slices.SortStableFunc(opts, func(x, y lang.Option) int {
				switch {
				case x.Supported == y.Supported:
					return 0
				case x.Supported:
					return -1
				}
				return 1
			})
		}
		gapPad := float32(sp1)
		if sp.recentRow {
			gapPad = 6
		}
		ui.Column().Key(sp.keyPrefix+"-picker").Style(style.Width(px(t, sp.width)), style.Gap(px(t, gapPad)), style.Padding(px(t, gapPad))).Children(func() {
			uiTextInput(usePtr(a, sp.query)).Placeholder(i18n.T("Search 650 languages")).Key(sp.keyPrefix + "-search").Label(i18n.T("Search languages")).Style(searchInputRadius(t))
			if sp.recentRow {
				ui.Row().Style(style.Gap(px(t, 6)), style.Wrap(true)).Children(func() {
					uiButton(i18n.T("Auto-detect")).Key(sp.keyPrefix + "-auto").OnClick(func() {
						defer a.bump()
						sp.onAuto()
					})
					for _, code := range sp.recents {
						if code == "" {
							continue
						}
						l, ok := lang.Lookup(code)
						if !ok {
							continue
						}
						mc, supported := lang.Match(sp.supported, code)
						if sp.allSupported {
							mc, supported = code, true
						}
						if !supported {
							continue
						}
						opt := lang.Option{Language: l, Supported: true, ModelCode: mc}
						uiButton(strings.TrimSpace(l.Flag() + " " + l.NameIn(i18n.Locale()))).Key(sp.keyPrefix + "-recent-" + code).OnClick(func() {
							defer a.bump()
							sp.onChoose(opt)
						})
					}
				})
			} else {
				auto := ui.ButtonBase().Key(sp.keyPrefix+"-auto").Style(
					style.Padding(px(t, 5), px(t, sp2)), style.Radius(px(t, radiusControl)), style.Gap(px(t, sp2)), style.Align(style.Center),
					style.Hover(style.Background(k.Hover)),
				).Label(i18n.T("Auto-detect")).OnClick(func() {
					defer a.bump()
					sp.onAuto()
				})
				auto.Children(func() {
					ui.Text(i18n.T("Auto-detect")).Style(style.Grow(1), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					if sp.selected == "" {
						iconMark(icons.Check, k.AccentInk, "")
					}
				})
			}
			list := ui.List(opts, func(o lang.Option) string { return o.Code }, func(o lang.Option, _ ui.ListRow) {
				row := ui.ButtonBase().Key(sp.keyPrefix + "-" + o.Code).Disabled(!o.Supported).Label(o.NameIn(i18n.Locale()))
				if sp.recentRow {
					row.Style(style.Padding(px(t, 4), px(t, 8)), style.Radius(px(t, radiusTag)))
					if o.Supported {
						row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
					}
				} else {
					row.Style(style.Padding(px(t, 4), px(t, sp2)), style.Radius(px(t, radiusControl)), style.Gap(px(t, 6)), style.Align(style.Center))
					if o.Supported {
						row.Style(style.Hover(style.Background(k.Hover)))
					}
				}
				if o.Supported {
					row.OnClick(func() {
						sp.onChoose(o)
						a.bump()
					})
				}
				row.Children(func() {
					ui.Text(o.Flag()).Style(style.Width(px(t, 22)))
					if sp.recentRow {
						muted := style.Palette.TextMuted
						text := style.Palette.Text
						if !o.Supported {
							text = muted
						}
						ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
							name := o.NameIn(i18n.Locale())
							if o.Native != "" && o.Native != name {
								name += " · " + o.Native
							}
							ui.Text(name).Style(style.TextColor(text), style.SingleLine(true), style.Ellipsis("…"))
							if !o.Supported && sp.unsupportedBy != "" {
								ui.Text(i18n.T("Not supported by %s", sp.unsupportedBy)).Style(style.FontSize(px(t, 11)), style.TextColor(muted), style.SingleLine(true), style.Ellipsis("…"))
							}
						})
						ui.Text(o.Code).Style(style.FontSize(px(t, 11)), style.TextColor(muted))
						return
					}
					color := k.Text
					if !o.Supported {
						color = k.Text3
					}
					ui.Text(o.NameIn(i18n.Locale())).Style(style.TextColor(color), style.Grow(1), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					if o.Code == sp.selected {
						iconMark(icons.Check, k.AccentInk, "")
					}
					ui.Text(o.Code).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
				})
			})
			if sp.listHeight > 0 {
				list.Key(sp.keyPrefix + "-list").Style(style.Height(func() float32 { return min(px(t, sp.listHeight), c.Size().Get().Height*0.45) }))
			}
		})
	})
}
