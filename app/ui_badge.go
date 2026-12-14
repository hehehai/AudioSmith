package main

// Meta badges (thread #129; user, 11-01): a row's meta value that a
// filter of its list knows — a voice's language, gender and age, use, a
// project's type, an asset's source, a dub's language — is a small
// rounded chip on a faint fill, its icon (or a flag) and its text; a
// click filters the whole list by it, and a click on the badge of the
// filter already set clears it.

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// badgeSpec is a meta badge.
type badgeSpec struct {
	key      string
	ic       icons.Icon // before the text (noIcon: none, a language's flag leads)
	value    string     // the text, the value filtered by
	on       bool       // the list is filtered by this value now
	small    bool       // a card's badge: micro type, tighter
	noShrink bool       // keep full width (e.g. language badge next to a wider use badge)
	onClick  func()
}

// badgeTip is a badge's tooltip and label: 「按『中文』筛选」, or
// 「清除『中文』筛选」 while on.
func badgeTip(value string, on bool) string {
	value = noFlag(value)
	if on {
		return i18n.T("Clear the “%s” filter", value)
	}
	return i18n.T("Filter by “%s”", value)
}

// noFlag is s without the flag a language's name leads with.
func noFlag(s string) string {
	if r, _ := utf8.DecodeRuneInString(s); r >= 0x1F1E6 && r <= 0x1F1FF {
		if _, rest, ok := strings.Cut(s, " "); ok {
			return rest
		}
	}
	return s
}

// metaBadge is a badge. An empty value shows nothing.
func metaBadge(s badgeSpec) ui.Element {
	if s.value == "" {
		return ui.Element{}
	}
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	tip := badgeTip(s.value, s.on)
	padY, padX, fs, is := px(t, 2), px(t, 7), px(t, fsCaption), px(t, 12)
	if s.small {
		padY, padX, fs, is = px(t, 1), px(t, 5), px(t, fsMicro), px(t, 11)
	}
	bg := k.BadgeFill
	col := k.Text2
	if s.on {
		bg = k.ActPressed
		col = k.Text
	}
	shrink := style.Shrink(1)
	if s.noShrink {
		shrink = style.NoShrink(true)
	}
	b := ui.ButtonBase().Key(s.key).Style(
		style.Padding(padY, padX),
		style.Gap(px(t, 4)),
		style.Align(style.Center),
		style.Radius(px(t, 6)),
		style.MinWidth(0),
		shrink,
		style.Background(bg),
		style.Hover(style.Background(k.ActHover)),
		style.Pressed(style.Background(k.ActPressed)),
	).Label(tip).Tooltip(tip).Checked(s.on)
	if s.on {
		b.Style(style.Hover(style.Background(k.ActPressed)))
	}
	if s.onClick != nil {
		b.OnClick(s.onClick)
	}
	b.Children(func() {
		if image := s.ic.Linear(); image != nil {
			ui.Icon(image).Style(style.Width(is), style.Height(is), style.TextColor(k.Text3), style.NoShrink(true))
		}
		if s.noShrink {
			ui.Text(s.value).Style(style.FontSize(fs), style.TextColor(col), style.SingleLine(true), style.NoShrink(true))
		} else {
			ui.Text(s.value).Style(style.FontSize(fs), style.TextColor(col), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		}
	})
	return b
}

// badgeCell is a row's meta column w DIPs wide holding badges (and a
// countPill): the room stays when it is empty, so the columns line up.
func badgeCell(key string, w float32, children func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Key(key).Style(style.Width(px(t, w)), style.NoShrink(true), style.Gap(px(t, 4)), style.Align(style.Center), style.MinWidth(0)).Children(children)
}

// badgeMore is a badge cell's muted "+n" whose tooltip names all the
// values (tip).
func badgeMore(n int, tip string) {
	if n <= 0 {
		return
	}
	ui.Box().Key("more").Tooltip(tip).Label(tip).Style(style.NoShrink(true)).Children(func() { countPill(n) })
}
