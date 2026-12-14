package main

// The Dub page's transcript editor: a toolbar (language, select all,
// undo/redo, retry failed, paste, glossary, more), the bulk bar, and the
// lines in a virtualised list — time, speaker and voice, the source
// dimmed, the line in the language shown (click to edit; ⌘↩ or leaving
// it keeps it, Esc drops it), badges (Error, Tight, Won't fit, Overflows,
// Trimmed, Verify, Changed), audition, and each line's options.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/translate"
)

// dubToolbar is the editor's toolbar: the count, the language shown,
// select all, undo / redo, Retry failed, Verify, and ⋯ (paste, the
// glossary, and the editing tools).
func (a *app) dubToolbar() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	p := a.dub
	locked := a.dubLocked()
	selected := len(a.dubSelected())
	ui.Row().Key("dub-toolbar").Style(style.Gap(px(t, sp1)), style.Align(style.Center), style.NoShrink(true)).KeepFocus().Children(func() {
		all := len(p.Segments) > 0 && selected == len(p.Segments)
		ui.Checkbox(usePtr(a, &all), "").Key("dub-all").Label(i18n.T("All")).Tooltip(i18n.T("Select all lines")).OnChange(func() {
			a.pullPtr(&all)
			defer a.bump()
			a.dubSel = map[string]bool{}
			if all {
				for _, s := range p.Segments {
					a.dubSel[s.ID] = true
				}
			}
		})
		ui.Text(i18n.N(len(p.Segments), "%d line", "%d lines", len(p.Segments))).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true), style.NoShrink(true), style.Margin(0, px(t, sp1)))
		langs := p.Languages()
		if len(langs) > 0 {
			names := []string{i18n.T("Source")}
			ids := []string{""}
			for _, l := range langs {
				done, total := p.Translated(l)
				names = append(names, fmt.Sprintf("%s %d/%d", dubLangName(l), done, total))
				ids = append(ids, l)
			}
			selectValue("dub-showlang", i18n.T("Language shown"), a.dubLang, ids, names, func(lang string) {
				a.dubCommitEdit()
				a.dubLang = lang
				a.dubPaste.parsed = ""
				a.bump()
			}).Tooltip(i18n.T("Language shown")).Style(style.Width(px(t, 180)), style.Shrink(1), style.MinWidth(px(t, 120)))
		}
		iconButton(icons.UndoLeft, i18n.T("Undo")).Tooltip(i18n.T("Undo (⌘Z)")).Disabled(locked || !a.dubHist.CanUndo()).OnClick(a.uiAction((*app).dubUndo))
		iconButton(icons.UndoRight, i18n.T("Redo")).Tooltip(i18n.T("Redo (⇧⌘Z)")).Disabled(locked || !a.dubHist.CanRedo()).OnClick(a.uiAction((*app).dubRedo))
		ui.Spacer()
		if n := a.dubFailedCount(a.dubLang); n > 0 && a.dubLang != "" {
			labelOrIcon(icons.Restart, i18n.N(n, "Retry %d failed", "Retry %d failed", n), a.dubNarrow).
				Disabled(a.dubBusy()).Style(style.NoShrink(true)).OnClick(func() {
				defer a.bump()
				a.dubTranslate(false)
			})
		}
		if a.dubLang != "" && p.Track(a.dubLang).File != "" {
			label := i18n.T("Verify")
			if qc := p.Track(a.dubLang).QC; qc != nil && !p.Track(a.dubLang).QCStale() {
				label = i18n.N(qc.Flagged, "Verify · %d to re-listen", "Verify · %d to re-listen", qc.Flagged)
			}
			var b ui.Element
			if a.dubNarrow {
				b = iconButton(icons.Pulse2, label)
			} else {
				b = ghostIconButton(icons.Pulse2, label).Label(label).Style(style.NoShrink(true))
			}
			b.Tooltip(i18n.T("Listen to the dub again with speech to text, and flag lines that drift")).Disabled(a.dubBusy()).OnClick(a.uiAction((*app).dubVerify))
		}
		moreMenu(i18n.T("More editing tools"), func(m *ui.Menu) {
			if a.dubLang != "" {
				menuDo(m, i18n.T("Paste translation"), locked, func() { a.dubPaste.open = !a.dubPaste.open })
			}
			menuDo(m, i18n.T("Glossary (%d)", len(p.Glossary)), false, func() {
				a.dubGloss.open = !a.dubGloss.open
				a.dubGloss.editing = -1
			})
			m.Separator()
			menuDo(m, i18n.T("Clean up fragments"), locked, a.dubCleanup)
			menuDo(m, i18n.T("Mirror source delivery"), locked || p.Media.Audio == "", a.dubMirror)
			menuDo(m, i18n.T("Import subtitles as the transcript"), locked || a.dubBusy(), a.dubImportSubtitles)
			menuDo(m, i18n.T("Transcribe again"), a.dubBusy(), func() { a.dubConfirm, a.dubConfirmOpen = "transcribe", true })
			menuDo(m, i18n.T("Translate everything again"), locked || a.dubBusy(), func() { a.dubTranslate(true) })
			m.Separator()
			menuDo(m, i18n.T("Restore the source (drop translations)"), locked, a.dubRestore)
			if a.dubLang != "" {
				menuDo(m, i18n.T("Skip failed lines"), locked || a.dubFailedCount(a.dubLang) == 0, a.dubSkipFailed)
			}
		})
	})
	if a.dubNotice != "" {
		notice("dub-notice", noticeInfo, a.dubNotice, "", nil, func() { a.dubNotice = "" })
	}
	if selected > 0 {
		a.dubBulkBar(selected)
	}
}

// dubBulkBar acts on the lines ticked.
func (a *app) dubBulkBar(n int) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	locked := a.dubLocked()
	ui.Row().Key("dub-bulk").Style(style.Gap(px(t, sp1)), style.Align(style.Center), style.Padding(px(t, 4), px(t, 4), px(t, 4), px(t, sp3)), style.Radius(px(t, radiusControl)), style.Background(k.Subtle), style.NoShrink(true)).Children(func() {
		ui.Text(i18n.N(n, "%d selected", "%d selected", n)).Style(style.FontWeight(600), style.SingleLine(true), style.NoShrink(true), style.Margin(0, px(t, sp2), 0, 0))
		dropButton(icons.UserSpeakRounded, i18n.T("Set voice")).Menu(func(m *ui.Menu) {
			for _, v := range a.dubVoiceChoices() {
				ref := v.ref
				label := v.label
				if v.group != "" {
					label = v.group + " · " + v.label
				}
				menuDo(m, label, locked, func() { a.dubBulkVoice(ref) })
			}
		})
		dropButton(icons.Global, i18n.T("Set language")).Menu(func(m *ui.Menu) {
			menuDo(m, i18n.T("The track's (default)"), locked, func() { a.dubBulkLang("") })
			if src := a.dub.SourceLanguage(); src != "" {
				menuDo(m, i18n.T("Keep the source language (%s)", dubLangName(src)), locked, func() { a.dubBulkLang(src) })
			}
			for _, l := range a.dub.Targets {
				menuDo(m, dubLangName(l), locked, func() { a.dubBulkLang(l) })
			}
		})
		iconButton(icons.TrashBinMinimalistic, i18n.T("Delete")).Disabled(locked).OnClick(a.uiAction((*app).dubBulkDelete))
		ui.Spacer()
		iconButton(icons.Close, i18n.T("Clear selection")).OnClick(func() {
			defer a.bump()
			a.dubSel = map[string]bool{}
		})
	})
}

// dubLines is the list of lines.
func (a *app) dubLines() {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	a.dubDlgNow = a.dubDialogue()
	heard := a.dubFlagged()
	a.dubListEl = ui.List(listIndices(len(p.Segments)), func(i int) any {
		if a.dub != nil && i < len(a.dub.Segments) {
			return a.dub.Segments[i].ID
		}
		return i
	}, func(i int, _ ui.ListRow) {
		if a.dub == nil || i >= len(a.dub.Segments) {
			return
		}
		a.dubRow(i, heard[a.dub.Segments[i].ID])
	})
	a.dubListEl.Key("dub-lines").Style(style.Basis(0), style.Grow(1), style.MinHeight(px(t, 220)), style.Margin(0, 0, -px(t, sp2), 0), style.Gap(px(t, 2)))
}

// dubFlagged indexes a current verification once per list or timeline,
// rather than comparing every render key and scanning the report per line.
func (a *app) dubFlagged() map[string][]string {
	t := a.dub.Track(a.dubLang)
	if a.dubLang == "" || t.QC == nil || t.QCStale() {
		return nil
	}
	heard := make(map[string][]string)
	for _, q := range t.QC.Lines {
		if q.Flagged {
			heard[q.ID] = append(heard[q.ID], q.Heard)
		}
	}
	return heard
}

// dubBadges are a line's badges in the language shown: label and colour.
func (a *app) dubBadges(s dub.Segment, heard []string) [][2]string {
	p := a.dub
	l := a.dubLang
	var out [][2]string
	if l == "" {
		return nil
	}
	line := s.Lines[dub.LangFor(s, l)]
	switch {
	case line.Skipped:
		out = append(out, [2]string{i18n.T("Skipped"), "muted"})
	case line.Err != "":
		out = append(out, [2]string{i18n.T("Error"), "danger"})
	}
	if s.Lang != "" {
		out = append(out, [2]string{dubLangName(s.Lang), "muted"})
	}
	t := p.Track(l)
	r, rendered := t.Lines[s.ID]
	switch {
	case rendered && r.Err != "":
		out = append(out, [2]string{i18n.T("Failed"), "danger"})
	case rendered && r.Verdict == dub.VerdictTrimmed:
		out = append(out, [2]string{i18n.T("Trimmed %.1fs", r.Over), "danger"})
	case rendered && (r.Verdict == dub.VerdictOverflow || r.Verdict == dub.VerdictVideo):
		out = append(out, [2]string{i18n.T("Overflows +%.1fs", r.Over), "warning"})
	case rendered && r.Verdict == dub.VerdictTight:
		out = append(out, [2]string{i18n.T("Tight fit"), "warning"})
	case !rendered && line.Fit != nil && line.Fit.Verdict == translate.FitOverflow:
		out = append(out, [2]string{i18n.T("Won't fit +%.1fs", line.Fit.Over), "warning"})
	case !rendered && line.Fit != nil && line.Fit.Verdict == translate.FitTight:
		out = append(out, [2]string{i18n.T("Tight fit"), "warning"})
	}
	if rendered && strings.TrimSpace(p.TextFor(s, l)) != "" && (r.Text != p.TextFor(s, l) || r.Start != s.Start) {
		out = append(out, [2]string{i18n.T("Changed"), "accent"})
	}
	if rendered && r.Flag != "" && r.Dialogue == 0 {
		// The synthesize stage's check (thread #90); a conversation's
		// line has the badge beside its chip.
		out = append(out, [2]string{i18n.T("Listen"), "warning"})
	}
	for range heard {
		out = append(out, [2]string{i18n.T("Verify"), "warning"})
	}
	return out
}

// dubBadge is a line's badge: a small grey chip, its text coloured by
// what it says (danger, warning, accent; muted is grey).
func dubBadge(text, tone string) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := tagChip(text)
	switch tone {
	case "danger":
		b.Style(style.TextColor(k.Danger))
	case "warning":
		b.Style(style.TextColor(k.Warning))
	case "accent":
		b.Style(style.TextColor(k.AccentInk))
	}
}

// dubLineText is the line's text in the language shown, or its editor.
func (a *app) dubLineText(s dub.Segment, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	id := s.ID
	if a.dubEdit == id {
		commit := func() { a.dubCommitEdit(); a.dubEdFocus.Focus(); a.bump() }
		cancel := func() { a.dubCancelEdit(); a.dubEdFocus.Focus(); a.bump() }
		ui.TextArea(usePtr(a, &a.dubBuf)).Lines(1, 6).Key("edit").AutoFocus().Label(i18n.T("Line text")).
			OnShortcut(ui.Cmd, ui.KeyEnter, commit).
			OnShortcut(0, ui.KeyEscape, cancel).
			OnShortcut(ui.Cmd, ui.KeyD, func() { a.dubSplit(id, -1); a.bump() })
		ui.Row().Style(style.Gap(px(t, 6))).Children(func() {
			ui.Button(i18n.T("Done")).Key("edit-ok").Tooltip("⌘↩").OnClick(commit)
			ghostButton(i18n.T("Cancel")).Tooltip("Esc").OnClick(cancel)
		})
		return
	}
	text := s.Text
	missing := false
	if a.dubLang != "" {
		if tr := a.dub.TextFor(s, a.dubLang); strings.TrimSpace(tr) != "" {
			text = tr
		} else {
			missing = true // the source shows until it is translated
		}
	}
	var label ui.Element
	if strings.TrimSpace(text) == "" {
		label = ui.Text(i18n.T("(no text: click to write it)")).Style(style.TextColor(tok(t).Text3))
	} else {
		label = ui.Text(text)
	}
	label.Style(style.Grow(1), style.Cursor(style.CursorText))
	if missing && strings.TrimSpace(text) != "" {
		ui.Text(i18n.T("Not translated yet: click to write the translation")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(tok(t).Text3))
	}
	if !locked {
		l := a.dubLang
		label.OnClick(func() {
			a.dubBeginEdit(id, l)
			a.bump()
		})
	}
}

// dubLineOptions are a line's voice, volume, speed, direction, timing,
// language and speaker.
func (a *app) dubLineOptions(s dub.Segment, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	id := s.ID
	ui.Column().Key("opts").Style(style.Gap(px(t, sp2)), style.Padding(px(t, sp3)), style.Radius(px(t, radiusControl)), style.Background(tok(t).Bg)).Children(func() {
		ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			choices := a.dubVoiceChoices()
			choices[0] = dubVoiceChoice{"", i18n.T("The speaker's (%s)", a.dubVoiceLabel(p.Cast[s.Speaker])), ""}
			cur := s.Voice
			if !slices.ContainsFunc(choices, func(ch dubVoiceChoice) bool { return ch.ref == cur }) {
				cur = ""
			}
			ui.Field(i18n.T("Voice"), func() {
				a.voicePicker("dub-line-voice-"+id, cur, a.dubVoiceOptions(choices), voicePickerOpts{label: i18n.T("Voice"), locked: locked, onPick: func(ref string) {
					a.dubSetLine(id, "voice", func(s *dub.Segment) { s.Voice = ref })
				}})
			})
			speakers := p.SpeakerLabels()
			names := make([]string, len(speakers))
			for i, sp := range speakers {
				names[i] = p.SpeakerName(sp)
			}
			if len(names) > 0 {
				who := p.SpeakerName(s.Speaker)
				ui.Field(i18n.T("Speaker"), func() {
					ui.Select(usePtr(a, &who), names).Key("speaker").Label(i18n.T("Speaker")).Disabled(locked).OnChange(func() {
						a.pullPtr(&who)
						defer a.bump()
						sp := speakers[slices.Index(names, who)]
						a.dubSetLine(id, "speaker", func(s *dub.Segment) { s.Speaker, s.Parts = sp, nil })
					})
				})
			}
		})
		ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			vol := s.Volume
			volSig := ui.NewSignal(vol)
			ui.Field(i18n.T("Volume"), func() {
				ui.StepSlider(volSig, 0, 2, 0.1).Key("volume").Label(i18n.T("Volume")).Style(style.Width(px(t, 140))).Disabled(locked).OnChange(func() {
					a.dubSetLine(id, "volume", func(s *dub.Segment) { s.Volume = dubRound(volSig.Peek()) })
					a.bump()
				})
			})
			caption(strconv.Itoa(int(vol*100+0.5)) + "%")
			speed := s.Speed
			if speed == 0 {
				speed = 1
			}
			speedSig := ui.NewSignal(speed)
			ui.Field(i18n.T("Speed"), func() {
				ui.StepSlider(speedSig, 0.5, 2, 0.05).Key("speed").Label(i18n.T("Speed")).Style(style.Width(px(t, 140))).Disabled(locked).OnChange(func() {
					v := dubRound(speedSig.Peek())
					if v == 1 {
						v = 0
					}
					a.dubSetLine(id, "speed", func(s *dub.Segment) { s.Speed = v })
					a.bump()
				})
			})
			caption(fmt.Sprintf("%.2f×", speed))
		})
		dir := s.Direction
		ui.Field(i18n.T("Direction"), func() {
			in := ui.TextInput(usePtr(a, &dir)).Placeholder(i18n.T("e.g. whispered, excited, slow")).Key("direction").Label(i18n.T("Direction")).Disabled(locked)
			in.OnChange(func() {
				d := strings.TrimSpace(dir)
				a.dubSetLine(id, "direction", func(s *dub.Segment) { s.Direction = d })
			})
		})
		if !dubCaps(p.Settings.Model).Instruct && s.Direction != "" {
			caption(i18n.T("This voice model does not take directions; Prosody Mirror's notes still guide the translation.")).Style(style.TextColor(tok(t).Text3))
		}
		ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.End), style.Wrap(true)).Children(func() {
			start, end := s.Start, s.End
			ui.Field(i18n.T("Start"), func() {
				numberInput(ui.NewSignal(start), 0, max(p.Source.Duration, s.End), 0.01, numOpts{Label: i18n.T("Start"), Width: px(t, 150), Disabled: locked, OnChange: func(v float64) {
					a.dubSetTiming(id, v, s.End, true)
					a.bump()
				}})
			})
			ui.Field(i18n.T("End"), func() {
				numberInput(ui.NewSignal(end), 0, max(p.Source.Duration, s.End+10), 0.01, numOpts{Label: i18n.T("End"), Width: px(t, 150), Disabled: locked, OnChange: func(v float64) {
					a.dubSetTiming(id, s.Start, v, true)
					a.bump()
				}})
			})
			lockT := s.Locked
			ui.Checkbox(usePtr(a, &lockT), i18n.T("Lock timing")).Key("lock").Disabled(locked).OnChange(func() {
				a.pullPtr(&lockT)
				defer a.bump()
				a.dubSetLine(id, "lock", func(s *dub.Segment) { s.Locked = lockT })
			})
		})
	})
}

// dubCommand performs the Edit menu's undo or redo in the editor, and
// reports whether it took the command: the editor's element or its
// timeline has the focus (dubWorkspace), no line's text is being edited.
func (a *app) dubCommand(name string) bool {
	if a.dub == nil || len(a.dub.Segments) == 0 || a.dubEdit != "" {
		return false
	}
	switch name {
	case "undo":
		a.dubUndo()
	case "redo":
		a.dubRedo()
	default:
		return false
	}
	return true
}

// dubShortcuts are the editor's keys. ⌘Z and ⇧⌘Z are here too for a
// window without the Edit menu (tests): where the menu has Undo and
// Redo, it takes the keys first and sends commands (dubCommand), so one
// of the two runs, never both.
func (a *app) dubShortcuts() {
	p := a.dub
	if p == nil || len(p.Segments) == 0 {
		return
	}
	if a.dubEdit == "" {
		ui.Shortcut(ui.Cmd, ui.KeyZ, func() {
			defer a.bump()
			a.dubUndo()
		})
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ, func() {
			defer a.bump()
			a.dubRedo()
		})
	}
	ui.Shortcut(ui.Cmd, ui.KeyD, func() {
		if a.dubCur != "" && a.dubEdit == "" {
			a.dubSplit(a.dubCur, -1)
			a.bump()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyM, func() {
		if a.dubCur != "" && a.dubEdit == "" {
			a.dubMerge(a.dubCur, true)
			a.bump()
		}
	})
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyM, func() {
		if a.dubCur != "" && a.dubEdit == "" {
			a.dubMerge(a.dubCur, false)
			a.bump()
		}
	})
}

// menuDo adds an item that runs fn when chosen.
func menuDo(m *ui.Menu, label string, disabled bool, fn func()) {
	m.Item(label).Disabled(disabled).OnClick(fn)
}
