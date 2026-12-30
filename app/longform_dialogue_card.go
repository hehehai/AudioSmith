package main

// The dialogue-model controls Stories (「整场对话」) and Audiobook
// (「对话段」) share: the switch, the model select when more than one
// dialogue model can run here, and the download row.

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// dialogueCardText is a page's wording of the dialogue-model controls.
type dialogueCardText struct {
	title     string                          // the switch's row and label
	about     func(e catalog.Entry) string    // the switch's info
	pick      string                          // the model select's row and label
	pickAbout func(a, b catalog.Entry) string // the select's info, of the two models
}

// dialogueModelCard is the dialogue switch (keys <key>-dialogue-row,
// <key>-dialogue) and, when it is on and more than one dialogue model can
// run, the model select (<key>-dialogue-model). It returns the dialogue
// model, whether it is on, and why it cannot run here ("" when it can).
func (a *app) dialogueModelCard(d *services.LongformDoc, key string, txt dialogueCardText, locked bool) (catalog.Entry, bool, string) {
	e, choices, blocked := dialogueChoice(a.macMemoryGB(), d)
	on := d.Production.Dialogue && blocked == ""
	formRow(key+"-dialogue-row", txt.title, txt.about(e), func() {
		onSig := ui.NewSignal(on)
		ui.Switch(onSig, "").Key(key + "-dialogue").Label(txt.title).Disabled(locked || blocked != "").OnChange(func() {
			v := onSig.Peek()
			d.Production.Dialogue = v
			if v {
				d.Production.DialogueModel = e.Repo
				if d.Kind == core.ProjectStory && e.Family == "soulx_podcast" {
					d.Production.DialogueTags = true
				}
			}
			a.bump()
		})
	})
	if on && len(choices) > 1 {
		// By their friendly names, as the model picker (thread #84).
		fieldInfo(txt.pick, txt.pickAbout(choices[0], choices[1]), func() {
			names := make([]string, len(choices))
			for i, x := range choices {
				names[i] = modelSelectLabel(x)
			}
			cur := modelSelectLabel(e)
			uiSelect(localPtr(&cur), names).Key(key + "-dialogue-model").Label(txt.pick).Tooltip(modelTip(e)).Disabled(locked).OnChange(func() {
				a.pullPtr(&cur)
				defer a.bump()
				if i := slices.Index(names, cur); i >= 0 {
					e = choices[i]
					d.Production.DialogueModel = e.Repo
					if d.Kind == core.ProjectStory && e.Family == "soulx_podcast" {
						d.Production.DialogueTags = true
					}
				}
			})
		})
	}
	return e, on, blocked
}

// dialogueDownloadRow says the dialogue model e is not downloaded, with
// its Download button (key <key>-dialogue-dl) or a spinner; row is the
// row's context (keyed or not).
func (a *app) dialogueDownloadRow(rowKey, key string, e catalog.Entry, downloading, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	row := ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true))
	if rowKey != "" {
		row.Key(rowKey)
	}
	row.Children(func() {
		caption(i18n.T("%s is not downloaded (%s).", modelRef(e), catalog.HumanSize(e.Size))).Style(s.TextColor(k.Text2), s.Shrink(1))
		if downloading {
			ui.Spinner()
		} else {
			secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Download")).Key(key + "-dialogue-dl").Label(i18n.T("Download")).Disabled(locked).OnClick(func() {
				defer a.bump()
				a.download(e)
			})
		}
	})
}
