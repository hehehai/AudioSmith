package main

// Music's right drawer (Settings | History, matching Studio's panel):
// Settings has the music model picker (recommended badge, download/status hint,
// licence gate), model-specific duration slider, language selector, and one
// Advanced (高级) collapse (BPM, Key, Time signature, Steps, Seed, Normalize).
// History lists generated TakeMusic takes with play/pause, export, copy prompt,
// reuse settings, attribution credit badge, and delete.

import (
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/lang"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/AudioSmith/internal/music"
)

const musicHistoryMax = 50

// musicPanel renders the right drawer with Settings | History tabs.
func (a *app) musicPanel(drawer bool) {
	c := ui.Current()
	t := c.Theme()
	ui.Row().Style(style.Padding(px(t, panelPad), px(t, panelPad), 0), style.Gap(px(t, sp2)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		segmentedTabs("music-tabs", usePtr(a, &a.musicPanelTab), i18n.T("Settings"), i18n.T("History")).
			Label(i18n.T("Music panel")).Style(style.NoShrink(true)).OnChange(a.bump)
		ui.Box().Style(style.Grow(1))
		if drawer {
			iconButton(icons.Close, i18n.T("Close")).OnClick(func() {
				defer a.bump()
				a.musicPanelOpen, a.musicPanelSet = false, true
			})
		}
	})
	tabName := "settings"
	if a.musicPanelTab == musicTabHistory {
		tabName = "history"
	}
	scrollView(a, "music-panel-"+tabName).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		animatedTabContent("music-panel", a.musicPanelTab, func() {
			ui.Column().Style(style.Padding(px(t, panelPad)), style.Gap(px(t, sp4))).Children(func() {
				if a.musicPanelTab == musicTabHistory {
					a.musicHistoryPanel()
					return
				}
				a.musicSettingsPanel()
			})
		})
	})
}

// musicSettingsPanel renders model picker, duration, language, and Advanced.
func (a *app) musicSettingsPanel() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	cur := a.musicEntry()
	entries := catalog.Builtin().AllForTask(catalog.TaskMusic)

	// 1. Model selector row (matching studio_inspector.go).
	about := cur.Description()
	if cur.ID != "" {
		if tech := cur.TechnicalSummary(); tech != "" {
			if about != "" {
				about += "\n\n"
			}
			about += tech
		}
	}
	ui.Column().Key("music-model-section").Style(style.Gap(px(t, 6))).Children(func() {
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
			ui.Text(i18n.T("Model")).Style(style.FontWeight(600), style.Grow(1))
			if about != "" {
				infoTip(about)
			}
		})
		a.musicModelPicker(cur, entries)
		a.musicModelStatusHint(cur)
	})

	// 2. Duration slider (default 30s), matching Studio's speedField.
	lo, limit := musicDurationMin(cur), musicDurationLimit(cur)
	step := 5.0
	if cur.ID == music.FlashModelID {
		step = 1
	}
	duration := sliderPtr(a, &a.musicDuration)
	ui.Column().Key("music-duration-field").Style(style.Gap(px(t, 4))).Children(func() {
		ui.Row().Children(func() {
			ui.Text(i18n.T("Duration")).Style(style.FontWeight(600), style.Grow(1))
			ui.Text(func() string { return formatMusicDuration(min(limit, duration.Get())) }).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
		})
		ui.StepSlider(duration, lo, limit, step).
			Key("music-duration").Label(i18n.T("Duration")).Disabled(a.musicRunning)
		ui.Row().Children(func() {
			ui.Text(i18n.T("%.0f s", lo)).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.Grow(1))
			longest := i18n.T("4 min")
			if limit < 60 {
				longest = i18n.T("%.0f s", limit)
			}
			ui.Text(longest).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
		})
	})

	if cur.Has(catalog.CapLanguage) && !cur.IsExternal() {
		ui.Column().Style(style.Gap(px(t, sp1))).Children(func() {
			formRow("music-lang-row", i18n.T("Language"), i18n.T("Vocal language; Auto follows the prompt and lyrics."), func() {
				a.musicLanguagePicker(cur)
			})
		})

	}
	ui.Divider()

	// 4. Single Advanced (高级) collapse.
	a.musicAdvancedSection()
}

// musicModelPicker renders the neutral Studio-style model selector row and its popover.
func (a *app) musicModelPicker(cur catalog.Entry, entries []catalog.Entry) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	rec := slices.Contains(cur.RecommendedFor, catalog.TaskMusic)
	btn := ui.ButtonBase().Key("music-model-picker").Style(
		style.Padding(px(t, 6), px(t, 10)),
		style.Gap(px(t, sp2)),
		style.Radius(px(t, radiusControl)),
		style.Background(style.Palette.Surface),
		style.BorderWidth(1),
		style.BorderColor(style.Palette.Border),
		style.Align(style.Center),
	).Label(i18n.T("Model")).Tooltip(modelTip(cur)).Disabled(a.musicRunning)
	if !a.musicRunning {
		btn.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	btn.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 1))).Children(func() {
			ui.Row().Style(style.Wrap(true), style.GapX(px(t, 6)), style.GapY(px(t, 2)), style.Align(style.Center)).Children(func() {
				ui.Text(cur.DisplayName()).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
				if rec {
					ui.Text(i18n.T("Recommended")).Style(
						style.FontSize(px(t, fsMicro)),
						style.TextColor(k.Text2),
						style.Padding(px(t, 1), px(t, 5)),
						style.Radius(px(t, radiusTag)),
						style.Background(k.BadgeFill),
						style.SingleLine(true),
						style.NoShrink(true),
					)
				}
			})
			if desc := musicDescription(cur); desc != "" {
				ui.Text(desc).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			}
		})
		ui.Icon(icons.AltArrowRight.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(k.Text2), style.NoShrink(true))
	})
	openSig := ui.NewSignal(a.musicModelOpen && !a.musicRunning)
	btn.OnClick(func() {
		next := !openSig.Peek()
		a.musicModelOpen = next
		openSig.Set(next)
	})
	firstOpen := true
	ui.Watch(openSig.Get, func(v, _ bool) {
		if firstOpen {
			firstOpen = false
			return
		}
		if !v && a.musicModelOpen {
			a.musicModelOpen = false
		}
	})
	fitPopover(btn, openSig, 0, func() {
		ui.Column().Key("music-model-list").Style(style.Width(px(t, 320)), style.Gap(px(t, 2)), style.Padding(px(t, 6))).Children(func() {
			for _, e := range entries {
				e := e
				chosen := e.ID == cur.ID
				unavailable := a.flashUnavailable(e)
				desc, tip := musicDescription(e), modelTip(e)
				if unavailable {
					desc, tip = flashUnavailableHint(), flashUnavailableHint()
				}
				row := ui.ButtonBase().Key("music-model-"+e.ID).Style(
					style.Padding(px(t, 6), px(t, sp2)),
					style.Radius(px(t, radiusControl)),
					style.Gap(px(t, sp2)),
					style.Align(style.Center),
				).Label(e.DisplayName()).Tooltip(tip).Disabled(unavailable)
				if chosen {
					row.Style(style.Background(k.Pressed), style.Hover(style.Background(k.Pressed)))
				} else {
					row.Style(style.Hover(style.Background(k.Hover)))
				}
				row.Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2))).Children(func() {
						ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
							ui.Text(e.DisplayName()).Style(style.FontWeight(600), style.FontSize(px(t, fsCaption)), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
							if slices.Contains(e.RecommendedFor, catalog.TaskMusic) {
								ui.Text(i18n.T("Recommended")).Style(
									style.FontSize(px(t, fsMicro)),
									style.TextColor(k.Text2),
									style.Background(k.BadgeFill),
									style.Padding(px(t, 1), px(t, 5)),
									style.Radius(px(t, radiusTag)),
									style.NoShrink(true),
								)
							}
						})
						if desc != "" {
							ui.Text(desc).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.MaxLines(2), style.Ellipsis("…"))
						}
					})
					if chosen {
						ui.Icon(icons.Check.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(k.Text2), style.NoShrink(true))
					} else if !unavailable && !e.IsExternal() && e.Size > 0 {
						m := a.model(e)
						if !m.known || m.local.State != hub.Downloaded {
							ui.Text(catalog.HumanSize(e.Size)).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.NoShrink(true))
						}
					}
				})
				row.OnClick(func() {
					a.musicModelOpen = false
					openSig.Set(false)
					a.selectMusicModel(e.ID)
					a.bump()
				})
			}
		})
	})
}

func musicDescription(e catalog.Entry) string {
	if e.Runtime == "acemusic" {
		return "HTTP · " + e.Description()
	}
	return e.Description()
}

func (a *app) musicModelStatusHint(e catalog.Entry) {
	if e.ID == "" || a.flashUnavailable(e) {
		return
	}
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	if e.IsExternal() {
		a.probeACEMusic(false)
		st := a.aceMusicStatus
		text, col := i18n.T("Local service not running"), k.Text3
		if st.Reachable {
			text, col = i18n.T("Connected to local service"), style.Palette.Success
		}
		ui.Row().Key("music-ext-status").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			ui.Text(text).Style(style.FontSize(px(t, fsMicro)), style.TextColor(col), style.Grow(1), style.MinWidth(0))
			linkButton(i18n.T("Configure")).OnClick(func() {
				defer a.bump()
				a.modelsKind = modelKindMusic
				a.navigate("/settings/models")
			})
		})
	}
	if licence.Required(e) != nil && !licence.Covers(a.accepted, e) {
		ui.Row().Key("music-lic-hint").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			caption(i18n.T("Licence acceptance required before generating")).Style(style.TextColor(style.Palette.Warning), style.Grow(1))
			linkButton(i18n.T("Review licence")).OnClick(func() {
				defer a.bump()
				a.askLicence(e, nil)
			})
		})
	}
	if e.IsExternal() {
		return
	}
	if e.ID == music.FlashModelID {
		caption(flashTextHint())
		caption(i18n.T("Language, tempo and key are automatic."))
	}
	m := a.model(e)
	if !m.known {
		a.refreshModel(e)
		return
	}
	switch {
	case m.downloading:
		ui.Text(func() string {
			a.liveTick()
			if m.progress.TotalBytes > 0 {
				return i18n.T("Downloading %s · %d%%", modelRef(e), int(100*m.progress.Bytes/m.progress.TotalBytes))
			}
			return i18n.T("Downloading %s", modelRef(e))
		}).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
	case m.local.State == hub.Downloaded:
		// Downloaded state is ready; size is shown in the Model info tooltip.
	default:
		ui.Row().Key("music-dl-hint").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			caption(i18n.T("Not downloaded · %s", catalog.HumanSize(e.Size))).Style(style.TextColor(k.Text2), style.Grow(1))
			linkButton(i18n.T("Download")).OnClick(func() {
				defer a.bump()
				a.download(e)
			})
		})
	}
}

func (a *app) musicLanguagePicker(e catalog.Entry) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	autoLabel := i18n.T("Auto")
	labels := []string{autoLabel}
	codes := []string{""}
	seen := map[string]bool{"": true}
	for _, l := range e.Languages {
		code := catalog.BaseLanguage(l.Code)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		name := code
		if info, ok := lang.Lookup(code); ok {
			if n := info.NameIn(i18n.Locale()); n != "" {
				name = n
			} else if info.Name != "" {
				name = info.Name
			}
		}
		labels = append(labels, name)
		codes = append(codes, code)
	}
	curLabel := autoLabel
	if idx := slices.Index(codes, a.musicLang); idx >= 0 {
		curLabel = labels[idx]
	}
	btn := dropButton(icons.Global, curLabel).Key("music-lang").Label(i18n.T("Language")).Tooltip(i18n.T("Vocal language")).Disabled(a.musicRunning)
	openSig := ui.NewSignal(a.musicLangOpen && !a.musicRunning)
	btn.OnClick(func() {
		next := !openSig.Peek()
		a.musicLangOpen = next
		openSig.Set(next)
	})
	firstOpen := true
	ui.Watch(openSig.Get, func(v, _ bool) {
		if firstOpen {
			firstOpen = false
			return
		}
		if !v && a.musicLangOpen {
			a.musicLangOpen = false
		}
	})
	fitPopover(btn, openSig, 0, func() {
		ui.ScrollView().Key("music-lang-scroll").Style(style.MaxHeight(px(t, 260)), style.MinHeight(0)).Children(func() {
			ui.Column().Key("music-lang-list").Style(style.Width(px(t, 200)), style.Gap(px(t, 2)), style.Padding(px(t, 6))).Children(func() {
				for i, label := range labels {
					code, label := codes[i], label
					chosen := code == a.musicLang
					row := ui.ButtonBase().Key("music-lang-"+code).Style(
						style.Padding(px(t, 5), px(t, sp2)),
						style.Radius(px(t, radiusControl)),
						style.Gap(px(t, sp2)),
						style.Align(style.Center),
					).Label(label)
					if chosen {
						row.Style(style.Background(k.Pressed), style.Hover(style.Background(k.Pressed)))
					} else {
						row.Style(style.Hover(style.Background(k.Hover)))
					}
					row.Children(func() {
						ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
						if chosen {
							ui.Icon(icons.Check.Linear).Style(style.Width(px(t, 13)), style.Height(px(t, 13)), style.TextColor(k.Text2), style.NoShrink(true))
						}
					})
					row.OnClick(func() {
						a.musicLang = code
						a.musicLangOpen = false
						openSig.Set(false)
						a.bump()
					})
				}
			})
		})
	})
}

func (a *app) musicAdvancedSection() {
	c := ui.Current()
	t := curTheme(c)
	var changes []string
	entry := a.musicEntry()
	if entry.Has(catalog.CapMusicMeta) {
		if strings.TrimSpace(a.musicBPM) != "" {
			changes = append(changes, i18n.T("BPM"))
		}
		if strings.TrimSpace(a.musicKey) != "" {
			changes = append(changes, i18n.T("Key"))
		}
		if a.musicTimeSig != "" {
			changes = append(changes, i18n.T("Time signature"))
		}
	}
	defaultSteps := musicDefaultStepsFor(a.musicModel)
	if entry.Has(catalog.CapSteps) && a.musicSteps > 0 && a.musicSteps != defaultSteps {
		changes = append(changes, i18n.T("Steps"))
	}
	if strings.TrimSpace(a.musicSeed) != "" {
		changes = append(changes, i18n.T("Seed"))
	}
	if !a.musicNormalize {
		changes = append(changes, i18n.T("Loudness normalise"))
	}
	if a.musicMode != musicModeInstrumental && a.musicAlignWords {
		changes = append(changes, i18n.T("Word-level timestamps"))
	}
	reset := func() {
		a.musicBPM = ""
		a.musicKey = ""
		a.musicTimeSig = ""
		a.musicSteps = 0
		a.musicSeed = ""
		a.musicNormalize = true
		a.musicAlignWords = false
	}
	a.advancedSection("music", changes, a.musicRunning, reset, func() {
		if entry.Has(catalog.CapMusicMeta) {
			formRow("music-bpm-row", i18n.T("BPM"), i18n.T("Optional tempo (beats per minute); leave empty for auto."), func() {
				uiTextInput(usePtr(a, &a.musicBPM)).Placeholder(i18n.T("Auto")).Key("music-bpm").Label(i18n.T("BPM")).Style(style.Width(px(t, 100))).Disabled(a.musicRunning)
			})
			formRow("music-key-row", i18n.T("Key"), i18n.T("Optional musical key, e.g. C major or A minor."), func() {
				uiTextInput(usePtr(a, &a.musicKey)).Placeholder(i18n.T("Auto")).Key("music-key").Label(i18n.T("Key")).Style(style.Width(px(t, 120))).Disabled(a.musicRunning)
			})
			formRow("music-ts-row", i18n.T("Time signature"), i18n.T("Optional metre; Auto lets the model choose."), func() {
				auto := i18n.T("Auto")
				opts := []string{auto, "4/4", "3/4", "6/8"}
				vals := []string{"", "4", "3", "6"}
				cur := auto
				if idx := slices.Index(vals, a.musicTimeSig); idx >= 0 {
					cur = opts[idx]
				}
				sel := ui.NewSignal(cur)
				uiSelect(sel, opts).Key("music-ts").Label(i18n.T("Time signature")).Style(style.Width(px(t, 100))).Disabled(a.musicRunning).OnChange(func() {
					if idx := slices.Index(opts, sel.Peek()); idx >= 0 {
						a.musicTimeSig = vals[idx]
					}
					a.bump()
				})
			})
		}
		if entry.Has(catalog.CapSteps) {
			formRow("music-steps-row", i18n.T("Steps"), i18n.T("Diffusion steps (8 for Standard, 32 for Clear vocals)."), func() {
				steps := a.musicSteps
				if steps <= 0 {
					steps = defaultSteps
				}
				sig := ui.NewSignal(float64(steps))
				ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
					ui.StepSlider(sig, 4, 50, 1).Key("music-steps").Label(i18n.T("Steps")).Style(style.Width(px(t, 96))).Disabled(a.musicRunning).OnChange(func() {
						a.musicSteps = int(sig.Peek())
						if a.musicSteps == defaultSteps {
							a.musicSteps = 0
						}
					})
					ui.Text(func() string { return itoa(int(sig.Get())) }).Style(style.Width(px(t, 28)), style.FontSize(px(t, fsCaption)))
				})
			})
		}
		seedHint := i18n.T("Leave empty for a random seed each generation.")
		if entry.ID == music.FlashModelID {
			seedHint = i18n.T("Use a seed between 0 and 4294967295, or leave it blank.")
		}
		formRow("music-seed-row", i18n.T("Seed"), seedHint, func() {
			uiTextInput(usePtr(a, &a.musicSeed)).Placeholder(i18n.T("Random")).Key("music-seed").Label(i18n.T("Seed")).Style(style.Width(px(t, 110))).Disabled(a.musicRunning)
		})
		formRow("music-norm-row", i18n.T("Loudness normalise"), i18n.T("Normalise stereo output to −16 LUFS."), func() {
			ui.Switch(usePtr(a, &a.musicNormalize), "").Key("music-norm").Label(i18n.T("Loudness normalise")).Disabled(a.musicRunning).OnChange(a.bump)
		})
		if a.musicMode != musicModeInstrumental {
			a.alignWordsRow("music", &a.musicAlignWords, a.musicRunning, a.bump)
		}
	})
}

// musicHistoryPanel lists generated TakeMusic takes with play, export, copy prompt, and delete.
func (a *app) musicHistoryPanel() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	takes := a.musicTakes()
	if len(takes) == 0 {
		ghostRows(4, musicIcon, i18n.T("No music yet"), i18n.T("Tracks you generate here appear in this list, newest first."))
		return
	}
	ui.Column().Key("music-history").Children(func() {
		for _, tk := range takes[:min(len(takes), musicHistoryMax)] {
			a.musicHistoryRow(tk)
		}
	})
	ui.Row().Children(func() {
		b := ghostBase().Style(style.Padding(px(t, 4), px(t, 6))).Label(i18n.T("All takes in History"))
		b.Children(func() {
			ui.Text(i18n.T("All takes in History")+" ›").Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
		})
		b.OnClick(func() {
			defer a.bump()
			a.navigate("/assets")
		})
	})
}

func (a *app) musicHistoryRow(tk *core.Take) {
	c := ui.Current()
	playing := a.pl.Playing(tk.ID)
	prompt := tk.Text
	if tk.Music != nil && tk.Music.Prompt != "" {
		prompt = tk.Music.Prompt
	}
	title := scriptStart(prompt)
	metaParts := []string{i18n.T("%.1f s", tk.AudioSeconds)}
	if tk.Music != nil && tk.Music.Polish != nil {
		metaParts = append(metaParts, polishName(tk.Music.Polish.Preset))
	}
	if tk.Music != nil && tk.Music.Instrumental {
		metaParts = append(metaParts, i18n.T("Instrumental"))
	} else {
		metaParts = append(metaParts, i18n.T("Vocal song"))
	}
	spec := listRowSpec{
		key:   "mhist-" + tk.ID,
		label: title,
		tip:   takeModelName(tk) + "\n" + prompt,
		dense: true,
		state: rowState{playing: playing, selected: a.musicLastID == tk.ID},
		menu: func(m *ui.Menu) {
			m.Item(i18n.T("Enhance sound")).OnClick(func() { a.openMusicPolish(tk) })
			if tk.HasWords() || (tk.Music != nil && !tk.Music.Instrumental && strings.TrimSpace(tk.Music.Lyrics) != "") {
				lbl := i18n.T("Align timestamps")
				if tk.HasWords() {
					lbl = i18n.T("Time preview")
				}
				m.Item(lbl).OnClick(func() { defer a.bump(); a.openAlignForTake(tk) })
			}
			m.Item(i18n.T("Export")).OnClick(func() {
				defer a.bump()
				a.openExport(tk)
			})
			m.Item(i18n.T("Copy prompt")).OnClick(func() {
				defer a.bump()
				c.WriteClipboard(prompt)
				a.toast(i18n.T("Prompt copied"))
			})
			m.Item(i18n.T("Reuse settings")).OnClick(func() {
				defer a.bump()
				a.reuseMusic(tk)
			})
			m.Separator()
			path := a.takeStore.AudioPath(*tk)
			m.Item(i18n.T("Show in Finder")).OnClick(func() {
				defer a.bump()
				mygo.Shell.ShowItemInFolder(path)
			})
			m.Item(i18n.T("Delete")).OnClick(func() {
				a.deleteClip(tk)
				a.bump()
			})
		},
		lead: func() {
			playButton(playing, false, 28).OnClick(func() {
				defer a.bump()
				a.play(tk)
			})
		},
	}
	spec.onClick = func() {
		a.musicLastID = tk.ID
		a.play(tk)
		a.bump()
	}
	listRow(spec, func() {
		listTitleMarks(title, a.agoLabel(strings.Join(metaParts, " · "), tk.CreatedAt, tk.Credit), playing, nil)
	}, nil)
}
