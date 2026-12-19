package main

// A line of the Dub editor's list (dub_editor.go): its first row, the
// source and text, notes, the check's flags and options.

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// dubRow is one line; it returns a change to make after the list. A flat
// row (the selected one on the subtle fill): tick, time, the speaker
// chip, badges, then audition and ⋯; the source dimmed, the line.
func (a *app) dubRow(i int) (after func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	p := a.dub
	s := p.Segments[i]
	id := s.ID
	locked := a.dubLocked()
	cur := a.dubCur == id
	row := ui.Column().Key("row-"+id).Style(style.Gap(px(t, 4)), style.Padding(px(t, 6), px(t, sp2)), style.Radius(px(t, radiusCard)))
	if cur {
		row.Style(style.Background(k.Subtle))
	}
	a.dubDialogueBar(row, id)
	row.OnClick(func() {
		if !cur {
			a.dubCur = id
			a.dubTL.sel = id
			a.bump()
		}
	})
	row.Children(func() {
		a.dubRowHead(i, &after)
		// The source, dimmed, when a translation shows.
		translated := a.dubLang != "" && strings.TrimSpace(p.TextFor(s, a.dubLang)) != ""
		if translated && !(a.dubEdit == id && a.dubEditL == "") {
			src := ui.Text(s.Text).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
			if !locked {
				src.OnClick(func() {
					a.dubBeginEdit(id, "")
					a.bump()
				})
			}
		}
		a.dubLineText(s, locked, &after)
		a.dubRowNotes(s, locked, &after)
		a.dubDialogueFlag(s)
		a.dubRowQC(s)
		if a.dubOpen == id {
			a.dubLineOptions(s, locked, &after)
		}
	})
	// The ⋯'s items on a secondary click (thread #144); the line becomes
	// the current one, as a click makes it. Its text keeps its own menu.
	row.ContextMenu(func(m *ui.Menu) {
		styleMenu(m)
		a.dubCur, a.dubTL.sel = id, id
		a.dubLineMenu(m, i, &after)
	})
	return after
}

// dubRowHead is a line's first row: tick, time, the speaker chip,
// badges, audition and ⋯.
func (a *app) dubRowHead(i int, after *func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	p := a.dub
	s := p.Segments[i]
	id := s.ID
	overlap := i+1 < len(p.Segments) && s.End > p.Segments[i+1].Start+0.01
	ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).KeepFocus().Children(func() {
		sel := a.dubSel[id]
		ui.Checkbox(localPtr(&sel), "").Key("sel").Label(i18n.T("Select line %d", i+1)).OnChange(func() {
			a.pullPtr(&sel)
			defer a.bump()
			if sel {
				a.dubSel[id] = true
			} else {
				delete(a.dubSel, id)
			}
		})
		tb := ghostBase().Style(style.Padding(px(t, 2), px(t, 6)), style.NoShrink(true)).Label(i18n.T("Play from %s", tlClock(s.Start))).Tooltip(i18n.T("Play from %s", tlClock(s.Start)))
		tb.Children(func() {
			ui.Text(tlClock(s.Start)).Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2))
		})
		tb.OnClick(func() {
			defer a.bump()
			a.dubPlayRange(id)
		})
		who := p.SpeakerName(s.Speaker) + " · " + a.dubVoiceLabel(p.VoiceOf(s))
		wb := ghostBase().Style(style.Padding(px(t, 2), px(t, sp2)), style.Gap(px(t, 4)), style.Background(k.Hover), style.MinWidth(0), style.Shrink(1)).Label(who).Tooltip(i18n.T("Line options"))
		if a.dubOpen == id {
			wb.Style(style.Background(k.Pressed))
		}
		wb.Children(func() {
			ui.Text(who).Style(style.FontSize(px(t, fsCaption)), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			ui.Icon(icons.AltArrowDown.Linear).Style(style.Width(px(t, 12)), style.Height(px(t, 12)), style.TextColor(k.Text3), style.NoShrink(true))
		})
		wb.OnClick(func() {
			defer a.bump()
			if a.dubOpen == id {
				a.dubOpen = ""
			} else {
				a.dubOpen = id
			}
		})
		ui.Row().Style(style.Gap(px(t, 4)), style.Align(style.Center), style.Grow(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
			if overlap {
				dubBadge(i18n.T("Overlaps the next line"), "danger")
			}
			a.dubDialogueChip(s)
			for _, b := range a.dubBadges(s) {
				dubBadge(b[0], b[1])
			}
		})
		if a.dubLang != "" {
			busy := a.dubAudition.busy && a.dubAudition.seg == id
			if busy {
				ui.Box().Style(style.Width(iconSide(t)), style.Height(iconSide(t)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() { ui.Spinner().Label(i18n.T("Hear this line dubbed")) })
			} else {
				iconButton(icons.HeadphonesRound, i18n.T("Hear this line dubbed")).Disabled(strings.TrimSpace(p.TextFor(s, a.dubLang)) == "").OnClick(func() {
					a.dubAuditionLine(id)
					a.bump()
				})
			}
		}
		moreMenu(i18n.T("Line actions"), func(m *ui.Menu) { a.dubLineMenu(m, i, after) })
	})
}

// dubLineMenu fills a line's ⋯ (and its context menu): split, merge,
// insert, the dialogue items, delete; *after makes the change.
func (a *app) dubLineMenu(m *ui.Menu, i int, after *func()) {
	p := a.dub
	s := p.Segments[i]
	id := s.ID
	locked := a.dubLocked()
	menuDo(m, i18n.T("Split (⌘D)"), locked, func() { defer a.bump(); a.dubSplit(id, -1) })
	menuDo(m, i18n.T("Merge with previous (⇧⌘M)"), locked || i == 0, func() { defer a.bump(); a.dubMerge(id, false) })
	menuDo(m, i18n.T("Merge with next (⌘M)"), locked || i+1 >= len(p.Segments), func() { defer a.bump(); a.dubMerge(id, true) })
	menuDo(m, i18n.T("Insert a line below"), locked, func() { defer a.bump(); a.dubInsert(id) })
	a.dubDialogueMenu(m, s, locked, after)
	m.Separator()
	menuDo(m, i18n.T("Delete"), locked, func() { defer a.bump(); a.dubDelete(id) })
}

// dubRowNotes are a line's shorter rewrite and translation error.
func (a *app) dubRowNotes(s dub.Segment, locked bool, after *func()) {
	c := ui.Current()
	t := curTheme(c)
	id := s.ID
	line := s.Lines[dub.LangFor(s, a.dubLang)]
	if a.dubLang != "" && line.Shorter != "" {
		ui.Row().Key("shorter").Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
			caption(i18n.T("Shorter: %s", line.Shorter)).Style(style.Grow(1), style.MinWidth(0))
			ghostButton(i18n.T("Use shorter rewrite")).Disabled(locked).Style(style.NoShrink(true)).OnClick(func() {
				defer a.bump()
				a.dubUseShorter(id)
			})
		})
	}
	if a.dubLang != "" && line.Err != "" {
		ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
			iconMark(icons.DangerCircle, style.Palette.Danger, "")
			caption(i18n.T("The translation failed (%s).", line.Err)).Style(style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
		})
	}
}

// dubRowQC are what the check heard on a line it flagged.
func (a *app) dubRowQC(s dub.Segment) {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	id := s.ID
	if qc := p.Track(a.dubLang).QC; qc != nil && a.dubLang != "" && !p.Track(a.dubLang).QCStale() {
		for _, q := range qc.Lines {
			if q.ID == id && q.Flagged {
				ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
					iconMark(icons.DangerTriangle, style.Palette.Warning, "")
					caption(i18n.T("Heard: “%s”", q.Heard)).Style(style.TextColor(style.Palette.Warning), style.Grow(1), style.MinWidth(0))
				})
			}
		}
	}
}
