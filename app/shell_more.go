package main

// The sidebar's 「··· 更多」 fold (user, 11-01): a click unfolds More's
// tools (Workflows, Batch dubbing, Calls) under it and the item reads
// 「收起」; a click on that folds them again. Opening one of them from
// elsewhere (⌘K, a link) unfolds it once. The icon rail keeps its menu.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// isMorePage reports whether the sidebar item path is one of More's.
func isMorePage(path string) bool {
	for _, p := range morePages {
		if p.path == path {
			return true
		}
	}
	return false
}

// moreBadge is the badge of "··· More": its pages' (a running batch, a
// live call), the first there is.
func (a *app) moreBadge() string {
	for _, p := range morePages {
		if b := a.navBadge(p.path); b != "" {
			return b
		}
	}
	return ""
}

// moreFold builds More's tools while unfolded, then the fold's own item;
// item builds a page's sidebar item.
func (a *app) moreFold(item func(navPage) ui.Element) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	moreSig := usePtr(a, &a.moreExpanded)
	initCollapseState(moreSig)
	badgeSig := ui.NewMemo(func() string {
		_ = a.rev.Get()
		return a.moreBadge()
	})
	ui.Show(moreSig, func() {
		ui.Column().Key("nav-more-items").Style(s.Gap(px(t, 2)), s.NoShrink(true), collapseMotion(a, moreSig)).Children(func() {
			for _, p := range morePages {
				item(p)
			}
		})
	})
	ui.Dynamic(func() {
		expanded := moreSig.Get()
		label, ic, tipText := i18n.T("More"), icons.MenuDots, i18n.T("More tools")
		if expanded {
			label, ic, tipText = i18n.T("Collapse"), icons.AltArrowUp, i18n.T("Fewer tools")
		}
		it := navItem("/more", ic.Linear, label, false).Style(s.TextColor(k.G[8])).Tooltip(tipText) // shell_nav.go
		if !expanded {
			it.Children(func() {
				ui.Dynamic(func() {
					if b := badgeSig.Get(); b != "" {
						ui.Badge(b)
					}
				})
			})
		}
	})
}

// moreMenu is "··· More"'s menu: the tools the sidebar does not list,
// each with its icon, title and what it does; open closes it.
func (a *app) moreMenu(open *bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	about := map[string]string{
		"/align":     i18n.T("Align audio and text for word-level timestamps"),
		"/workflows": i18n.T("Chain steps: transcribe, translate, speak, export"),
		"/batch":     i18n.T("Dub many videos in one go"),
		"/calls":     i18n.T("Phone calls in a voice, through Twilio"),
	}
	ui.Column().Style(s.Width(px(t, 280)), s.Gap(px(t, 2)), s.Padding(px(t, 4))).Role(ui.RoleList).Label(i18n.T("More tools")).Children(func() {
		ui.Text(i18n.T("More tools")).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.Text3), s.Padding(px(t, 4), px(t, sp2)))
		for _, p := range morePages {
			title := pageTitle(p.path)
			row := ui.ButtonBase().Key("more"+p.path).Style(
				s.Gap(px(t, sp3)),
				s.Align(s.Center),
				s.Padding(px(t, 7), px(t, sp2)),
				s.Radius(px(t, radiusControl)),
				s.Hover(s.Background(k.Hover)),
			).Label(title)
			row.Children(func() {
				ui.Box().Style(s.Width(px(t, 30)), s.Height(px(t, 30)), s.Radius(px(t, radiusControl)), s.BorderWidth(1), s.BorderColor(k.Line), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					ui.Icon(p.icon.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)), s.TextColor(k.Text))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
					ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
						ui.Text(title).Style(s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
						if b := a.navBadge(p.path); b != "" {
							ui.Badge(b)
						}
					})
					ui.Text(about[p.path]).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
				})
			})
			row.OnClick(func() {
				defer a.bump()
				*open = false
				a.navigate(p.path)
			})
		}
	})
}

// navItem is a sidebar item: its icon in the secondary grey, the chosen
// page's in the text colour on the pressed grey, focused or not, hovered
// or not. MyGo 1.0 draws a SidebarItem's icon in the accent, the chosen
// one's in the accent's text colour (white) while the sidebar has the
// focus, with an accent ground under the pointer: 0.10 had a theme of the
// sidebar's own around the items for that (lost in the migration).
func navItem(id string, icon *ui.SVG, label string, chosen bool) ui.Element {
	t := curTheme(ui.Current())
	k := tok(t)
	it := ui.SidebarItem(id, icon, label).Style(s.Radius(px(t, radiusTag)), s.Padding(px(t, 5), px(t, sp2)))
	if chosen {
		return it.IconColor(k.Text).Style(s.Background(k.Pressed), s.FontWeight(600), s.TextColor(k.Text),
			s.Hover(s.Background(k.Pressed)), s.Pressed(s.Background(k.Pressed)))
	}
	return it.IconColor(k.Text2).Style(s.Background(s.Transparent), s.Hover(s.Background(k.G[2])), s.Pressed(s.Background(k.G[3])))
}
