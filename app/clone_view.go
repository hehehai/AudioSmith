package main

import (
	"slices"
	"strings"
	"time"
	"unicode"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/gallery"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// clonePage is Quick clone (/voices/new/clone): a guided page with a
// step indicator (clone_steps.go) — 添加录音, 检查, 命名保存, then 完成
// with the hand-offs.
func (a *app) clonePage() {
	c := ui.Current()
	t := c.Theme()
	s := &a.clone
	title := i18n.T("Quick clone")
	if v := a.findVoice(s.replaceFor); v != nil {
		title = i18n.T("Replace the reference of “%s”", v.Name)
	}
	pageHeaderBar(pageHead{title: title, parent: i18n.T("New voice"), up: "/voices/new", tools: func(bool) {
		if s.step != cloneDone {
			ghostButton(i18n.T("Cancel")).Key("clone-cancel").Label(i18n.T("Cancel")).OnClick(func() {
				defer a.bump()
				a.micCancel(&s.mic)
				a.navigate("/voices/new")
			})
		}
	}})
	if s.busy != "" || s.mic.phase != "" {
		afterShown(100*time.Millisecond, a.bump) // the timer, the level
	}
	s.syncStep()
	page := ui.ScrollView().Key("clone-scroll").Style(mygostyle.Grow(1), mygostyle.MinHeight(0)).OnFileDrop(func(files []string) {
		if len(files) > 0 && s.step != cloneDone {
			a.cloneDropped(files)
			a.bump()
		}
	})
	page.Children(func() {
		ui.Column().Style(mygostyle.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), mygostyle.Gap(px(t, sp4))).Children(func() {
			a.cloneStepper()
			switch s.step {
			case cloneAdd:
				a.cloneSources()
			case cloneCheck:
				a.cloneClip()
				a.cloneTranscript()
				a.cloneCheckFoot()
			case cloneName:
				a.cloneSaveForm()
			default:
				a.cloneDoneView()
			}
		})
	})
}

// cloneSources are the two ways in: a file, or the microphone.
func (a *app) cloneSources() {
	c := ui.Current()
	t := curTheme(c)
	s := &a.clone
	k := tok(t)
	caption(i18n.T("10 seconds or more of clear speech, 30 seconds is best: one speaker, no music, little room echo. The best part is kept."))
	if s.busy != "" {
		ui.Row().Style(mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Spinner()
			ui.Text(s.busy)
		})
		return
	}
	ui.Row().Style(mygostyle.Wrap(true), mygostyle.Gap(px(t, sp4)), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		// Upload zone.
		zone := dropZone(t, ui.ButtonBase().Key("clone-upload").Style(mygostyle.Grow(1), mygostyle.Basis(px(t, 260)), mygostyle.MinHeight(px(t, 180)), mygostyle.Padding(px(t, sp4)), mygostyle.Radius(px(t, radiusCard))).Label(i18n.T("Choose a file")), a.cloneDropped)
		zone.Style(mygostyle.Hover(mygostyle.Background(k.Subtle)))
		zone.OnClick(func() {
			defer a.bump()
			a.chooseCloneFile()
		})
		zone.Children(func() {
			ui.Column().Style(mygostyle.Grow(1), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(px(t, sp2))).Children(func() {
				ui.Icon(icons.UploadMinimalistic.Linear).Style(mygostyle.Width(px(t, 32)), mygostyle.Height(px(t, 32)), mygostyle.TextColor(k.Text3))
				ui.Text(i18n.T("Drop a clip here, or click to choose")).Style(mygostyle.FontWeight(600), mygostyle.TextAlign(mygostyle.Center))
				caption(i18n.T("WAV, MP3, M4A, FLAC, OGG, AAC — or a video")).Style(mygostyle.TextAlign(mygostyle.Center))
			})
		})
		// Record zone.
		ui.Column().Key("clone-record").Style(mygostyle.Grow(1), mygostyle.Basis(px(t, 260)), mygostyle.MinHeight(px(t, 180)), mygostyle.Padding(px(t, sp4)), mygostyle.Gap(px(t, sp2)), mygostyle.Radius(px(t, radiusCard)), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.Line), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
			a.micControls(&s.mic, func(path string) { a.cloneLoad(path, i18n.T("Recording"), true) })
		})
	})
	a.recordingTips()
	if s.err != "" {
		ui.Text(s.err).Style(mygostyle.TextColor(mygostyle.Palette.Danger), mygostyle.FontSize(px(t, fsCaption))).Selectable()
	}
}

// micControls are a recorder's button, timer, level and device pickers.
func (a *app) micControls(m *micState, done func(path string)) {
	c := ui.Current()
	t := curTheme(c)
	a.micEnded(m)
	switch m.phase {
	case "recording":
		secs := time.Since(m.started).Seconds()
		recordButton(i18n.T("Stop recording")).OnClick(func() {
			defer a.bump()
			a.micStop(m)
		})
		ui.Text(i18n.T("%.1f s", secs)).Style(mygostyle.FontSize(px(t, fsTitle)), mygostyle.FontWeight(600))
		ui.Meter(float64(levelFraction(m.level)), 0, 1, nil).Style(mygostyle.Width(px(t, 160))).Label(i18n.T("Input level"))
		if inputDetected(m.level) {
			statusMark(icons.CheckCircle, mygostyle.Palette.Success, i18n.T("Input detected"))
		} else {
			caption(i18n.T("No input detected"))
		}
	case "starting", "stopping":
		ui.Spinner()
		label := i18n.T("Starting…")
		if m.phase == "stopping" {
			label = i18n.T("Finishing…")
		}
		caption(label)
	default:
		recordButton(i18n.T("Record")).OnClick(func() {
			defer a.bump()
			a.micStart(m, done)
		})
		caption(i18n.T("Your microphone is never played back.")).Style(mygostyle.TextAlign(mygostyle.Center))
	}
	busy := m.phase != ""
	ui.Row().Style(mygostyle.Wrap(true), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center)).Children(func() {
		labels, ids := []string{i18n.T("System default")}, []string{""}
		for _, d := range a.clone.devices {
			labels, ids = append(labels, d.Name), append(ids, d.ID)
		}
		dev := labels[max(slices.Index(ids, m.device), 0)]
		ui.Select(usePtr(a, &dev), labels).Key("mic-device").Label(i18n.T("Input device")).Disabled(busy).Style(mygostyle.MaxWidth(px(t, 220))).OnChange(func() {
			a.pullPtr(&dev)
			defer a.bump()
			if i := slices.Index(labels, dev); i >= 0 {
				m.device = ids[i]
			}
		})
		ch := a.micChannels(m.channels) // mic_aec.go: one channel with echo cancellation
		seg := ui.Segmented(usePtr(a, &ch), i18n.T("Auto"), i18n.T("Mono"), i18n.T("Stereo")).Key("mic-channels").Label(i18n.T("Channels")).Disabled(busy || a.echoOn())
		if a.echoOn() {
			seg.Tooltip(channelsHint())
		}
		seg.OnChange(func() {
			m.channels = ch
		})
		a.echoControl("mic-aec", busy) // mic_aec.go: shared by every recording
	})
	if m.err != "" {
		ui.Text(m.err).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.TextColor(mygostyle.Palette.Danger), mygostyle.TextAlign(mygostyle.Center))
	} else if a.clone.devicesErr != "" && m.phase == "" {
		caption(a.clone.devicesErr).Style(mygostyle.TextAlign(mygostyle.Center))
	}
}

// cloneClip is the loaded clip: waveform, trimmer, length advice, its
// quality and cleaning.
func (a *app) cloneClip() {
	c := ui.Current()
	t := curTheme(c)
	s := &a.clone
	card().Children(func() {
		ui.Row().Style(mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Text(s.srcName).Style(mygostyle.FontWeight(600), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"), mygostyle.Grow(1), mygostyle.MinWidth(0)).Tooltip(s.srcName)
			caption(i18n.T("%.1f s", s.seconds)).Style(mygostyle.SingleLine(true))
			ghostButton(i18n.T("Change clip")).OnClick(func() {
				defer a.bump()
				a.pl.Stop()
				s.gen++
				a.dropCloneWork(s.work, s.original)
				s.work, s.original, s.peaks, s.err, s.busy = "", "", nil, "", ""
			})
		})
		a.trimWave(s)
		ui.RangeSlider(usePtr(a, &s.selLo), usePtr(a, &s.selHi), 0, s.seconds, 0.1).Key("clone-trim").Label(i18n.T("Part kept"))
		ui.Row().Style(mygostyle.Gap(px(t, sp1)), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
			label, ic := i18n.T("Play the part kept"), icons.Play
			if a.pl.Playing("clone-sel") {
				label, ic = i18n.T("Stop"), icons.Pause
			}
			iconButton(ic, label).OnClick(func() {
				defer a.bump()
				if a.pl.Playing("clone-sel") {
					a.pl.Stop()
				} else {
					a.cloneSelection(func(path string, _ float64, err error) {
						if err == nil {
							a.pl.Toggle("clone-sel", path)
						}
					})
				}
			})
			ui.Text(i18n.T("%.1f–%.1f s · %.1f s kept", s.selLo, s.selHi, s.sel().Len())).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.SingleLine(true), mygostyle.Grow(1))
			ghostButton(i18n.T("Best part")).Tooltip(i18n.T("Keep the best 10–14 seconds of speech")).OnClick(func() {
				defer a.bump()
				w := refWindow(s.speech, s.seconds)
				s.selLo, s.selHi = w.Start, w.End
			})
			ghostButton(i18n.T("Keep all")).OnClick(func() {
				defer a.bump()
				s.selLo, s.selHi = 0, s.seconds
			})
		})
		note, tone := refAdvice(s.sel().Len(), s.transcript != "")
		switch tone {
		case "warning":
			statusMark(icons.DangerTriangle, mygostyle.Palette.Warning, note).Tooltip(note)
		case "danger":
			statusMark(icons.DangerCircle, mygostyle.Palette.Danger, note).Tooltip(note)
		default:
			caption(note)
		}
		a.cloneCleanup() // clone_check.go: quality, cleaning, Undo
	})
}

// trimWave draws the clip's waveform with the part kept highlighted; a
// click plays from there.
func (a *app) trimWave(s *cloneState) {
	c := ui.Current()
	t := curTheme(c)
	w := ui.ButtonBase().Key("clone-wave").Style(mygostyle.Height(px(t, 72))).Label(i18n.T("Waveform")).Tooltip(i18n.T("Click to listen from here"))
	w.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && s.work != "" {
			if a.pl.Current() != "clone" {
				a.pl.Toggle("clone", s.work)
			}
			a.pl.Seek("clone", ev.X/max(w.Bounds().W, 1))
			a.bump()
		}
	})
	peaks, total, lo, hi := s.peaks, s.seconds, s.selLo, s.selHi
	accent, muted := mygostyle.Palette.Accent, mygostyle.Palette.TextMuted.Alpha(0.45)
	pl := &a.pl
	w.Draw(func(p *ui.Painter, r ui.Rect) {
		if total <= 0 {
			return
		}
		x0, x1 := r.X+r.W*float32(lo/total), r.X+r.W*float32(hi/total)
		p.Fill(ui.Rect{X: x0, Y: r.Y, W: max(x1-x0, 1), H: r.H}, accent.Alpha(0.12), 4)
		n := len(peaks)
		if n == 0 {
			p.Line(r.X, r.Y+r.H/2, r.X+r.W, r.Y+r.H/2, 1, muted)
			return
		}
		step := r.W / float32(n)
		bar := max(step*0.6, 1)
		for i, v := range peaks {
			h := max(v*r.H, 2)
			x := r.X + float32(i)*step
			color := muted
			if x >= x0 && x <= x1 {
				color = accent
			}
			p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: bar, H: h}, color, bar/2)
		}
		if prog := pl.Progress("clone"); pl.Playing("clone") {
			x := r.X + r.W*prog
			p.Line(x, r.Y, x, r.Y+r.H, 1.5, accent)
			p.AnimationFrame()
		}
	})
}

// cloneTranscript is the transcript and the transcription's state.
func (a *app) cloneTranscript() {
	c := ui.Current()
	t := curTheme(c)
	s := &a.clone
	ui.Field(i18n.T("Transcript"), func() {
		ui.TextArea(usePtr(a, &s.transcript)).Lines(2, 6).
			Placeholder(i18n.T("(Optional) What the clip says. Leave it empty to let the engine listen.")).Key("clone-transcript").
			Label(i18n.T("Transcript"))
	})
	ui.Row().Key("clone-asr").Style(mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		switch s.asr {
		case "running":
			ui.Spinner()
			caption(i18n.T("Transcribing…"))
		case "noasr":
			ui.Text(i18n.T("No speech-to-text model is installed: transcribing needs one.")).Style(mygostyle.FontSize(px(t, fsCaption)), mygostyle.TextColor(mygostyle.Palette.Warning), mygostyle.Grow(1), mygostyle.Basis(px(t, 200)))
			ghostButton(i18n.T("Models")).OnClick(func() {
				defer a.bump()
				a.navigate("/models")
			})
			ghostIconButton(icons.Restart, i18n.T("Retry transcription")).Label(i18n.T("Retry transcription")).OnClick(func() {
				defer a.bump()
				a.cloneTranscribe()
			})
		case "failed":
			statusMark(icons.DangerCircle, mygostyle.Palette.Danger, i18n.T("Transcription failed")).Style(mygostyle.Grow(1)).Tooltip(s.asrErr)
			ghostIconButton(icons.Restart, i18n.T("Retry transcription")).Label(i18n.T("Retry transcription")).OnClick(func() {
				defer a.bump()
				a.cloneTranscribe()
			})
		default:
			ghostIconButton(icons.Subtitles, i18n.T("Transcribe the part kept")).Label(i18n.T("Transcribe the part kept")).OnClick(func() {
				defer a.bump()
				a.cloneTranscribe()
			})
		}
	})
}

// cloneAdvanced is the optional style hint and language (detected
// otherwise), folded.
func (a *app) cloneAdvanced() {
	s := &a.clone
	var changes []string
	if strings.TrimSpace(s.style) != "" {
		changes = append(changes, i18n.T("Style"))
	}
	if strings.TrimSpace(s.language) != "" {
		changes = append(changes, i18n.T("Language"))
	}
	a.advancedSection("clone", changes, false, func() { s.style, s.language = "", "" }, func() {
		a.styleField("clone-style", &s.style)
		ui.Field(i18n.T("Language"), func() {
			ui.Autocomplete(usePtr(a, &s.language), voiceLanguages()).Placeholder(i18n.T("Auto")).Key("clone-language").Label(i18n.T("Language"))
		})
	})
}

// styleField is a style hint input, with the presets' hints in a menu.
func (a *app) styleField(key string, style *string) {
	c := ui.Current()
	t := curTheme(c)
	ui.Field(i18n.T("Style"), func() {
		ui.Row().Style(mygostyle.Gap(px(t, 6)), mygostyle.Align(mygostyle.Center)).Children(func() {
			styleSig := localPtr(style)
			ui.TextInput(styleSig).Placeholder(i18n.T("e.g. whisper, or calm and slow")).Key(key).Label(i18n.T("Style")).Style(mygostyle.Grow(1))
			loc := i18n.Locale()
			dropButton(icons.Tuning2, i18n.T("Presets")).Style(mygostyle.NoShrink(true)).Menu(func(m *ui.Menu) {
				for _, p := range gallery.Presets() {
					hint := p.StyleHint.In(loc)
					if hint != "" {
						m.Item(p.Name.In(loc) + " — " + hint).Checked(*style == hint).OnClick(func() {
							defer a.bump()
							*style = hint
							styleSig.Set(hint)
						})
					}
				}
			}).Label(i18n.T("Style presets"))
		})
	})
}

// cloneSaveForm is step 3: the name and portrait, the advanced options,
// and what to do with the clip (save it; use it once; or replace a
// voice's reference).
func (a *app) cloneSaveForm() {
	c := ui.Current()
	t := curTheme(c)
	s := &a.clone
	problem := a.cloneProblem()
	back := func() {
		ghostButton("‹ " + i18n.T("Back")).OnClick(func() {
			defer a.bump()
			s.step = cloneCheck
		})
	}
	if s.replaceFor != "" {
		banner(icons.InfoCircle, tok(t).Text2, i18n.T("Saving replaces this voice's reference. Its lock and its ownership verification are cleared, because the new clip may be another speaker."), nil)
		a.cloneAdvanced()
		ui.Row().Style(mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center)).Children(func() {
			back()
			ui.Spacer()
			if problem != "" {
				caption(problem).Style(mygostyle.Shrink(1), mygostyle.MinWidth(0))
			}
			primaryButton(i18n.T("Replace reference")).Disabled(problem != "" || s.saving).OnClick(func() {
				defer a.bump()
				a.cloneSave()
			})
		})
		return
	}
	ui.Row().Style(mygostyle.Gap(px(t, sp4)), mygostyle.Align(mygostyle.Center)).Children(func() {
		a.portraitPicker("clone-portrait", s.name, 64, s.portraitBmp, a.clonePortrait, func() { s.portrait, s.portraitBmp = nil, nil })
		ui.Field(i18n.T("Profile name"), func() {
			ui.TextInput(usePtr(a, &s.name)).Placeholder(i18n.T("e.g. My narrator voice")).Key("clone-name").Label(i18n.T("Profile name")).AutoFocus()
		}).Style(mygostyle.Grow(1))
	})
	a.cloneAdvanced()
	ui.Row().Style(mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center), mygostyle.Wrap(true)).Children(func() {
		back()
		ui.Spacer()
		if problem != "" {
			caption(problem).Style(mygostyle.Shrink(1), mygostyle.MinWidth(0))
		}
		ui.Button(i18n.T("Use without saving")).Key("clone-once").Disabled(problem != "").
			Tooltip(i18n.T("Use the clip in the Studio once, without adding it to your voices")).OnClick(func() {
			defer a.bump()
			a.cloneUseOnce()
		})
		primaryButton(i18n.T("Save voice")).Disabled(problem != "" || s.saving || strings.TrimSpace(s.name) == "").OnClick(func() {
			defer a.bump()
			a.cloneSave()
		})
	})
}

// portraitPicker is an avatar d DIPs wide that takes a dropped or chosen
// image, with Remove when there is one. Without an image the clone flow
// (d ≥ 56) shows a grey initial; a voice's detail (smaller) the coloured
// initial its row has.
func (a *app) portraitPicker(key, name string, d float32, bmp *ui.Bitmap, use func(path string), remove func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.Column().Key(key).Style(mygostyle.Gap(px(t, 4)), mygostyle.Align(mygostyle.Center)).Children(func() {
		over := ui.NewSignal(false)
		b := ui.ButtonBase().Key(key+"-pick").Style(
			mygostyle.Radius(px(t, d/2)),
			mygostyle.Dynamic(func() mygostyle.Attr {
				if over.Get() {
					return mygostyle.Of(mygostyle.BorderWidth(2), mygostyle.BorderColor(tok(t).Accent))
				}
				return mygostyle.Attr{}
			}),
		).Label(i18n.T("Choose a portrait")).
			Tooltip(i18n.T("Click or drop an image: PNG, JPG or WebP up to 5 MB")).
			OnFileDragOver(func(in bool) { over.Set(in) }).
			OnFileDrop(func(files []string) {
				over.Set(false)
				if len(files) > 0 {
					use(files[0])
					a.bump()
				}
			})
		b.OnClick(func() {
			defer a.bump()
			a.choosePortrait(use)
		})
		if name == "" {
			name = "?"
		}
		b.Children(func() {
			switch {
			case bmp != nil:
				ui.Image(bmp).Fit(ui.Cover).Style(mygostyle.Width(px(t, d)), mygostyle.Height(px(t, d)), mygostyle.Radius(px(t, d/2)))
			case d < 56:
				ui.Avatar(name, nil).Style(mygostyle.Width(px(t, d)), mygostyle.Height(px(t, d)), mygostyle.Radius(px(t, d/2)), mygostyle.NoShrink(true))
			default:
				ui.Column().Style(mygostyle.Width(px(t, d)), mygostyle.Height(px(t, d)), mygostyle.Radius(px(t, d/2)), mygostyle.Background(tok(t).Hover), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
					ui.Text(initials(name)).Style(mygostyle.FontSize(px(t, fsTitle)), mygostyle.FontWeight(600), mygostyle.TextColor(tok(t).Text2))
				})
			}
		})
		if bmp != nil {
			ghostButton(i18n.T("Remove")).Style(mygostyle.FontSize(px(t, fsMicro))).Tooltip(i18n.T("Remove photo")).OnClick(remove)
		}
	})
}

// initials are up to two letters of a name, for a portrait placeholder.
func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		r := []rune(w)
		if len(r) == 0 {
			continue
		}
		out = append(out, unicode.ToUpper(r[0]))
		if len(out) == 2 || r[0] > 0x2E80 { // one CJK character is enough
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}
