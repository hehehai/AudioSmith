package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// storiesPage is /stories: the review buffer, the lines and the render in
// the main column; setup, cast and the rest in the inspector (beside it,
// or a drawer when the window is narrow).
func (a *app) storiesPage() {
	p := a.lfStories
	a.autosaveLf(p)
	a.lfToasts()
	if !a.lfEditing(p) {
		a.lfEntryPage(p) // longform_entry.go (0.5 F5)
		a.autosaveLf(p)
		return
	}
	locked := a.lfLocked(p)
	inline, shown := a.lfLayout(p)
	n := len(p.doc.Lines)
	pageHeaderBar(a.lfEditorHead(p, i18n.N(n, "%d line", "%d lines", n), func(bool) {
		a.storyHeader(p, locked, shown)
	}))
	a.lfEditorBody(p, inline, shown, func() {
		a.reviewBuffer(p, locked)
		a.storyLines(p, locked)
		a.lfRenderPanel(p)
	}, func() {
		a.lfSection(p, "setup", i18n.T("Setup"), a.storyModelSummary(p), func() { a.lfSetup(p, locked) })
		a.lfSection(p, "cast", i18n.T("Cast"), lfCount(len(p.doc.Cast)), func() { a.storyCast(p, locked) })
		a.lfSection(p, "scene", i18n.X("story", "Performance"), personaSummary(&p.doc), func() { a.storyPerformance(p, locked) }) // stories_perf_view.go
		a.lfAdvanced(p, locked)                                                                                                   // longform_advanced.go
	})
	a.lfConfirm(p)
	a.autosaveLf(p)
}

// storyHeader is an open story's header: Import, Add ▾, the inspector
// toggle, and ⋯ (Save, the review buffer, the sample, Clear, Audiobook).
func (a *app) storyHeader(p *lfPage, locked, shown bool) {
	lfImportButton(p, "st-import", i18n.T("TXT, Markdown, SRT, VTT, EPUB or DOCX, into the review buffer"), locked).OnClick(func() {
		defer a.bump()
		a.importStory(p)
	})
	var b ui.Element
	add := i18n.T("Add")
	if p.narrow {
		b = iconButton(icons.AddCircle, add)
	} else {
		b = dropButton(icons.AddCircle, add)
	}
	b.Disabled(locked).Menu(func(m *ui.Menu) {
		m.Item(i18n.T("Add line")).OnClick(func() {
			defer a.bump()
			a.addLine(p, false)
		})
		m.Item(i18n.T("Add chapter")).OnClick(func() {
			defer a.bump()
			a.addLine(p, true)
		})
	})
	p.panel.toggle(a, icons.PanelRight, shown, i18n.T("Show the inspector"), i18n.T("Hide the inspector"))
	moreMenu("", func(m *ui.Menu) {
		a.lfSaveItems(m, p) // longform_entry.go
		m.Item(i18n.T("Paste or import text")).Checked(a.reviewOpen(p)).Disabled(locked).OnClick(func() {
			defer a.bump()
			p.open["review"] = !a.reviewOpen(p)
		})
		m.Item(i18n.T("Load sample")).Disabled(locked).OnClick(func() {
			defer a.bump()
			a.loadSampleStory(p)
		})
		m.Item(i18n.T("Clear")).Disabled(locked || !p.clearable()).OnClick(func() {
			defer a.bump()
			p.confirm, p.confirmOpen = "clear", true
		})
		m.Separator()
		m.Item(i18n.T("Go to Audiobook")).OnClick(func() {
			defer a.bump()
			a.navigate("/audiobook")
		})
		a.lfDeleteItem(m, p, locked) // longform_entry.go
	})
}

// reviewOpen says whether the review buffer shows: opened from ⋯, or
// holding text, or the story has no lines yet.
func (a *app) reviewOpen(p *lfPage) bool {
	return p.open["review"] || strings.TrimSpace(p.doc.ImportText) != "" || len(p.doc.Lines) == 0
}

// reviewBuffer is the text pasted or imported, before it becomes lines.
func (a *app) reviewBuffer(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	if !a.reviewOpen(p) {
		return
	}
	empty := strings.TrimSpace(p.doc.ImportText) == ""
	card().Style(s.Padding(px(t, sp3)), s.Gap(px(t, sp2)), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
			ui.Text(i18n.T("Paste or import text")).Style(s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			infoTip(i18n.T("Every line is a take of its own. For one narrator, paragraphs or whole chapters flow better than sentences."))
			ui.Spacer()
			if len(p.doc.Lines) > 0 && empty {
				iconButton(icons.Close, i18n.T("Close")).OnClick(func() {
					p.open["review"] = false
					a.bump()
				})
			}
		})
		box := uiTextArea(usePtr(a, &p.doc.ImportText)).Placeholder(i18n.T("Paste a story. Auto-cast finds who speaks — [Name] tags, NAME: lines, or quoted dialogue — and casts a voice for each; Split makes one line per sentence, paragraph or chapter.")).
			Lines(3, 10).Key("st-buffer").
			Label(i18n.T("Text to review")).Style(s.MinHeight(0)).Disabled(locked)
		box.OnFileDrop(func(files []string) {
			if len(files) > 0 && !locked {
				a.importStoryFrom(p, files[0])
			}
		})
		ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center), s.Wrap(true)).Children(func() {
			labels := []string{i18n.T("Sentences"), i18n.T("Paragraphs"), i18n.T("Chapters")}
			i := slices.Index(splitModes, p.doc.SplitBy)
			if i < 0 {
				i = 1
			}
			cur := labels[i]
			uiSelect(localPtr(&cur), labels).Key("st-splitby").Label(i18n.T("Split by")).Tooltip(i18n.T("Split by")).Disabled(locked).OnChange(func() {
				a.pullPtr(&cur)
				defer a.bump()
				p.doc.SplitBy = splitModes[slices.Index(labels, cur)]
			})
			if p.doc.SplitBy == "sentences" {
				mc := float64(p.doc.MaxChars)
				if mc == 0 {
					mc = 500
				}
				numberInput(ui.NewSignal(mc), 40, 2000, 10, numOpts{Label: i18n.T("Max characters per line"), Tooltip: i18n.T("Max characters per line"), Width: px(t, 150), Disabled: locked, OnChange: func(v float64) {
					p.doc.MaxChars = int(v)
					a.bump()
				}})
			}
			ui.Spacer()
			uiButton(i18n.T("Split into lines")).Key("st-split").Disabled(locked || empty).OnClick(func() {
				defer a.bump()
				a.splitStory(p)
			})
			secondaryIconButton(icons.MagicStick3, i18n.T("Auto-cast")).Label(i18n.T("Auto-cast")).
				Tooltip(i18n.T("Find who speaks and give each a voice")).Disabled(locked || empty).OnClick(func() {
				defer a.bump()
				a.autoCastStory(p)
			})
		})
	})
}

// storyLines is the line list.
func (a *app) storyLines(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	lines := p.doc.Lines
	heard := storyContinuity(p.doc.Model) != services.ContinuityLines
	if len(lines) == 0 {
		emptyState(icons.Dialog2, i18n.T("New story"), i18n.T("Start your story with dialogue and narration lines, and give each character a voice in the Cast."), func() {
			uiButton(i18n.T("Load sample")).Key("st-empty-sample").Disabled(locked).OnClick(func() {
				defer a.bump()
				a.loadSampleStory(p)
			})
			secondaryIconButton(icons.AddCircle, i18n.T("Add first line")).Label(i18n.T("Add first line")).Disabled(locked).OnClick(func() {
				defer a.bump()
				a.addLine(p, false)
			})
		}).Style(s.MinHeight(px(t, 160)))
		return
	}
	var after func() // a change to the lines, made once they are built
	spokenNum := storySpokenNumbers(lines)
	castLabels, castIDs := storyCastOptions(p.doc.Cast)
	lineChapters := storyLineChapters(&p.spec)
	indices := make([]int, len(lines))
	for i := range indices {
		indices[i] = i
	}
	ui.List(indices, func(i int) any {
		if i < len(p.doc.Lines) && p.doc.Lines[i].ID != "" {
			return p.doc.Lines[i].ID
		}
		return i
	}, func(i int, _ ui.ListRow) {
		if i >= len(p.doc.Lines) {
			return
		}
		l := &p.doc.Lines[i]
		num := 0
		if i < len(spokenNum) {
			num = spokenNum[i]
		}
		chIdx, ok := lineChapters[l.ID]
		if !ok {
			chIdx = -1
		}
		if f := a.storyLine(p, i, l, num, chIdx, castLabels, castIDs, locked, heard); f != nil {
			after = f
		}
	}).Key("st-lines").Style(s.Grow(1), s.MinHeight(px(t, 160)), s.Gap(px(t, 2)))
	if after != nil {
		after()
	}
}

// storyLineChapters maps each compiled line ID to its 0-based chapter index.
func storyLineChapters(spec *services.LongformSpec) map[string]int {
	m := make(map[string]int)
	for ci, ch := range spec.Chapters {
		for _, l := range ch.Lines {
			if l.ID != "" {
				m[l.ID] = ci
			}
		}
	}
	return m
}

// storyLineCanReroll reports whether the chapter containing lineID (or the
// line itself) has already been rendered or is currently re-rendering.
func (a *app) storyLineCanReroll(p *lfPage, chIdx int, lineID string) bool {
	if chIdx < 0 {
		return false
	}
	if r := a.lfRenders[p.render]; r != nil {
		if r.rec.State == core.RenderDone || r.rec.State == core.RenderRunning {
			return true
		}
		if chIdx < len(r.body.Chapters) && (r.body.Chapters[chIdx].State == services.ChapterDone || r.body.Chapters[chIdx].State == services.ChapterCached) {
			return true
		}
	}
	if st, _ := a.auditionState(p, "chapter:"+strconv.Itoa(chIdx)); st == "done" || st == "running" {
		return true
	}
	if st, _ := a.auditionState(p, "line:"+lineID); st == "done" || st == "running" {
		return true
	}
	return false
}

// storySpokenNumbers precomputes each line's 1-based spoken number in O(N)
// so storyLine never scans 0..i per row. Chapters carry 0.
func storySpokenNumbers(lines []services.StoryLine) []int {
	nums := make([]int, len(lines))
	n := 0
	for i := range lines {
		if !lines[i].Chapter {
			n++
			nums[i] = n
		}
	}
	return nums
}

// storyCastOptions precomputes the shared character selector labels and IDs
// once per storyLines build instead of allocating per row.
func storyCastOptions(cast []services.CastMember) (labels, ids []string) {
	labels = make([]string, 0, len(cast)+1)
	ids = make([]string, 0, len(cast)+1)
	labels = append(labels, i18n.T("Narrator"))
	ids = append(ids, "")
	for _, m := range cast {
		name := m.Name
		if strings.TrimSpace(name) == "" {
			name = i18n.T("Character")
		}
		labels = append(labels, name)
		ids = append(ids, m.ID)
	}
	return labels, ids
}

// storyLine is one line's row; it returns a change to make after the
// list. A flat row: number, character, what the line overrides, then
// preview, options and ⋯ (moving and removing; icons when there is room).
func (a *app) storyLine(p *lfPage, i int, l *services.StoryLine, num, chIdx int, castLabels, castIDs []string, locked, heard bool) (after func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	sel := p.sel == i && !l.Chapter
	row := probeBox("row", ui.Column().Key("line-"+l.ID)).Style(s.Gap(px(t, 6)), s.Padding(px(t, 6), px(t, sp2)), s.Radius(px(t, radiusCard)))
	if sel {
		row.Style(s.Background(k.Subtle))
	}
	if l.Chapter {
		row.Style(s.Margin(px(t, sp2), 0, 0, 0))
	}
	up := func() { after = func() { a.moveLine(p, i, -1) } }
	down := func() { after = func() { a.moveLine(p, i, 1) } }
	del := func() { after = func() { a.deleteLine(p, i) } }
	// lineMenu is the narrow row's ⋯, and every row's context menu (thread
	// #144): its text and title keep their own.
	lineMenu := func(m *ui.Menu) {
		m.Item(i18n.T("Move up")).Disabled(locked || i == 0).OnClick(func() {
			defer a.bump()
			up()
		})
		m.Item(i18n.T("Move down")).Disabled(locked || i == len(p.doc.Lines)-1).OnClick(func() {
			defer a.bump()
			down()
		})
		m.Item(i18n.T("Remove line")).Disabled(locked).OnClick(func() {
			defer a.bump()
			del()
		})
	}
	row.ContextMenu(func(m *ui.Menu) {
		styleMenu(m)
		lineMenu(m)
	})
	row.Children(func() {
		ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
			if l.Chapter {
				iconMark(icons.NotebookMinimalistic, k.Text3, "")
				uiTextInput(usePtr(a, &l.Text)).Placeholder(i18n.T("Chapter")).Key("title").Label(i18n.T("Chapter title")).
					Style(s.FontSize(px(t, fsSection)), s.FontWeight(600), s.Grow(1), s.MinWidth(0)).Disabled(locked)
			} else {
				ui.Text(strconv.Itoa(num)).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.Width(px(t, 20)), s.NoShrink(true))
				a.characterSelect(l, castLabels, castIDs, locked)
				ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center), s.Grow(1), s.MinWidth(0), s.Overflow(s.ClipX)).Children(func() {
					if l.Direction != "" || l.Emotion != "" {
						directionChip(l, heard)
					}
					if l.Voice != "" {
						tagChip(i18n.T("voice · %s", a.lfVoiceLabel(l.Voice))).Style(s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
					}
					if l.Speed > 0 {
						tagChip(strconv.FormatFloat(l.Speed, 'f', 2, 64) + "×")
					}
					if l.PauseAfter > 0 {
						tagChip(i18n.T("then %d ms", l.PauseAfter))
					}
				})
				a.auditionButton(p, "line:"+l.ID, i18n.T("Preview this line"))
				if strings.TrimSpace(l.Text) != "" && a.storyLineCanReroll(p, chIdx, l.ID) {
					tip := i18n.T("Try another take")
					if l.Reroll > 0 {
						tip = i18n.T("Try another take (take %d)", l.Reroll+1)
					}
					chState, _ := a.auditionState(p, "chapter:"+strconv.Itoa(chIdx))
					iconButton(icons.Refresh, i18n.T("Try another take")).Key("line-reroll-" + strconv.Itoa(i)).Tooltip(tip).
						Disabled(locked || chState == "running").OnClick(func() {
						defer a.bump()
						a.rerollStoryLine(p, i)
					})
				}
				iconToggle(icons.Tuning2, sel, i18n.T("Line options")).OnClick(func() {
					defer a.bump()
					if sel {
						p.sel = -1
					} else {
						p.sel = i
					}
				})
			}
			if p.narrow {
				moreMenu(i18n.T("More line actions"), lineMenu)
				return
			}
			iconButton(icons.AltArrowUp, i18n.T("Move up")).Disabled(locked || i == 0).OnClick(func() {
				defer a.bump()
				up()
			})
			iconButton(icons.AltArrowDown, i18n.T("Move down")).Disabled(locked || i == len(p.doc.Lines)-1).OnClick(func() {
				defer a.bump()
				down()
			})
			iconButton(icons.Close, i18n.T("Remove line")).Disabled(locked).OnClick(func() {
				defer a.bump()
				del()
			})
		})
		if l.Chapter {
			return
		}
		uiTextArea(usePtr(a, &l.Text)).Placeholder(i18n.T("Dialogue or narration… [pause 500ms] for a silent break")).
			Lines(1, 10).Key("text").
			Label(i18n.T("Line %d", num)).Style(s.MinHeight(0)).Disabled(locked).OnChange(func() {
			l.Reroll = 0
		})
		if sel {
			a.lineOptions(p, l, locked)
		}
	})
	return after
}

// characterSelect picks a line's character using precomputed cast options.
func (a *app) characterSelect(l *services.StoryLine, labels, ids []string, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	cur := labels[0]
	if i := slices.Index(ids, l.Character); i >= 0 {
		cur = labels[i]
	}
	uiSelect(localPtr(&cur), labels).Key("who").Label(i18n.T("Character")).Style(s.Width(px(t, 150)), s.Shrink(1), s.MinWidth(px(t, 90))).Disabled(locked).OnChange(func() {
		a.pullPtr(&cur)
		defer a.bump()
		if i := slices.Index(labels, cur); i >= 0 && l.Character != ids[i] {
			l.Character = ids[i]
			l.Reroll = 0
		}
	})
}

// lineOptions: direction, voice override, speed, pause after, and
// Insert ▾ (tones, a pause).
func (a *app) lineOptions(p *lfPage, l *services.StoryLine, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	e := entryFor(p.doc.Model)
	ui.Column().Key("opts").Style(s.Gap(px(t, sp1)), s.Padding(px(t, sp1), 0, 0, px(t, 26))).Children(func() {
		if storyContinuity(p.doc.Model) != services.ContinuityLines {
			a.lineDirection(p, l, locked) // stories_perf_view.go: heard as an instruction or an intensity
		}
		formRow("opt-voice", i18n.T("Voice of this line"), "", func() {
			ui.Box().Style(s.Width(px(t, 220)), s.Shrink(1), s.MinWidth(0)).Children(func() {
				a.lfVoiceSelect("line-voice-"+l.ID, &l.Voice, e, i18n.T("The character's voice"), locked)
			})
		})
		sp := l.Speed
		if sp == 0 {
			sp = p.doc.Speed
			if sp <= 0 {
				sp = 1
			}
		}
		if e.Has(catalog.CapSpeed) {
			spSig := localPtr(&sp)
			formRow("opt-speed", i18n.T("Speed"), "", func() {
				snapped(ui.Slider(spSig, 0.5, 2).Key("line-speed").Label(i18n.T("Speed")).Style(s.Width(px(t, 160)), s.Shrink(1)).Disabled(locked), &sp, 0.05).OnChange(func() {
					l.Speed = spSig.Peek()
				})
				ui.Text(func() string { return strconv.FormatFloat(spSig.Get(), 'f', 2, 64) + "×" }).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2), s.NoShrink(true))
				if l.Speed > 0 {
					iconButton(icons.Restart, i18n.T("Reset")).Disabled(locked).OnClick(func() {
						l.Speed = 0
						a.bump()
					})
				}
			})
		}
		formRow("opt-pause", i18n.T("Pause after (ms)"), "", func() {
			ms := float64(l.PauseAfter)
			numberInput(ui.NewSignal(ms), 0, 10000, 50, numOpts{Label: i18n.T("Pause after (ms)"), Width: px(t, 150), Disabled: locked, OnChange: func(v float64) {
				l.PauseAfter = int(v)
				a.bump()
			}})
		})
		formRow("opt-insert", i18n.T("Tone"), i18n.T("Switch voice inside a line with [voice:NAME] … [voice:default]; NAME is a character or a voice."), func() {
			dropButton(icons.AddCircle, i18n.T("Insert")).Disabled(locked).Menu(func(m *ui.Menu) {
				for _, tag := range toneTags {
					m.Item(nonVerbalLabel(tag)).OnClick(func() {
						defer a.bump()
						appendTag(l, "["+tag+"]")
					})
				}
				m.Separator()
				m.Item(i18n.T("Insert pause")).OnClick(func() {
					defer a.bump()
					appendTag(l, "[pause 500ms]")
				})
			})
		})
	})
}

// storyCast is the cast panel.
func (a *app) storyCast(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	e := entryFor(p.doc.Model)
	if len(p.doc.Cast) == 0 {
		caption(i18n.T("No characters yet: Auto-cast finds them, or add one."))
	}
	castCounts := make(map[string]int, len(p.doc.Cast))
	for i := range p.doc.Lines {
		if id := p.doc.Lines[i].Character; id != "" {
			castCounts[id]++
		}
	}
	remove := ""
	for i := range p.doc.Cast {
		m := &p.doc.Cast[i]
		fillCard().Style(s.Padding(px(t, sp2)), s.Gap(px(t, 6))).Children(func() {
			ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center)).Children(func() {
				uiTextInput(usePtr(a, &m.Name)).Placeholder(i18n.T("Character name")).Key("name").Label(i18n.T("Character name")).Style(s.Grow(1), s.MinWidth(0)).Disabled(locked)
				tagChip(i18n.N(castCounts[m.ID], "%d line", "%d lines", castCounts[m.ID]))
				iconButton(icons.Close, i18n.T("Remove character")).Tooltip(i18n.T("Remove character: its lines go to the narrator")).Disabled(locked).OnClick(func() {
					defer a.bump()
					remove = m.ID
				})
			})
			a.lfVoiceSelect("cast-voice-"+m.ID, &m.Voice, e, i18n.T("Default voice"), locked)
			level := storyContinuity(p.doc.Model)
			if level != services.ContinuityLines && (m.Baseline != "" || storyHasEmotions(&p.doc)) {
				baselineSelect(m, locked) // stories_perf_view.go
			}
			if level != services.ContinuityInstruct {
				return // a persona is an instruction: only models that take one hear it
			}
			uiTextInput(usePtr(a, &m.Persona)).Placeholder(i18n.T("Persona: age, temperament, way of speaking")).Key("persona").
				Label(i18n.T("Persona of %s", m.Name)).Tooltip(i18n.T("How this character speaks, for models that take instructions: “seven, lively, coaxing”. Never spoken.")).Disabled(locked)
		})
	}
	if remove != "" {
		a.removeCast(p, remove)
	}
	ui.Row().Style(s.Gap(px(t, sp1)), s.Wrap(true)).Children(func() {
		ghostIconButton(icons.AddCircle, i18n.T("Add character")).Label(i18n.T("Add character")).Disabled(locked).OnClick(func() {
			defer a.bump()
			p.doc.Cast = append(p.doc.Cast, services.CastMember{ID: core.NewID(time.Now()), Name: i18n.T("Character")})
		})
		ghostButton(i18n.T("Voices")).Tooltip(i18n.T("Clone, design or pick voices")).OnClick(func() {
			defer a.bump()
			a.navigate("/voices")
		})
	})
}
