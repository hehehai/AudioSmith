package main

// Text to speech's 历史 tab (0.5 F3): the takes made on this page, newest
// first — play, the first words, the voice, the length, when — each with
// a ⋯ of what can follow (the hand-offs, shared with the latest take):
// export, reuse the settings, 换个音色再生成, 存为项目 (long scripts) and
// delete. The Assets page still lists every take.

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/voicevox"
)

// studioHistoryMax is how many takes the tab lists; Assets has them all.
const studioHistoryMax = 50

// studioTakes are the takes made on this page (Origin studio or none, in
// no project), newest first.
func (a *app) studioTakes() []*core.Take {
	var out []*core.Take
	takes := a.takes
	if a.paged() {
		limit := a.studioHistoryLimit()
		p := &a.takePages.studio
		a.fetchTakes(p, takeFilter{limit: limit}, 0, core.TakeQuery{StudioOnly: true, Limit: limit + 1})
		if !p.loading && !p.failed {
			takes = p.rows
		}
	}
	for i := range takes {
		t := &takes[i]
		if (t.Origin == "" || t.Origin == core.TakeStudio) && t.ProjectID == "" {
			out = append(out, t)
		}
	}
	return out
}

// takeVoiceName names the voice a take was spoken with: the saved voice,
// the speaker, else the model's default.
func (a *app) takeVoiceName(t *core.Take) string {
	if v := a.findVoice(t.VoiceID); v != nil {
		return v.Name
	}
	if s := strings.TrimSpace(t.Voice); s != "" {
		if voicevox.IsVoice(s) {
			if l := a.characterLabel(s); l != s || t.Credit == "" {
				return l
			}
			return t.Credit // the engine is not running: its credit names it
		}
		if sp, _, ok := strings.Cut(s, ","); ok {
			return strings.TrimSpace(sp)
		}
		return s
	}
	return i18n.T("Model default")
}

// studioHistory is the tab: the rows, or ghost rows while there are none.
func (a *app) studioHistory() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	takes := a.studioTakes()
	if len(takes) == 0 {
		ghostRows(4, icons.History, i18n.T("No takes yet"), i18n.T("What you generate here shows up in this list, newest first."))
		return
	}
	limit := a.studioHistoryLimit()
	hasMore := len(takes) > limit
	ui.Column().Key("studio-history").Children(func() {
		for _, tk := range takes[:min(len(takes), limit)] {
			a.studioHistoryRow(tk)
		}
	})
	ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		if hasMore {
			more := ghostBase().Key("studio-history-more").Style(style.Padding(px(t, 4), px(t, 6))).Label(i18n.T("Show more"))
			more.Children(func() {
				ui.Text(i18n.T("Show more")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
			})
			more.OnClick(func() {
				a.takePages.studioLimit = limit + studioHistoryMax
				a.bump()
			})
		}
		b := ghostBase().Style(style.Padding(px(t, 4), px(t, 6))).Label(i18n.T("All takes in History"))
		b.Children(func() {
			ui.Text(i18n.T("All takes in History")+" ›").Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
		})
		b.OnClick(func() {
			defer a.bump()
			a.navigate("/assets")
		})
	})
}

// studioHistoryRow is a take of the tab (the row kit's, dense: the tab
// is a side panel): ▶, the first words over the voice, length and when,
// and ⋯. A click on it plays it.
func (a *app) studioHistoryRow(tk *core.Take) {
	playing := a.pl.Playing(tk.ID)
	text := scriptStart(tk.Text)
	spec := listRowSpec{key: "hist-" + tk.ID, label: text, tip: text, dense: true, state: rowState{playing: playing}, menu: func(m *ui.Menu) {
		a.takeHandoffs(m, tk, true)
	}, lead: func() {
		playButton(playing, false, 28).OnClick(func() {
			defer a.bump()
			a.play(tk)
		})
	}}
	spec.onClick = func() {
		a.play(tk)
		a.bump()
	}
	listRow(spec, func() {
		meta := a.takeAge(tk, tk.Credit)
		listTitleMarks(text, meta, playing, nil)
	}, nil)
}

// scriptStart is a script's start on one line.
func scriptStart(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 80 {
		s = string([]rune(s)[:80])
	}
	return s
}

// takeHandoffs fills a take's ⋯ with what can follow it: Export…, Reuse
// settings (history rows: reuse), 换个音色再生成, 存为项目 when the script
// is long, Show in Finder and, in the history, Delete.
func (a *app) takeHandoffs(m *ui.Menu, tk *core.Take, history bool) {
	m.Item(i18n.T("Export")).OnClick(func() {
		defer a.bump()
		a.openExport(tk) // export_dialog.go
	})
	if tk.Origin != core.TakeMusic && tk.Music == nil {
		alignLabel := i18n.T("Align timestamps")
		if tk.HasWords() {
			alignLabel = i18n.T("Time preview")
		}
		m.Item(alignLabel).OnClick(func() {
			defer a.bump()
			a.openAlignForTake(tk)
		})
	}
	if history {
		m.Item(i18n.T("Reuse settings")).OnClick(func() {
			a.reuse(tk)
			a.bump()
		})
	}
	m.Item(i18n.T("Regenerate with another voice")).OnClick(func() {
		defer a.bump()
		a.revoice(tk)
	})
	if projectSized(tk.Text) {
		m.Submenu(i18n.T("Save as project"), func(m *ui.Menu) {
			m.Item(i18n.T("Audiobook")).OnClick(func() {
				defer a.bump()
				a.homeToTool(homeAudiobook, tk.Text)
			})
			m.Item(i18n.T("Story")).OnClick(func() {
				defer a.bump()
				a.homeToTool(homeStories, tk.Text)
			})
		})
	}
	m.Separator()
	path := a.takeStore.AudioPath(*tk)
	m.Item(i18n.T("Show in Finder")).OnClick(func() {
		defer a.bump()
		mygo.Shell.ShowItemInFolder(path)
	})
	if history {
		m.Item(i18n.T("Delete")).OnClick(func() {
			a.deleteClip(tk)
			a.bump()
		})
	}
}

// projectSized is a script long enough to be a project: 400 characters, or
// three paragraphs.
func projectSized(s string) bool {
	s = strings.TrimSpace(s)
	paras := 0
	for _, p := range strings.Split(s, "\n") {
		if strings.TrimSpace(p) != "" {
			paras++
		}
	}
	return utf8.RuneCountInString(s) >= 400 || paras >= 3
}
