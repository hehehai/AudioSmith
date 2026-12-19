package main

// Mine's meta badges and language filter (thread #129, ui_badge.go): a
// voice's kind sets the type filter (全部/克隆/设计/收藏) to it, its
// language the language filter. That filter shows over the table while
// it filters, a menu of the languages the library's voices speak (the
// header has no room for it beside the type filter), and in the narrow
// header's ⋯ when they speak more than one. Another click on the badge
// of the filter set clears it.

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// mineKindOf is the type filter that lists v by its kind, kindAll when
// none does (a portable copy, a built-in speaker not from Discover).
func mineKindOf(v *core.Voice) int {
	switch {
	case fromDiscover(v):
		return kindSaved
	case isPortable(v):
		return kindAll
	case v.Kind == core.VoiceCloned:
		return kindCloned
	case v.Kind == core.VoiceDesigned:
		return kindDesigned
	}
	return kindAll
}

// mineKindBadge is a voice's kind: a badge when a type filter lists it,
// else a plain value.
func (a *app) mineKindBadge(v *core.Voice) {
	kind := mineKindOf(v)
	if kind == kindAll {
		metaCell(icons.Tag, i18n.T("Kind"), mineKind(v), 112)
		return
	}
	on := a.voiceKind == kind
	metaBadge(badgeSpec{key: "b-kind", ic: icons.Tag, value: mineKind(v), on: on, onClick: func() {
		a.voiceKind = ifInt(on, kindAll, kind)
		a.bump()
	}})
}

// mineLangBadge is a voice's language (with its flag) as a badge.
func (a *app) mineLangBadge(v *core.Voice) {
	if v.Language == "" {
		return
	}
	on := a.voiceLang == v.Language
	metaBadge(badgeSpec{key: "b-lang", ic: noIcon, value: langName(v.Language), on: on, onClick: func() {
		a.voiceLang = ifStr(on, "", v.Language)
		a.bump()
	}})
}

// mineLangs are the languages the library's voices speak, sorted.
func (a *app) mineLangs() []string {
	var out []string
	for _, v := range a.voices {
		if v.Language != "" && !slices.Contains(out, v.Language) {
			out = append(out, v.Language)
		}
	}
	slices.Sort(out)
	return out
}

// mineLangShown reports whether the narrow header's ⋯ offers the
// language filter.
func (a *app) mineLangShown() bool { return a.voiceLang != "" || len(a.mineLangs()) > 1 }

// mineLangFilter is the language filter over the table, while it
// filters: 「语言：🇨🇳 中文 ⌄」, its menu, and Reset.
func (a *app) mineLangFilter() {
	c := ui.Current()
	if a.voiceLang == "" {
		return
	}
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("voices-lang-row").Style(s.Gap(px(t, sp1)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		label := i18n.T("%s: %s", i18n.T("Language"), langName(a.voiceLang))
		dropButton(icons.Global, label).Style(s.Background(k.Pressed)).Tooltip(label).Menu(a.mineLangMenu)
		ghostIconButton(icons.Restart, i18n.T("Reset")).OnClick(func() {
			defer a.bump()
			a.voiceLang = ""
		})
	})
}

// mineLangMenu is the language filter's menu.
func (a *app) mineLangMenu(m *ui.Menu) {
	m.Item(i18n.T("All languages")).Checked(a.voiceLang == "").OnClick(func() {
		defer a.bump()
		a.voiceLang = ""
	})
	for _, l := range a.mineLangs() {
		m.Item(langName(l)).Checked(a.voiceLang == l).OnClick(func() {
			defer a.bump()
			a.voiceLang = l
		})
	}
}

// ifInt is v when ok, else w.
func ifInt(ok bool, v, w int) int {
	if ok {
		return v
	}
	return w
}
