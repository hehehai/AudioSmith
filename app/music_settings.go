package main

// Settings → Models & network: ACE-Music-V1-Flash local HTTP connector card
// (mirrors voicevox_view.go's charactersSettings card).

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/settings"
)

const aceMusicProbeGap = 10 * time.Second

// probeACEMusic checks whether the configured local ACE-Music-V1-Flash HTTP
// server is reachable. When force is false it throttles repeated probes.
func (a *app) probeACEMusic(force bool) {
	if a.aceMusicProbing || a.lib == nil || a.lib.svc.Music == nil {
		return
	}
	if !force && !a.aceMusicProbed.IsZero() && time.Since(a.aceMusicProbed) < aceMusicProbeGap {
		return
	}
	// In headless tests (win == nil) skip automatic unrequested network probes
	// unless explicitly triggered via the Test/Refresh button.
	if a.win == nil && !force {
		return
	}
	a.aceMusicProbing = true
	svc := a.lib.svc.Music
	a.background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		st := svc.ACEMusicStatus(ctx)
		cancel()
		a.post(func() {
			a.aceMusicProbing = false
			a.aceMusicProbed = time.Now()
			a.aceMusicStatus = st
		})
	})
}

// aceMusicSettings renders the ACE-Music-V1-Flash local service connector card
// inside Settings → Models & network.
func (a *app) aceMusicSettings() {
	c := ui.Current()
	e := aceMusicEntry()
	if e.ID == "" {
		return
	}
	a.probeACEMusic(false)
	t := c.Theme()
	k := tok(t)
	st := a.aceMusicStatus
	card().Key("acemusic-connector-card").Style(style.Padding(px(t, sp3), px(t, sp4)), style.Gap(px(t, sp2))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			ui.Text(e.DisplayName()).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0))
			modelTags(e, 2)
		})
		caption(i18n.T("AudioSmith connects to a local ACE-Music-V1-Flash HTTP service on this machine; it bundles none of its weights. Requires accepting the ACE Music Community License."))
		ui.Row().Key("acemusic-row").Style(style.Wrap(true), style.GapX(px(t, sp3)), style.GapY(px(t, 4)), style.Align(style.Center)).Children(func() {
			stateText, col := i18n.T("Not running"), k.Text3
			if st.Reachable {
				if st.Ready {
					stateText, col = i18n.T("Running"), style.Palette.Success
				} else {
					stateText, col = i18n.T("Connected (loading)"), style.Palette.Warning
				}
			}
			ui.Text(stateText).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.Grow(1), style.MinWidth(px(t, 110)))
			in := ui.TextInput(usePtr(a, &a.aceMusicURLDraft)).
				Placeholder(music.DefaultACEMusicURL).
				Key("acemusic-url").
				Label(i18n.T("ACE Music address")).
				Style(style.Width(px(t, 220)))
			in.OnChange(func() {
				v := strings.TrimSpace(a.aceMusicURLDraft)
				a.updateSettings(func(s *settings.Settings) {
					s.Music.ACEMusicURL = v
				})
			})
			ui.Button(i18n.T("Test")).Key("acemusic-test").Disabled(a.aceMusicProbing).OnClick(func() {
				defer a.bump()
				a.probeACEMusic(true)
			})
			if e.Licence.AttributionURL != "" {
				linkText := e.Licence.AttributionText
				if linkText == "" {
					linkText = "ACE Music"
				}
				ui.Link(linkText, e.Licence.AttributionURL).Key("acemusic-site").Style(style.FontSize(px(t, fsCaption)))
			}
		})
	})
}
