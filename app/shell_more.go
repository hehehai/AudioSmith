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

// moreFold builds More's tools while unfolded, then the fold's own item;
// item builds a page's sidebar item.
func (a *app) moreFold(item func(navPage, string) ui.Element) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	moreSig := usePtr(a, &a.moreExpanded)
	initCollapseState(moreSig)
	ui.Show(moreSig, func() {
		ui.Column().Key("nav-more-items").Style(s.Gap(px(t, 2)), s.NoShrink(true), collapseMotion(a, moreSig)).Children(func() {
			for _, p := range morePages {
				item(p, a.navBadge(p.path))
			}
		})
	})
	ui.Dynamic(func() {
		expanded := moreSig.Get()
		label, ic, tipText, badge := i18n.T("More"), icons.MenuDots, i18n.T("More tools"), a.moreBadge()
		if expanded {
			label, ic, tipText, badge = i18n.T("Collapse"), icons.AltArrowUp, i18n.T("Fewer tools"), ""
		}
		it := navItem("/more", ic.Linear, label, false).Style(s.TextColor(k.G[8])).Tooltip(tipText) // shell_nav.go
		if badge != "" {
			it.Children(func() { ui.Badge(badge) })
		}
	})
}
