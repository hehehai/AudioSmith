package main

// Stories → inspector → Performance: how the story's dialogue flows
// (story_pacing.go in services): the pacing preset and merged turns, the
// scene, the AI director, and what the chosen model does with them (its
// continuity level). Personas sit on the cast cards, directions on the
// lines (stories_view.go).

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// pacingLabels are the pacing presets' names, in services.Pacings order.
func pacingLabels() []string {
	return []string{i18n.T("Dialogue (tight)"), i18n.T("Reading (standard)"), i18n.T("Relaxed"), i18n.T("Fixed gap")}
}

// pacingLabel is a document's pacing's name.
func pacingLabel(pacing string) string {
	i := slices.Index(services.Pacings, pacing)
	if i < 0 {
		i = len(services.Pacings) - 1
	}
	return pacingLabels()[i]
}

// storyContinuity is what the story's model does with scene, personas
// and directions (services.Continuity*).
func storyContinuity(model string) string {
	return services.ContinuityOf(modelInfo(model).Traits)
}

// continuityLabel names a continuity level; continuityTip explains it.
func continuityLabel(level string) string {
	switch level {
	case services.ContinuityInstruct:
		return i18n.T("Directed delivery")
	case services.ContinuityIntensity:
		return i18n.T("Directed intensity")
	}
	return i18n.T("Line by line")
}

func continuityTip(level string) string {
	switch level {
	case services.ContinuityInstruct:
		return i18n.T("This model hears each line's emotion as a short instruction (lines the first AI director directed: the scene, the persona and the direction), so the lines carry the moment's feeling. Never spoken.")
	case services.ContinuityIntensity:
		return i18n.T("This model hears how strong each line's emotion is (its exaggeration), not the emotion itself.")
	}
	if rec, ok := useModel(catalog.UseDirectedClone, catalog.WorkflowStory); ok {
		return i18n.T("This model says each line as written: scene, personas and directions are kept but not heard. Pacing and merged turns still apply. For directed delivery, use %s (it keeps cloned voices), %s or %s.", modelRef(rec), modelRefID(idCustomVoice), modelRefID(idVoiceDesign))
	}
	return i18n.T("This model says each line as written: scene, personas and directions are kept but not heard. Pacing and merged turns still apply. For directed delivery, use %s or %s.", modelRefID(idCustomVoice), modelRefID(idVoiceDesign))
}

// storyDirectedAdvice, under a model that doesn't hear a directed
// story: the models that do, the one recommended for cloned voices
// (presets: VoxCPM2, thread #167) first, with a link that picks it. The
// story's model changes only when the user follows it.
func (a *app) storyDirectedAdvice(p *lfPage, locked bool) {
	c := ui.Current()
	k := tok(curTheme(c))
	rec, ok := useModel(catalog.UseDirectedClone, catalog.WorkflowStory)
	if !ok {
		caption(i18n.T("Switch to %s or %s (Setup) to hear the directions.", modelRefID(idCustomVoice), modelRefID(idVoiceDesign))).Style(s.TextColor(k.Text3))
		return
	}
	ui.Column().Key("perf-advice").Style(s.Gap(px(curTheme(c), 2))).Children(func() {
		caption(i18n.T("To hear the directions, switch to %s (recommended: it keeps cloned voices), or to %s or %s.", modelRef(rec), modelRefID(idCustomVoice), modelRefID(idVoiceDesign))).Style(s.TextColor(k.Text3))
		if !locked {
			linkButton(i18n.T("Use %s", rec.DisplayName())).Style(s.AlignSelf(s.Start)).OnClick(func() {
				p.doc.Model, p.auto = rec.Repo, false
				a.bump()
			})
		}
	})
}

// storyPerformance is the Performance section.
func (a *app) storyPerformance(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	d := &p.doc
	level := storyContinuity(d.Model)
	ui.Row().Key("perf-level").Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
		col := k.Text2
		ic := icons.Dialog2
		if level == services.ContinuityInstruct {
			col, ic = k.AccentInk, icons.MagicStick3
		}
		statusMark(ic, col, continuityLabel(level)).Style(s.Shrink(1))
		infoTip(continuityTip(level))
	})
	if level == services.ContinuityLines && storyDirected(d) {
		a.storyDirectedAdvice(p, locked)
	}

	// Pacing.
	labels := pacingLabels()
	cur := pacingLabel(d.Production.Pacing)
	fieldInfo(i18n.T("Pacing"), i18n.T("How long the silences between lines are: shorter when a character goes on or answers a question, a little longer after a statement, shortest when a line is cut off (… —). Fixed gap: one gap for every line, as stories made before pacing have. A line's own pause after it wins."), func() {
		uiSelect(localPtr(&cur), labels).Key("perf-pacing").Label(i18n.T("Pacing")).Disabled(locked).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			if i := slices.Index(labels, cur); i >= 0 {
				d.Production.Pacing = services.Pacings[i]
			}
		})
	})
	a.storyDialogue(p, locked) // stories_dialogue_view.go
	// Scene and the AI director: only for models that hear them.
	if level == services.ContinuityLines {
		return
	}
	fieldInfo(i18n.T("Scene"), i18n.T("Where and when, who these people are to each other, the mood. Models that take instructions hear it with every line; it is never spoken."), func() {
		uiTextArea(usePtr(a, &d.Scene)).Placeholder(i18n.T("Evening at home: the child wants a kitten, the mother hesitates but softens")).
			Lines(2, 5).Key("perf-scene").
			Label(i18n.T("Scene")).Style(s.MinHeight(0)).Disabled(locked)
	})
	ui.Row().Key("perf-director").Style(s.Gap(px(t, 6)), s.Align(s.Center), s.Wrap(true)).Children(func() {
		label := i18n.T("AI director")
		tip := i18n.T("A language model reads the whole story and plans its emotions: a baseline for each character, and for each line an emotion and its strength, mostly steady, with the turns of the scene marked. You can change any of them; directing again keeps what you set.")
		disabled := locked || p.directing || len(storyScript(d, nil).Lines) == 0
		if storyDirected(d) {
			dropButton(icons.MagicStick3, label).Tooltip(tip).Disabled(disabled).Menu(func(m *ui.Menu) {
				m.Item(i18n.T("Fill in what is empty")).OnClick(func() {
					defer a.bump()
					a.directStory(p, false)
				})
				m.Item(i18n.T("Direct again (replace all)")).OnClick(func() {
					defer a.bump()
					a.directStory(p, true)
				})
				m.Separator()
				m.Item(i18n.T("Clear scene, personas, directions and emotions")).OnClick(func() {
					defer a.bump()
					a.clearDirection(p)
				})
			})
		} else {
			secondaryIconButton(icons.MagicStick3, label).Label(label).Tooltip(tip).Disabled(disabled).OnClick(func() {
				defer a.bump()
				a.directStory(p, false)
			})
		}
		if p.directing {
			ui.Spinner()
			caption(i18n.T("Directing…"))
		} else if n := directedLines(d); n > 0 {
			caption(i18n.N(n, "%d line directed", "%d lines directed", n)).Style(s.TextColor(k.Text3))
		}
	})
}

// directedLines counts the lines with a direction or an emotion.
func directedLines(d *services.LongformDoc) int {
	n := 0
	for _, l := range d.Lines {
		if (l.Direction != "" || l.Emotion != "") && !l.Chapter {
			n++
		}
	}
	return n
}

// clearDirection empties the scene, personas, baselines, directions and
// emotions, with Undo.
func (a *app) clearDirection(p *lfPage) {
	before := p.doc
	before.Lines = slices.Clone(p.doc.Lines)
	before.Cast = slices.Clone(p.doc.Cast)
	p.doc.Scene = ""
	for i := range p.doc.Cast {
		p.doc.Cast[i].Persona, p.doc.Cast[i].Baseline = "", ""
	}
	for i := range p.doc.Lines {
		l := &p.doc.Lines[i]
		l.Direction, l.Intensity, l.Emotion, l.Turn, l.Note, l.EmotionByUser = "", 0, "", false, "", false
	}
	a.toastUndo(i18n.T("Cleared the scene, personas, directions and emotions"), func() {
		p.doc.Scene, p.doc.Lines, p.doc.Cast = before.Scene, before.Lines, before.Cast
	})
}

// intensityLabels are a direction's intensities (0 = not set).
func intensityLabels() []string {
	return []string{i18n.T("Intensity: —"), i18n.T("Restrained"), i18n.X("intensity", "Clear"), i18n.T("Strong")}
}

// emotionLabels are the emotions' names, in services.Emotions order.
func emotionLabels() []string {
	return []string{i18n.X("emotion", "Steady"), i18n.X("emotion", "Happy"), i18n.X("emotion", "Excited"), i18n.X("emotion", "Tender"),
		i18n.X("emotion", "Pleading"), i18n.X("emotion", "Hesitant"), i18n.X("emotion", "Worried"), i18n.X("emotion", "Hurt"),
		i18n.X("emotion", "Sad"), i18n.X("emotion", "Angry"), i18n.X("emotion", "Scared"), i18n.X("emotion", "Surprised"),
		i18n.X("emotion", "Apologetic")}
}

// emotionLabel names an emotion ("" for none).
func emotionLabel(e string) string {
	if i := slices.Index(services.Emotions, services.NormEmotion(e)); i >= 0 {
		return emotionLabels()[i]
	}
	return ""
}

// emotionIntensityLabels are an emotion's intensities, 0–3.
func emotionIntensityLabels() []string {
	return []string{i18n.X("intensity", "Barely"), i18n.T("Restrained"), i18n.X("intensity", "Clear"), i18n.T("Strong")}
}

// directionChip is a line's direction as a chip ("pleading · strong",
// "hurt · 2 · turn"), greyed when the model does not hear it.
func directionChip(l *services.StoryLine, heard bool) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	text := l.Direction
	switch {
	case l.Emotion != "":
		if text == "" {
			text = emotionLabel(l.Emotion)
		}
		text += " · " + strconv.Itoa(min(max(l.Intensity, 0), 3))
		if l.Turn {
			text += " · " + i18n.X("emotion", "turn")
		}
	case l.Intensity == services.IntensityLight || l.Intensity == services.IntensityStrong:
		text += " · " + intensityLabels()[l.Intensity] // "clear" is the usual: unsaid
	}
	col, bg := k.AccentInk, k.AccentSoft
	tip := i18n.T("Direction: %s", text)
	if l.Note != "" {
		tip += "\n" + l.Note
	}
	if !heard {
		col, bg = k.Text3, k.Hover
		tip = i18n.T("Direction: %s (this model does not hear it)", text)
	}
	return ui.Text(text).Style(s.FontSize(px(t, fsMicro)), s.TextColor(col), s.SingleLine(true), s.Ellipsis("…"), s.Padding(px(t, 1), px(t, 6)), s.Radius(px(t, radiusTag)), s.Background(bg), s.Shrink(1), s.MinWidth(0), s.MaxWidth(px(t, 180))).Tooltip(tip)
}

// lineDirection is the direction row of a line's options: its emotion,
// intensity and turn (the second AI director's), or the first
// director's direction and intensity. What the user changes there the
// director keeps.
func (a *app) lineDirection(p *lfPage, l *services.StoryLine, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	if l.Emotion != "" || !storyDirected(&p.doc) || storyHasEmotions(&p.doc) {
		a.lineEmotion(l, locked)
		return
	}
	formRow("opt-direction", i18n.X("story", "Direction"), i18n.T("How this line is said: “pleading”, “softly, holding back tears”. Models that take instructions hear it; it is never spoken."), func() {
		uiTextInput(usePtr(a, &l.Direction)).Placeholder(i18n.T("e.g. pleading")).Key("line-direction").Label(i18n.X("story", "Direction")).
			Style(s.Width(px(t, 150)), s.Shrink(1), s.MinWidth(px(t, 90))).Disabled(locked)
		labels := intensityLabels()
		cur := labels[min(max(l.Intensity, 0), len(labels)-1)]
		curSig := ui.NewSignal(cur)
		uiSelect(curSig, labels).Key("line-intensity").Label(i18n.T("Intensity")).Style(s.Width(px(t, 110)), s.Shrink(1), s.MinWidth(px(t, 80))).Disabled(locked || l.Direction == "").OnChange(func() {
			l.Intensity = slices.Index(labels, curSig.Peek())
			a.bump()
		})
	})
}

// personaSummary is the Performance section's summary: the pacing.
func personaSummary(d *services.LongformDoc) string { return pacingLabel(d.Production.Pacing) }

// storyHasEmotions says whether any line of a story has an emotion.
func storyHasEmotions(d *services.LongformDoc) bool {
	for _, l := range d.Lines {
		if l.Emotion != "" {
			return true
		}
	}
	return false
}

// lineEmotion is the emotion row of a line's options: emotion, intensity,
// turn, the user's own wording, and the director's note.
func (a *app) lineEmotion(l *services.StoryLine, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	formRow("opt-emotion", i18n.T("Emotion"), i18n.T("How this line feels, in the AI director's words: most lines are steady (the character's baseline goes on), a few carry a strong feeling. Models that take instructions hear a short instruction made from it; it is never spoken."), func() {
		labels := append([]string{i18n.T("Emotion: —")}, emotionLabels()...)
		cur := labels[0]
		if i := slices.Index(services.Emotions, l.Emotion); i >= 0 {
			cur = labels[i+1]
		}
		uiSelect(localPtr(&cur), labels).Key("line-emotion").Label(i18n.T("Emotion")).Style(s.Width(px(t, 120)), s.Shrink(1), s.MinWidth(px(t, 80))).Disabled(locked).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			prev := l.Emotion
			l.Emotion, l.EmotionByUser = "", true
			if i := slices.Index(labels, cur); i > 0 {
				l.Emotion = services.Emotions[i-1]
			}
			if l.Emotion != prev {
				l.Reroll = 0
			}
		})
		il := emotionIntensityLabels()
		ci := il[min(max(l.Intensity, 0), 3)]
		ciSig := ui.NewSignal(ci)
		uiSelect(ciSig, il).Key("line-emotion-intensity").Label(i18n.T("Intensity")).Style(s.Width(px(t, 100)), s.Shrink(1), s.MinWidth(px(t, 70))).
			Disabled(locked || l.Emotion == "").OnChange(func() {
			l.Intensity, l.EmotionByUser = slices.Index(il, ciSig.Peek()), true
			a.bump()
		})
		ui.Checkbox(usePtr(a, &l.Turn), i18n.X("emotion", "Turn")).Key("line-turn").Tooltip(i18n.T("A turn of the scene: the feeling may change at once here (elsewhere it moves a step at a time).")).
			Disabled(locked || l.Emotion == "").OnChange(func() {
			a.pullPtr(&l.Turn)
			l.EmotionByUser = true
			a.bump()
		})
	})
	if l.Emotion == "" {
		return
	}
	formRow("opt-own-words", i18n.T("Own words"), i18n.T("Say how the line is delivered in your own words (“撒娇”, “softly”) in place of the emotion's wording; at most about ten characters."), func() {
		uiTextInput(usePtr(a, &l.Direction)).Placeholder(services.EmotionInstruct(l.Emotion, l.Intensity, "", false, i18n.Locale() == "zh-Hans")).Key("line-direction").
			Label(i18n.T("Own words")).Style(s.Width(px(t, 180)), s.Shrink(1), s.MinWidth(px(t, 90))).Disabled(locked).OnChange(func() {
			a.pullPtr(&l.Direction)
			l.EmotionByUser = true
		})
	})
	if l.Note != "" {
		caption(l.Note).Style(s.TextColor(k.Text3))
	}
}

// baselineSelect picks a character's baseline emotion.
func baselineSelect(m *services.CastMember, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	labels := append([]string{"—"}, emotionLabels()...)
	cur := labels[0]
	if i := slices.Index(services.Emotions, m.Baseline); i >= 0 {
		cur = labels[i+1]
	}
	ui.Row().Key("baseline-row").Style(s.Gap(px(t, sp1)), s.Align(s.Center)).Children(func() {
		caption(i18n.T("Usual mood")).Style(s.TextColor(k.Text2), s.NoShrink(true))
		curSig := ui.NewSignal(cur)
		uiSelect(curSig, labels).Key("baseline").Label(i18n.T("Baseline mood of %s", m.Name)).
			Tooltip(i18n.T("The character's usual feeling in this story: their steady lines are said in it, faintly.")).
			Style(s.Grow(1), s.Shrink(1), s.MinWidth(px(t, 90))).Disabled(locked).OnChange(func() {
			m.Baseline = ""
			if i := slices.Index(labels, curSig.Peek()); i > 0 {
				m.Baseline = services.Emotions[i-1]
			}
		})
	})
}
