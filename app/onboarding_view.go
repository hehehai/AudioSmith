package main

// The first-run wizard's view: the steps, header, footer, and the pages
// this Mac, models, privacy and dictation; split from onboarding.go.

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// onboarding is the wizard, over the window: step breadcrumbs with a thin
// ink progress line, a big title, one column, Back at the bottom left and
// Continue at the bottom right.
func (a *app) onboarding() {
	c := ui.Current()
	winSize := c.Size()
	ui.Effect(func() {
		_ = a.rev.Get()
		a.maybeFirstSound()
	})
	openSig := readPtr(a, &a.obOpen)
	first := true
	ui.Watch(openSig.Get, func(v, _ bool) {
		if first {
			first = false
			return
		}
		if a.syncing {
			return
		}
		if !v && a.obOpen {
			a.skipOnboarding()
			a.bumpLater()
		}
	})
	modalDialogBase(openSig, func(backdrop, panel ui.Element) {
		panel.Key("onboarding").Style(
			style.Dynamic(func() style.Attr {
				t := c.Theme()
				k := tok(t)
				sz := winSize.Get()
				return style.Of(
					style.Width(min(px(t, 720), sz.Width-px(t, sp6))),
					style.Height(min(px(t, 600), sz.Height-px(t, sp6))),
					style.Radius(px(t, radiusDialog)),
					style.Background(k.Bg),
					style.BorderWidth(1),
					style.BorderColor(k.Line),
					style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 40, Spread: 0, Color: style.RGBA(0, 0, 0, 0.3)}),
				)
			}),
			modalMotion(),
		).Label(i18n.T("Set up AudioSmith"))
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Dynamic(func() {
				_ = a.rev.Get()
				a.obHeader()
			})
			scrollView(a, "ob-body").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Dynamic(func() {
					_ = a.rev.Get()
					t := c.Theme()
					ui.Column().Style(style.Padding(px(t, sp2), px(t, sp8), px(t, sp5)), style.Gap(px(t, sp3))).Children(func() {
						a.obTitle()
						switch a.obStep {
						case 0:
							a.obSystem()
						case 1:
							a.obModels()
						case 2:
							a.obPrivacy()
						default:
							a.obDictation()
						}
					})
				})
			})
			ui.Box().Style(style.Height(1), style.Dynamic(func() style.Attr { return style.Background(tok(c.Theme()).Line) }))
			ui.Dynamic(func() {
				_ = a.rev.Get()
				a.obFooter()
			})
		})
	})
}

// obSteps are the steps' titles.
func obSteps() []string {
	return []string{i18n.T("This Mac"), i18n.T("Models"), i18n.T("Privacy"), i18n.T("Dictation")}
}

// obHeader is the steps as breadcrumbs (done ones with a check), the
// language, and the progress line under them.
func (a *app) obHeader() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	steps := obSteps()
	ui.Row().Style(style.Padding(px(t, sp3), px(t, sp5), px(t, sp3), px(t, sp8)), style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center), style.Grow(1), style.MinWidth(0), style.Wrap(true)).Children(func() {
			for i, s := range steps {
				if i > 0 {
					ui.Icon(icons.AltArrowRight.Linear).Style(style.Width(px(t, 12)), style.Height(px(t, 12)), style.TextColor(k.Text3))
				}
				ui.Row().Key("ob-step-"+itoa(i)).Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
					col := k.Text3
					switch {
					case i == a.obStep:
						col = k.Text
					case i < a.obStep:
						col = k.Text2
						ui.Icon(icons.CheckCircle.Bold).Style(style.Width(px(t, 12)), style.Height(px(t, 12)), style.TextColor(k.Accent))
					}
					tx := ui.Text(s).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.SingleLine(true))
					if i == a.obStep {
						tx.Style(style.FontWeight(600))
					}
				})
			}
		})
		langs := languageOptions()
		dropButton(icons.Global, a.settingsForm.language).Label(i18n.T("Language")).Tooltip(i18n.T("Language")).Style(style.NoShrink(true)).Menu(func(m *ui.Menu) {
			for i, l := range langs {
				m.Item(l).Checked(l == a.settingsForm.language).OnClick(func() {
					defer a.bump()
					a.settingsForm.language = l
					tag := ""
					if i > 0 {
						tag = i18n.Supported()[i-1]
					}
					a.updateSettings(func(s *settings.Settings) { s.General.Language = tag })
				})
			}
		})
	})
	// The progress line: thin, in ink.
	frac := float32(a.obStep+1) / float32(len(steps))
	ui.Box().Style(style.Height(2)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, k.Line, 0)
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * frac, H: r.H}, k.Ink, 0)
	})
}

// obTitle is the step's big title and its line of explanation.
func (a *app) obTitle() {
	c := ui.Current()
	t := curTheme(c)
	title, sub := obSteps()[min(a.obStep, 3)], ""
	switch a.obStep {
	case 0:
		title = i18n.T("Welcome to AudioSmith")
		sub = i18n.T("Speech, voices and dubbing, made on this Mac. Four short steps; everything can be changed later in Settings.")
	case 1:
		sub = i18n.T("Choose what to download now. Each model downloads once, resumes if interrupted, and can be added or removed later in Models.")
	case 3:
		sub = i18n.T("Dictate into any app: press the shortcut, speak, and the text is typed where your cursor is. Speech stays on this Mac.")
	}
	ui.Column().Style(style.Gap(px(t, sp1)), style.Margin(px(t, sp3), 0, px(t, sp2))).Children(func() {
		ui.Text(title).Style(style.FontSize(px(t, fsTitle)), style.FontWeight(600))
		if sub != "" {
			ui.Text(sub).Style(style.TextColor(tok(t).Text2))
		}
	})
}

func (a *app) obFooter() {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Style(style.Padding(px(t, sp3), px(t, sp5)), style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		if a.obStep > 0 {
			ghostIconButton(icons.AltArrowLeft, i18n.T("Back")).Key("ob-back").Label(i18n.T("Back")).OnClick(func() {
				a.obStep--
				a.bump()
			})
		}
		ui.Spacer()
		ghostButton(i18n.T("Skip setup")).Tooltip(i18n.T("Settings → General runs it again")).OnClick(func() {
			defer a.bump()
			a.skipOnboarding()
		})
		if a.obStep < 3 {
			primaryButton(i18n.T("Continue")).OnClick(func() {
				defer a.bump()
				a.obStep++
			})
			return
		}
		primaryButton(i18n.T("Start using AudioSmith")).OnClick(func() {
			defer a.bump()
			a.finishOnboarding()
		})
	})
}

// obCheckRow is a line of the system check: a status mark, what was
// checked, and a detail under it.
func obCheckRow(key, status, title, detail string, action func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key(key).Style(style.Gap(px(t, sp3)), style.Align(style.Center), style.Padding(px(t, 6), 0)).Children(func() {
		ui.Column().Style(style.Width(px(t, 18)), style.Height(px(t, 18)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			switch status {
			case "warn":
				ui.Icon(icons.DangerTriangle.Linear).Style(style.Width(px(t, 18)), style.Height(px(t, 18)), style.TextColor(style.Palette.Warning))
			case "fail":
				ui.Icon(icons.CloseCircle.Linear).Style(style.Width(px(t, 18)), style.Height(px(t, 18)), style.TextColor(style.Palette.Danger))
			case "wait":
				ui.Spinner().Style(style.Width(px(t, 14)), style.Height(px(t, 14)))
			default:
				ui.Icon(icons.CheckCircle.Linear).Style(style.Width(px(t, 18)), style.Height(px(t, 18)), style.TextColor(style.Palette.Success))
			}
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 1))).Children(func() {
			ui.Text(title)
			if detail != "" {
				ui.Text(detail).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
			}
		})
		if action != nil {
			action()
		}
	})
}

// obSystem is step 1: this Mac.
func (a *app) obSystem() {
	if !a.obChecked {
		a.runSystemCheck()
	}
	caption(i18n.T("AudioSmith needs no other software: the models run on the Mac's GPU with MLX."))
	s := a.sys
	if s == nil {
		obCheckRow("ob-sys", "wait", i18n.T("Looking at this Mac…"), "", nil)
	} else {
		st := "pass"
		if major := s.macOSMajor(); major > 0 && major < 15 {
			st = "fail"
		}
		obCheckRow("ob-os", st, orDash(s.OS), i18n.T("AudioSmith needs macOS 15 or later."), nil)
		st = "pass"
		if !s.appleSilicon() {
			st = "fail"
		}
		obCheckRow("ob-chip", st, orDash(s.Chip), i18n.T("Models run on Apple silicon (M1 or later)."), nil)
		st, detail := "pass", i18n.T("The %s pack suits this Mac.", packTitle(recommendPack(s.MemoryGB())))
		if s.MemoryGB() < 16 {
			st = "warn"
			detail = i18n.T("Small models suit this Mac best; large ones may be slow.")
		}
		obCheckRow("ob-mem", st, i18n.T("%d GB of memory", s.MemoryGB()), detail, nil)
	}
	if a.obFree > 0 {
		st := "pass"
		if a.obFree < 10<<30 {
			st = "warn"
		}
		obCheckRow("ob-disk", st, i18n.T("%s free for models", humanBytes(a.obFree)), shortPath(modelCache(a.prefs)), nil)
	}
	// The network.
	var hf, mirror *netCheck
	for i := range a.netChecks {
		switch a.netChecks[i].host {
		case "https://huggingface.co":
			hf = &a.netChecks[i]
		case "https://hf-mirror.com":
			mirror = &a.netChecks[i]
		}
	}
	switch {
	case a.netTesting || hf == nil:
		obCheckRow("ob-net", "wait", i18n.T("Checking the network…"), "", nil)
	case hf.ok:
		obCheckRow("ob-net", "pass", i18n.T("Hugging Face answers"), i18n.T("Models download from huggingface.co (or the faster mirror)."), nil)
	case mirror != nil && mirror.ok:
		usesMirror := slices.Equal(a.prefs.Models.Endpoints, []string{"https://hf-mirror.com"})
		obCheckRow("ob-net", "warn", i18n.T("huggingface.co does not answer; hf-mirror.com does"), hf.err, func() {
			ghostButton(i18n.T("Use the mirror")).Disabled(usesMirror).OnClick(func() {
				defer a.bump()
				a.updateSettings(func(s *settings.Settings) { s.Models.Endpoints = []string{"https://hf-mirror.com"} })
			})
		})
	default:
		obCheckRow("ob-net", "warn", i18n.T("No download source answers"), i18n.T("You can download models later; a proxy goes in Settings → Models & network."), func() {
			ghostIconButton(icons.Restart, i18n.T("Try again")).Label(i18n.T("Try again")).OnClick(func() {
				defer a.bump()
				a.testNetwork(nil)
			})
		})
	}
	// The engine.
	switch a.engState {
	case engineReady:
		obCheckRow("ob-engine", "pass", i18n.T("The speech engine runs"), a.engVersion, nil)
	case engineFailed:
		obCheckRow("ob-engine", "fail", i18n.T("The speech engine does not start"), a.engError, nil)
	default:
		obCheckRow("ob-engine", "wait", i18n.T("The speech engine is starting…"), "", nil)
	}
	// ffmpeg (optional).
	switch {
	case a.mediaTool() != nil:
		obCheckRow("ob-ffmpeg", "pass", i18n.T("ffmpeg is ready"), i18n.T("MP3, Opus and FLAC export, WebM and MKV videos."), nil)
	case len(a.ffSystem) > 0:
		p := a.ffSystem[0]
		obCheckRow("ob-ffmpeg", "pass", i18n.T("ffmpeg found: %s", shortPath(p)), i18n.T("Optional: adds MP3, Opus and FLAC export, WebM and MKV videos."), func() {
			ghostButton(i18n.T("Use it")).OnClick(func() {
				defer a.bump()
				a.useFFmpeg(p, settings.MediaSystem)
			})
		})
	default:
		obCheckRow("ob-ffmpeg", "pass", i18n.T("ffmpeg is not set up (optional)"), i18n.T("Add it later in Settings → Audio tools for MP3, Opus, FLAC and WebM."), nil)
	}
	// Permissions, asked for in the last step.
	if a.perms.checked {
		micText, micOK := permissionText(a.perms.mic)
		st := "pass"
		if !micOK {
			st = "warn"
		}
		obCheckRow("ob-mic", st, i18n.T("Microphone: %s", micText), i18n.T("For recording voices and dictation; asked when first needed."), nil)
	}
}

// obModels is step 2: a model pack.
func (a *app) obModels() {
	c := ui.Current()
	t := curTheme(c)
	rec := "balanced"
	if a.sys != nil {
		rec = recommendPack(a.sys.MemoryGB())
	}
	// The recommended pack is the default only until the user chooses:
	// "Download models later" is an empty pack, which must stick.
	if !a.obPicked && a.prefs.Setup.Pack == "" {
		a.obPack = rec
	}
	if a.obSurveyFor != a.obPack {
		a.surveyPack(a.obPack) // family_reuse.go
	}
	a.reuseCard()
	k := tok(t)
	for _, p := range modelPacks {
		total, missing, names := a.packSizes(p.id)
		chosen := a.obPack == p.id
		card := ui.ButtonBase().Key("ob-pack-"+p.id).Style(
			style.Padding(px(t, sp3), px(t, sp4)),
			style.Radius(px(t, radiusCard)),
			style.BorderWidth(1),
			style.BorderColor(k.Line),
			style.Gap(px(t, sp3)),
			style.Align(style.Center),
			style.Hover(style.Background(k.Hover)),
		).Label(packTitle(p.id)).Checked(chosen)
		if chosen {
			card.Style(style.Background(k.Pressed), style.BorderWidth(1), style.BorderColor(k.Pressed), style.Hover(style.Background(k.Pressed)))
		}
		card.Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, sp1))).Children(func() {
				ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Text(packTitle(p.id)).Style(style.FontWeight(600))
					if p.id == rec {
						tagChip(i18n.T("Recommended for this Mac")).Style(style.TextColor(k.AccentInk), style.Background(k.AccentSoft))
					}
					ui.Spacer()
					size := humanBytes(total)
					if missing < total {
						size = i18n.T("%s to download of %s", humanBytes(missing), humanBytes(total))
					}
					caption(size).Style(style.SingleLine(true))
				})
				caption(packAbout(p.id))
				if chosen && len(names) > 0 {
					ui.Text(i18n.T("Still needed: %s", joinNames(names))).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2))
				}
			})
			ui.Column().Style(style.Width(px(t, 20)), style.Height(px(t, 20)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				if chosen {
					ui.Icon(icons.CheckCircle.Bold).Style(style.Width(px(t, 20)), style.Height(px(t, 20)), style.TextColor(k.Accent))
				}
			})
		})
		card.OnClick(func() {
			defer a.bump()
			a.obPack, a.obPicked = p.id, true
		})
	}
	none := ui.ButtonBase().Key("ob-pack-none").Style(
		style.Padding(px(t, sp2), px(t, sp4)),
		style.Radius(px(t, radiusCard)),
		style.Gap(px(t, sp3)),
		style.Align(style.Center),
		style.Hover(style.Background(k.Hover)),
	).Label(i18n.T("Download models later")).Checked(a.obPack == "")
	if a.obPack == "" {
		none.Style(style.Background(k.Pressed), style.Hover(style.Background(k.Pressed)))
	}
	none.Children(func() {
		ui.Text(i18n.T("Download models later")).Style(style.FontSize(px(t, fsCaption)), style.Grow(1))
		if a.obPack == "" {
			ui.Icon(icons.CheckCircle.Bold).Style(style.Width(px(t, 20)), style.Height(px(t, 20)), style.TextColor(k.Accent))
		}
	})
	none.OnClick(func() {
		defer a.bump()
		a.obPack, a.obPicked = "", true
	})
	if a.obPack != "" {
		_, missing, _ := a.packSizes(a.obPack)
		if a.obFree > 0 && missing > a.obFree-(5<<30) {
			statusMark(icons.DangerCircle, style.Palette.Danger, i18n.T("Not enough free space: %s needed, %s free.", humanBytes(missing), humanBytes(a.obFree)))
		}
		if a.obPack == "max" {
			banner(icons.DangerTriangle, style.Palette.Warning, i18n.T("%s's licence (CC BY-NC 4.0) allows non-commercial use only: you are asked to accept it before it downloads.", modelRefID(idOmniVoice)), nil)
		}
		caption(i18n.T("Downloads start when you finish, and go on in the background."))
	}
}

func joinNames(names []string) string { return strings.Join(names, " · ") }

// obPrivacy is step 3.
func (a *app) obPrivacy() {
	banner(icons.ShieldCheck, style.Palette.Success, i18n.T("Everything you write, record and generate stays on this Mac. AudioSmith has no analytics and no account."), nil)
	local := a.prefs.Privacy.LocalOnlyLLM
	settingRowNote("ob-local", i18n.T("Local language models only"), i18n.T("Writing help and translation never use a cloud provider, even one you add later."), func() {
		ui.Switch(localPtr(&local), "").Key("ob-local").Label(i18n.T("Keep text on this Mac")).OnChange(func() {
			a.pullPtr(&local)
			defer a.bump()
			on := local
			a.updateSettings(func(s *settings.Settings) { s.Privacy.LocalOnlyLLM = on })
		})
	})
	wm := !a.prefs.Privacy.NoWatermark
	settingRowNote("ob-watermark", i18n.T("Invisible watermark"), i18n.T("Marks generated audio so it can be recognised as made by AudioSmith. Needs a small model."), func() {
		ui.Switch(localPtr(&wm), "").Key("ob-watermark").Label(i18n.T("Add an invisible watermark to generated audio")).OnChange(func() {
			a.pullPtr(&wm)
			defer a.bump()
			on := wm
			a.updateSettings(func(s *settings.Settings) { s.Privacy.NoWatermark = !on })
		})
	})
	settingRowNote("ob-keep", i18n.T("History"), i18n.T("Older takes that are not starred are deleted beyond the limit."), func() {
		segmentedStyle(usePtr(a, &a.obKeep), i18n.T("Keep every take"), i18n.T("Last 1000"), i18n.T("Last 200")).Key("ob-keep").Label(i18n.T("History"))
	})
	caption(i18n.T("Settings → Privacy says exactly what may use the network, and when."))
}

// obDictation is step 4.
func (a *app) obDictation() {
	f := &a.dictSet
	f.enabled = a.prefs.Dictation.Enabled
	settingRowNote("ob-dict", i18n.T("Dictation shortcut"), i18n.T("Works in every app while AudioSmith runs."), func() {
		ui.Switch(usePtr(a, &f.enabled), "").Key("ob-dict-switch").Label(i18n.T("Dictation shortcut")).OnChange(func() {
			a.pullPtr(&f.enabled)
			defer a.bump()
			on := f.enabled
			a.updateSettings(func(s *settings.Settings) { s.Dictation.Enabled = on })
			a.applyDictShortcut()
		})
	})
	if a.prefs.Dictation.Enabled {
		a.shortcutRow() // dictation_settings.go
		if a.dictSys != nil {
			a.permissionsSettings() // permissions.go: microphone, accessibility
		}
	}
	caption(i18n.T("When you finish, the Studio says hello as soon as its voice is downloaded."))
}
