package main

// The Stories model picker's 「整场对话」 section (thread #84). The dialogue
// models (SoulX-Podcast, MOSS-TTSD: catalogue capability "dialogue",
// hidden from the speech pickers because they speak whole scenes, not one
// line) were reachable only from the Performance section's Whole dialogue
// switch, collapsed by default and named after the feature: people looked
// for them in the model picker and did not find them. The section lists
// them there, with what they need; choosing one turns whole dialogue on
// with it, and the story's own model stays as the narration and fallback
// model (the button says so). Macs with too little memory, and stories in
// other languages, see them greyed out with the reason.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// pickerDialogue is what a picker needs for the whole-dialogue section.
type pickerDialogue struct {
	Models []catalog.Entry            // the catalogue's dialogue models, the default first
	Why    func(catalog.Entry) string // why one cannot be used here ("" = it can)
	On     bool                       // whole dialogue is on (and can run)
	Cur    catalog.Entry              // the one it uses, or would use
	Pick   func(catalog.Entry)        // turn it on with this one
	Off    func()                     // turn it off: every line on the story's model
	// The section's words where they are not a story's (the dub, thread
	// #89; "": the story's): its heading and ⓘ, the off row's note, the
	// heading of the speech models and what the button says of the
	// picker's own model.
	Head, Tip, OffLabel, OffNote, RestHead string
	RestFor                                func(model string) string
}

// pickerDialogueTexts are a picker's dialogue section's words.
type pickerDialogueTexts struct {
	head, tip, offLabel, offNote, restHead string
	restFor                                func(string) string
}

// texts are the section's words, the story's where dl leaves them.
func (dl *pickerDialogue) texts() pickerDialogueTexts {
	if dl.Head != "" {
		return pickerDialogueTexts{dl.Head, dl.Tip, dl.OffLabel, dl.OffNote, dl.RestHead, dl.RestFor}
	}
	return pickerDialogueTexts{
		head:     i18n.T("Whole dialogue (multi-speaker models)"),
		tip:      i18n.T("A dialogue model speaks the characters' lines a scene at a time, each line hearing the lines before it, so they answer each other. Narration, and lines it does not say clearly, stay on the story's model."),
		offLabel: i18n.T("Turn whole dialogue off"), offNote: i18n.T("Every line on the story's model"),
		restHead: i18n.T("Narration and fallback · Recommended"),
		restFor:  func(m string) string { return i18n.T("Narration and fallback: %s", m) },
	}
}

// pickerDialogueRows builds the section, or with find only the models
// that match it; it returns how many models it showed.
func (a *app) pickerDialogueRows(key string, dl *pickerDialogue, find string, done func()) int {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	var shown []catalog.Entry
	for _, e := range dl.Models {
		if e.Matches(find) {
			shown = append(shown, e)
		}
	}
	if len(shown) == 0 {
		return 0
	}
	tx := dl.texts()
	ui.Row().Key(key+"-dialogue-head").Style(s.Gap(px(t, 6)), s.Align(s.Center), s.Padding(px(t, 4), px(t, sp2), px(t, 2))).Children(func() {
		ui.Text(tx.head).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.Text3), s.Shrink(1), s.MinWidth(0))
		infoTip(tx.tip)
	})
	var cur catalog.Entry
	if dl.On {
		cur = dl.Cur
	}
	for _, e := range shown {
		why := dl.Why(e)
		facts := i18n.T("Needs %g GB of memory", e.MinMemoryGB) + " · " + e.Label
		if why != "" {
			facts = e.Label // the reason says what it needs
		}
		a.pickerRowX(e, cur.ID != "" && e.ID == cur.ID, e.Description(), why, facts, why == "", func(e catalog.Entry) {
			done()
			if !dl.On || e.ID != dl.Cur.ID {
				dl.Pick(e)
			}
		})
	}
	if dl.On && find == "" {
		label := tx.offLabel
		b := ui.ButtonBase().Key(key+"-dialogue-off").Style(s.Padding(px(t, 6), px(t, sp2)), s.Radius(px(t, radiusControl)), s.Gap(px(t, sp2)), s.Align(s.Center)).Label(label)
		b.Style(s.Hover(s.Background(k.Hover)))
		b.OnClick(func() {
			defer a.bump()
			done()
			dl.Off()
		})
		b.Children(func() {
			ui.Icon(icons.CloseCircle.Linear()).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text2), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
				ui.Text(label).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
				ui.Text(tx.offNote).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			})
		})
	}
	return len(shown)
}
