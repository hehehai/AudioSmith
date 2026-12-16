package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// savedVoiceCard is the done card of Clone and Design: v's portrait and
// name under "Saved to My voices", extra (nil none: Clone's reference
// grade), then the hand-offs — Listen, Use in Text to speech, Voice
// details. key keys the card; the hand-off row is keyed prefix+"-handoffs".
func (a *app) savedVoiceCard(key, prefix string, v *core.Voice, extra func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	id := v.ID
	playing := a.savedPlaying(v)
	hover := ui.NewSignal(false)
	card := ui.Column().Key(key).Style(s.Gap(px(t, sp3)), s.Padding(px(t, sp5)), s.Radius(px(t, radiusCard)), s.Background(k.Subtle))
	card.OnHover(func(in bool) { hover.Set(in) })
	card.Children(func() {
		ui.Row().Style(s.Gap(px(t, sp3)), s.Align(s.Center)).Children(func() {
			a.voiceOrb(voiceOrbOpts{ID: v.ID, Name: v.Name, Img: a.portrait(v), Size: 36, Playing: playing, Hover: hover})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 2))).Children(func() {
				statusMark(icons.CheckCircle, s.Palette.Success, i18n.T("Saved to My voices"))
				ui.Text(v.Name).Style(s.FontSize(px(t, fsTitle)), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			})
		})
		if extra != nil {
			extra()
		}
		handoffRow(prefix+"-handoffs", func() {
			label, ic := i18n.T("Listen"), icons.Play
			if a.savedPlaying(v) {
				label, ic = i18n.T("Stop"), icons.Pause
			}
			secondaryIconButton(ic, label).Label(label).OnClick(func() {
				defer a.bump()
				a.previewSaved(v)
			})
			primaryButton(i18n.T("Use in Text to speech")).OnClick(func() {
				defer a.bump()
				if v := a.findVoice(id); v != nil {
					a.useVoiceInStudio(v)
				}
			})
		}, func() {
			ghostButton(i18n.T("Voice details") + " ›").OnClick(func() {
				defer a.bump()
				a.openVoiceEditor(id)
			})
		})
	})
}
