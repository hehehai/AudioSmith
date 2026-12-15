package main

// Text to speech's right panel (0.5 F3, after ElevenLabs): two underline
// tabs, 设置 | 历史. 设置 is the voice and the model as selector rows,
// the speed, the language and autoplay as rows, and 「高级」 at the foot
// (studio_inspector.go); 历史 is this page's takes (studio_history.go).
// Beside the script when the window has room, else a drawer over it that
// the toolbar's toggle opens.

import (
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// studioPanelWidth is the right panel's width at 100 %.
const studioPanelWidth = 340

// studioPanelState is the panel's view state.
type studioPanelState struct {
	tab int // 0 设置, 1 历史
	// recommend: the voice picker was opened by 「✦ 推荐」; regen: by
	// 「换个音色」, so the voice picked makes the take again.
	recommend, regen bool
	// use is the use case of the example the script was filled with
	// (studio_examples.go), until the script is emptied.
	use string
	// scriptFill is the script scroll's height last frame (studio_view.go).
	scriptFill float32
}

const (
	studioTabSettings = iota
	studioTabHistory
)

// studioPanel is the panel: the tabs, then the chosen tab's content in a
// scroll. drawer adds a close button (the panel over the script).
func (a *app) studioPanel(drawer bool) {
	c := ui.Current()
	t := c.Theme()
	ui.Row().Style(style.Padding(px(t, panelPad), px(t, panelPad), 0), style.Gap(px(t, sp2)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		// A segmented control, not underlined tabs (user, 10-31).
		segmentedTabs("studio-tabs", usePtr(a, &a.ttsUI.tab), i18n.T("Settings"), i18n.T("History")).Label(i18n.T("Text to speech panel")).Style(style.NoShrink(true))
		ui.Box().Style(style.Grow(1))
		if drawer {
			iconButton(icons.Close, i18n.T("Close")).OnClick(func() {
				defer a.bump()
				a.composer.panel, a.composer.panelSet = false, true
			})
		}
	})
	scrollView(a, "studio-panel-"+[]string{"settings", "history"}[a.ttsUI.tab]).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		animatedTabContent("studio-panel", a.ttsUI.tab, func() {
			ui.Column().Style(style.Padding(px(t, panelPad)), style.Gap(px(t, sp4))).Children(func() {
				if a.ttsUI.tab == studioTabHistory {
					a.studioHistory()
					return
				}
				a.inspector()
			})
		})
	})
}

// showStudioPanel shows the panel at tab: beside the script, or as the
// drawer when the window is narrow.
func (a *app) showStudioPanel(tab int) {
	a.ttsUI.tab = tab
	a.composer.panel, a.composer.panelSet = true, true
	a.bump()
}

// openRecommend opens the voice picker with voices for the script first.
func (a *app) openRecommend() {
	a.showStudioPanel(studioTabSettings)
	a.ttsUI.recommend = true
	a.voicePickerOpen(studioVoiceKey, true)
}

// revoice is 「换个音色再生成」: take t's whole recipe back into the form
// (none: the form as it is), then the voice picker, where the voice
// picked makes the take again.
func (a *app) revoice(t *core.Take) {
	if t != nil {
		a.reuse(t)
	}
	a.showStudioPanel(studioTabSettings)
	a.ttsUI.regen, a.ttsUI.recommend = true, true
	a.voicePickerOpen(studioVoiceKey, true)
}

// voiceHeader is the Voice section's title row: 音色, and 「✦ 推荐」 on the
// right.
func (a *app) voiceHeader() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
		ui.Text(i18n.T("Voice")).Style(style.FontWeight(600), style.Grow(1))
		label := i18n.T("Recommend")
		b := ghostBase().Style(style.Padding(px(t, 2), px(t, 6)), style.Gap(px(t, 4)), style.Align(style.Center)).Label(label).
			Tooltip(i18n.T("Voices for the script's language and use"))
		b.Children(func() {
			b.Style(style.TextColor(k.Text2), style.Hover(style.TextColor(k.Text)))
			col := k.Text2
			ui.Icon(icons.Stars.Linear).Style(style.Width(px(t, 13)), style.Height(px(t, 13)), style.TextColor(col))
			ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.SingleLine(true))
		})
		b.OnClick(func() {
			defer a.bump()
			a.openRecommend()
		})
	})
}

// speedField is the speed: its name and value, the slider, and its ends.
func (a *app) speedField() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	speedSig := sliderPtr(a, &a.speed)
	ui.Column().Key("speed-field").Style(style.Gap(px(t, 4))).Children(func() {
		ui.Row().Children(func() {
			ui.Text(i18n.T("Speed")).Style(style.FontWeight(600), style.Grow(1))
			ui.Text(func() string { return strconv.FormatFloat(speedSig.Get(), 'f', 2, 64) + "×" }).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
		})
		snapped(ui.Slider(speedSig, 0.5, 2).Key("speed").Label(i18n.T("Speed")), &a.speed, 0.05)
		ui.Row().Children(func() {
			ui.Text(i18n.X("speed", "Slower")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.Grow(1))
			ui.Text(i18n.X("speed", "Faster")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
		})
	})
}

// settingsRows are the rows under the speed: the script's language (when
// the model takes one) and autoplay.
func (a *app) settingsRows(p catalog.Entry) {
	if p.Has(catalog.CapLanguage) || p.ID == "custom" {
		formRow("language-row", i18n.T("Language"), i18n.T("The language of the script; Auto-detect reads it from the text."), func() {
			a.languagePicker()
		})
	}
	formRow("autoplay-row", i18n.T("Play when ready"), i18n.T("Play each take when it is ready"), func() {
		on := a.autoplay
		onSig := localPtr(&on)
		ui.Switch(onSig, "").Key("autoplay").Label(i18n.T("Play when ready")).OnChange(func() {
			defer a.bump()
			v := onSig.Peek()
			a.autoplay = v
			a.updateSettings(func(s *settings.Settings) { s.Studio.Autoplay = v })
		})
	})
}
