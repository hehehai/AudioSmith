package main

// The Dub page's Source and Transcribe step panels; split from
// dub_view.go.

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
)

// dubPanelTitle is a panel's title.
func dubPanelTitle(title string) {
	sectionHeading(title)
}

// dubSourcePanel: the source, its language and speakers.
func (a *app) dubSourcePanel() {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	locked := a.dubBusy()
	dubPanelTitle(i18n.T("Source"))
	if p.Source.Path == "" && p.Source.URL == "" {
		zone := ui.Column().Key("src-drop").Style(style.Padding(px(t, sp4)), style.Gap(px(t, sp2)), style.Align(style.Center), style.Radius(px(t, radiusCard)), style.BorderWidth(1), style.BorderColor(tok(t).Line))
		zone.OnFileDrop(func(files []string) {
			if len(files) > 0 {
				a.dubDropped(files)
				a.bump()
			}
		})
		zone.Children(func() {
			caption(i18n.T("Drop a video or audio file here")).Style(style.TextAlign(style.Center))
			ui.Button(i18n.T("Choose file")).Key("src-choose").OnClick(func() {
				defer a.bump()
				a.chooseDubSource()
			})
		})
	} else if !a.dubCardAbove {
		fillCard().Style(style.Gap(px(t, 4)), style.Padding(px(t, sp3))).Children(func() {
			name := p.Source.Name
			if name == "" {
				name = p.Source.URL
			}
			ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
				ic := icons.Soundwave
				if p.Source.HasVideo || p.Media.Audio == "" && p.Source.Meta != nil && p.Source.Meta.HasVideo() {
					ic = dubIcon
				}
				iconMark(ic, tok(t).Text2, "")
				ui.Text(name).Style(style.FontWeight(600), style.MaxLines(2), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0)).Tooltip(name)
				a.dubRemoveSourceButton(locked)
			})
			var meta []string
			if p.Source.Kind == dub.SourceURL {
				meta = append(meta, p.Source.URL)
			}
			if p.Source.Duration > 0 {
				meta = append(meta, tlClock(p.Source.Duration))
			}
			if v := p.Source.Video; v != nil {
				meta = append(meta, fmt.Sprintf("%d×%d %s", v.Width, v.Height, strings.ToUpper(v.Codec)))
			} else if p.Source.Path != "" && !p.Source.HasVideo && p.Media.Audio != "" {
				meta = append(meta, i18n.T("Audio only"))
			}
			if p.Source.Size > 0 {
				meta = append(meta, fmt.Sprintf("%.1f MB", float64(p.Source.Size)/1e6))
			}
			caption(strings.Join(meta, " · ")).Style(style.MaxLines(2), style.Ellipsis("…"))
			if p.Source.Kind == dub.SourceURL && p.Source.WantCaptions {
				caption(i18n.T("The video's captions are used when it has them.")).Style(style.TextColor(tok(t).Text3))
			}
		})
	}
	// The spoken language.
	ui.Field(i18n.T("Spoken language"), func() {
		names := []string{i18n.T("Auto-detect")}
		ids := []string{""}
		for _, l := range dubTargetLangs {
			names = append(names, dubLangName(l))
			ids = append(ids, l)
		}
		if p.SourceLang != "" && !slices.Contains(ids, p.SourceLang) {
			names, ids = append(names, dubLangName(p.SourceLang)), append(ids, p.SourceLang)
		}
		cur := names[max(slices.Index(ids, p.SourceLang), 0)]
		ui.Select(usePtr(a, &cur), names).Key("src-lang").Label(i18n.T("Spoken language")).Disabled(locked).OnChange(func() {
			a.pullPtr(&cur)
			defer a.bump()
			l := ids[slices.Index(names, cur)]
			a.dubSet(func(p *dub.Project) {
				p.SourceLang = l
				if len(p.Segments) == 0 {
					p.AutoRetarget() // the transcript does it otherwise
				}
			})
			if !slices.Contains(a.dub.Languages(), a.dubLang) {
				a.dubLang = a.dub.Primary()
			}
		})
	})
	if p.Detected != "" && p.SourceLang == "" {
		caption(i18n.T("Detected: %s", dubLangName(p.Detected)))
	}
	if note := dubRetargetNote(p); note != "" {
		caption(note)
	}
	if len(p.Segments) == 0 {
		a.dubSpeakersHint("src-speakers-model")
	}
	a.dubAdvanced(dubStepSource, locked, func() {
		info := i18n.T("How many people speak? Leave it on Auto to detect them; the speaker model tells up to 4 apart.")
		if ready, _ := a.modelOnDisk(dubSpeakersEntry()); ready {
			info = i18n.T("How many people speak? Leave it on Auto to detect them; 1 skips telling speakers apart.")
		}
		fieldInfo(i18n.T("Speakers"), info, func() {
			names := []string{i18n.T("Auto-detect")}
			for i := 1; i <= dub.MaxSpeakers; i++ {
				names = append(names, strconv.Itoa(i))
			}
			cur := names[min(max(p.Speakers, 0), dub.MaxSpeakers)]
			ui.Select(usePtr(a, &cur), names).Key("src-speakers").Label(i18n.T("Speakers")).Disabled(locked).OnChange(func() {
				a.pullPtr(&cur)
				defer a.bump()
				n := slices.Index(names, cur)
				a.dubSet(func(p *dub.Project) { p.Speakers = n })
			})
		})
		dubSwitch("src-review", i18n.T("Review after each step"), i18n.T("Stops after the transcript and after the translation, so they can be checked first."), p.Settings.Review, false, func(v bool) {
			a.dubSettings(func(s *dub.Settings) { s.Review = v })
			a.bump()
		})
		ghostIconButton(icons.Import, i18n.T("Import subtitles (SRT/VTT)")).Label(i18n.T("Import subtitles (SRT/VTT)")).Disabled(locked || p.Source.Path == "" && p.Source.URL == "").
			Tooltip(i18n.T("Use a subtitle file as the transcript instead of recognising speech")).OnClick(func() {
			defer a.bump()
			a.dubImportSubtitles()
		})
	})
}

// dubRemoveSourceButton is the source's 🗑 (it asks first when there is
// a transcript to lose).
func (a *app) dubRemoveSourceButton(locked bool) {
	iconButton(icons.TrashBinMinimalistic, i18n.T("Remove source")).Disabled(locked).OnClick(func() {
		defer a.bump()
		if len(a.dub.Segments) > 0 {
			a.dubConfirm, a.dubConfirmOpen = "remove", true
		} else {
			a.dubRemoveSource()
		}
	})
}

// dubTranscribePanel: the preparation stages, speakers and their names.
func (a *app) dubTranscribePanel() {
	c := ui.Current()
	t := curTheme(c)
	p := a.dub
	dubPanelTitle(i18n.T("Transcribe"))
	for _, st := range []dub.Stage{dub.StageIngest, dub.StageSeparate, dub.StageTranscribe, dub.StageReferences} {
		s := p.Stage(st, "")
		ui.Row().Key("stage-"+string(st)).Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				switch s.Status {
				case dub.StatusDone:
					iconMark(icons.CheckCircle, style.Palette.Success, "")
				case dub.StatusSkipped:
					iconMark(icons.DangerTriangle, style.Palette.Warning, "")
				case dub.StatusFailed:
					iconMark(icons.DangerCircle, style.Palette.Danger, "")
				case dub.StatusRunning:
					ui.Spinner().Style(style.Width(px(t, 12)), style.Height(px(t, 12)))
				default:
					statusDot(tok(t).G[5])
				}
			})
			ui.Text(dubStageTitle(st)).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0))
		})
		if s.Status == dub.StatusFailed && s.Message != "" {
			caption(s.Message).Style(style.TextColor(style.Palette.Danger), style.Padding(0, 0, 0, px(t, 22)))
		}
	}
	a.dubSpeakersHint("tr-speakers-model")
	a.dubRetranscribeHint("tr-speakers-again")
	if len(p.Segments) > 0 {
		sectionTitle(i18n.T("Speakers"))
		for _, sp := range p.SpeakerLabels() {
			name := p.SpeakerName(sp)
			n := 0
			for _, s := range p.Segments {
				if s.Speaker == sp {
					n++
				}
			}
			ui.Row().Key("spk-"+sp).Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
				ui.Text(sp).Style(style.FontSize(px(t, fsMicro)), style.TextColor(tok(t).Text3), style.Width(px(t, 22)), style.NoShrink(true))
				in := ui.TextInput(usePtr(a, &name)).Key("name").Label(i18n.T("Name of %s", sp)).Style(style.Grow(1), style.MinWidth(0))
				in.OnChange(func() {
					a.dubRenameSpeaker(sp, name)
				})
				tagChip(i18n.N(n, "%d line", "%d lines", n))
			})
		}
	}
}

// dubStageTitle names a stage in the Transcribe panel.
func dubStageTitle(s dub.Stage) string {
	switch s {
	case dub.StageIngest:
		return i18n.T("Read the source")
	case dub.StageSeparate:
		return i18n.T("Separate voices and background")
	case dub.StageTranscribe:
		return i18n.T("Recognise speech and speakers")
	case dub.StageReferences:
		return i18n.T("Pick each speaker's voice sample")
	}
	return string(s)
}
