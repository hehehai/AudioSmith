package main

import (
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

func polishName(preset string) string {
	switch preset {
	case services.MusicSoft:
		return i18n.T("Soft")
	case services.MusicStandard:
		return i18n.T("Standard")
	case services.MusicVocals:
		return i18n.T("Vocal boost")
	}
	return i18n.T("Original")
}

// Persistent modal mounted in shell.go. The dialog follows the selected
// take, not the editor: no prompt changes, synthesis, transcription or
// model downloads.
func (a *app) musicPolishView() {
	c := ui.Current()
	size := c.Size()
	open := ui.NewSignal(a.musicPolish != nil)
	// The first slider edit invalidates the pair without remounting the
	// dialog mid-drag (which would drop pointer capture).
	ready := ui.NewSignal(a.musicPolish != nil && a.musicPolish.preview != nil)
	ui.Watch(a.rev.Get, func(_, _ int) {
		d := a.musicPolish
		want := d != nil
		if open.Peek() != want {
			open.Set(want)
		}
		wantReady := d != nil && d.preview != nil
		if ready.Peek() != wantReady {
			ready.Set(wantReady)
		}
	})
	first := true
	ui.Watch(open.Get, func(v, _ bool) {
		if first {
			first = false
			return
		}
		if !v && a.musicPolish != nil {
			a.closeMusicPolish()
			a.bumpLater()
		}
	})
	modalDialog(open, func(panel ui.Element) {
		panel.Key("music-polish")
		ui.Dynamic(func() {
			_ = a.rev.Get()
			d := a.musicPolish
			if d == nil {
				return
			}
			t := curTheme(c)
			ui.Column().Style(s.Width(func() float32 { return min(px(t, 510), size.Get().Width-px(t, 80)) }), s.Gap(px(t, sp3))).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(px(t, sp2))).Children(func() {
					sectionHeading(i18n.T("Enhance sound"))
					truncText(scriptStart(d.source.Text)).Style(s.MinWidth(0), s.Grow(1), s.TextColor(tok(t).Text2))
					iconButton(icons.Close, i18n.T("Close")).Key("music-polish-close").OnClick(func() { open.Set(false) })
				})
				ui.ScrollView().Key("music-polish-scroll").Style(s.MaxHeight(func() float32 { return max(px(t, 130), size.Get().Height-px(t, 232)) }), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Gap(px(t, sp3)), s.Padding(0, px(t, 4))).Children(func() {
						a.polishSettings(d, ready)
						ui.Show(ready, func() {
							a.polishAudition(d)
							ui.Divider()
							a.polishFindings(d)
						})
						if meta := d.source.Music; meta != nil && !meta.Instrumental && strings.TrimSpace(meta.Lyrics) != "" {
							a.polishLyrics(d)
						}
						if d.source.Credit != "" {
							a.creditLine(&d.source)
						}
						if d.problem != "" {
							ui.Text(d.problem).Style(s.TextColor(s.Palette.Danger)).Selectable()
						}
					})
				})
				ui.Divider()
				a.polishActions(d, ready)
			})
		})
	})
}

func (a *app) polishSettings(d *musicPolishDialog, ready *ui.Signal[bool]) {
	t := curTheme(ui.Current())
	busy := d.cancel != nil
	ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
		presets := []string{services.MusicSoft, services.MusicStandard, services.MusicVocals}
		idx := 0
		for i, v := range presets {
			if v == d.opt.Preset {
				idx = i
			}
		}
		choice := ui.NewSignal(idx)
		segmentedTabs("music-tone", choice, polishName(presets[0]), polishName(presets[1]), polishName(presets[2])).Label(i18n.T("Enhance sound")).Disabled(busy).OnChange(func() {
			d.opt = services.MusicPreset(presets[choice.Peek()])
			a.previewPolish(d)
		})
		ui.Box().Style(s.Grow(1))
		linkButton(i18n.T("Fine-tune")).Key("music-fine").Disabled(busy).OnClick(func() { d.adjust = !d.adjust; a.bump() })
	})
	if d.adjust {
		for i, opt := range []struct {
			name  string
			value *int
		}{{i18n.T("Resonance control"), &d.opt.Resonance}, {i18n.T("De-essing"), &d.opt.DeEss}, {i18n.T("Treble softening"), &d.opt.Soften}} {
			ui.Row().Key(fmt.Sprintf("music-tone-%d", i)).Style(s.Align(s.Center), s.Gap(px(t, sp2))).Children(func() {
				caption(opt.name).Style(s.Width(px(t, 160)))
				v := ui.NewSignal(float64(*opt.value))
				ui.StepSlider(v, 0, 100, 1).Label(opt.name).Style(s.Grow(1)).Disabled(busy).OnChange(func() {
					*opt.value = int(math.Round(v.Peek()))
					if d.preview != nil {
						a.discardPolish(d)
						ready.Set(false)
					}
				})
				ui.Text(func() string { return fmt.Sprintf("%.0f%%", v.Get()) }).Style(s.Width(px(t, 42)), s.FontSize(px(t, fsCaption)))
			})
		}
		linkButton(i18n.T("Reset")).Disabled(busy).OnClick(func() { d.opt = services.MusicPreset(d.opt.Preset); a.previewPolish(d) })
	}
	if d.opt.Preset == services.MusicVocals {
		caption(i18n.T("Boosts the vocal range in the whole mix, without separating stems."))
	}
}

func (a *app) polishAudition(d *musicPolishDialog) {
	t := curTheme(ui.Current())
	p := d.preview
	ui.Row().Style(s.Gap(px(t, sp2)), s.Wrap(true), s.Align(s.Center)).Children(func() {
		for _, orig := range []bool{true, false} {
			label := "B · " + polishName(d.opt.Preset)
			stat := p.B
			if orig {
				label = "A · " + i18n.T("Original")
				stat = p.A
			}
			ic := icons.Play
			if a.pl.Playing(p.Path(orig)) {
				ic = icons.Pause
			}
			ui.Column().Style(s.Gap(px(t, 4)), s.Grow(1)).Children(func() {
				secondaryIconButton(ic, label).Label(label).OnClick(func() { a.auditionPolish(d, orig, nil) })
				caption(fmt.Sprintf("%.1f LUFS · %.1f dBTP", stat.Integrated, stat.TruePeak))
			})
		}
	})
	caption(i18n.T("Matched loudness. Switch while playing to compare at the same position."))
}

func (a *app) polishFindings(d *musicPolishDialog) {
	p := d.preview
	r := p.Scan
	sectionHeading(i18n.T("Original audio check"))
	caption(fmt.Sprintf("%s · %.1f LUFS · %.1f dBTP", i18n.T("%.1f s", r.Seconds), p.Original.Integrated, p.Original.TruePeak))
	finding := func(text string, at float64) {
		linkButton(text).Tooltip(i18n.T("Play from here")).OnClick(func() { a.auditionPolish(d, d.original, &at) })
	}
	if r.FullScale > 0 {
		finding(i18n.T("Possible clipping at %.2f s", r.FirstFullScale), r.FirstFullScale)
	}
	if r.QuietSeconds >= 1.5 {
		finding(i18n.T("Quiet for %.1f s at %.1f s", r.QuietSeconds, r.QuietAt), r.QuietAt)
	}
	if target := d.source.Duration; target > 0 {
		delta := r.Seconds - target
		if delta <= -max(2., target*.03) || r.TailSeconds >= 3 {
			caption(i18n.T("May end early: audio until %.1f s, target %.1f s.", r.Seconds-r.TailSeconds, target))
		} else if math.Abs(delta) >= 1 {
			caption(i18n.T("Length vs. target: %+.1f s", delta))
		}
	} else if r.TailSeconds >= 3 {
		caption(i18n.T("May end early: %.1f s of trailing silence.", r.TailSeconds))
	}
	if r.NarrowHz > 0 {
		finding(i18n.T("Narrow peak near %.0f Hz at %.2f s", r.NarrowHz, r.NarrowAt), r.NarrowAt)
		caption(i18n.T("This may be a voice or instrument harmonic. Listen before adjusting."))
	}
}

func (a *app) polishLyrics(d *musicPolishDialog) {
	ui.Divider()
	linkButton(i18n.T("Check lyrics locally")).Key("music-lyrics-check").Disabled(d.cancel != nil || a.musicRunning).OnClick(func() { a.checkMusicLyrics(d) })
	caption(i18n.T("Speech recognition can mishear singing. Compare by ear; this is not an accuracy score."))
	r := d.lyrics
	if r == nil {
		return
	}
	if len(r.Differences) == 0 {
		caption(i18n.T("No text differences found in the comparison."))
	}
	for _, diff := range r.Differences {
		from, to := diff.Written, diff.Heard
		if from == "" {
			from = "—"
		}
		if to == "" {
			to = "—"
		}
		caption(i18n.T("Line %d · written: %s · heard: %s", diff.Line, from, to)).Selectable()
	}
	if r.Truncated {
		caption(i18n.T("Only part of the comparison is shown."))
	}
}

func (a *app) polishActions(d *musicPolishDialog, ready *ui.Signal[bool]) {
	t := curTheme(ui.Current())
	ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
		if cancel := d.cancel; cancel != nil {
			caption(d.status).Style(s.Grow(1))
			uiButton(i18n.T("Cancel")).OnClick(cancel)
			return
		}
		if m := d.source.Music; m != nil && m.Polish != nil && a.findTake(m.Polish.SourceID) != nil {
			linkButton(i18n.T("Back to original")).OnClick(func() { a.closeMusicPolish(); a.musicLastID = m.Polish.SourceID; a.bump() })
		}
		ui.Box().Style(s.Grow(1))
		ui.Show(ready, func() {
			uiButton(i18n.T("Save and export")).Key("music-polish-export").OnClick(func() { a.savePolish(d, true) })
			primaryButton(i18n.T("Save a copy")).Key("music-polish-save").OnClick(func() { a.savePolish(d, false) })
		}, func() { primaryButton(i18n.T("Preview")).Key("music-preview").OnClick(func() { a.previewPolish(d) }) })
	})
}
