package main

// Music generation (/music): prompt-first creation canvas (Vocal song vs
// Instrumental, style/prompt, lyrics with [Verse]/[Chorus] hints, empty-state
// example chips, latest take waveform/export, progress, conditional compliance
// attribution bar, and single Generate/Cancel primaryButton), beside a right
// Settings | History drawer (music_panel.go).

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/services"
)

const (
	musicModeVocal        = 0
	musicModeInstrumental = 1

	musicTabSettings = 0
	musicTabHistory  = 1

	musicDefaultDuration = 30.0
	musicMinDuration     = 15.0
	musicMaxDuration     = 240.0
	musicDefaultSteps    = 8
	musicDefaultSFTSteps = 32
)

// musicDefaultStepsFor returns the model-appropriate default diffusion step count
// (32 for SFT clear-vocals, 8 for Turbo).
func musicDefaultStepsFor(modelID string) int {
	if strings.Contains(strings.ToLower(modelID), "sft") {
		return musicDefaultSFTSteps
	}
	return musicDefaultSteps
}

// musicState holds the /music page's view state and ACE-Music connector probe state.
type musicState struct {
	musicStyles     musicStyleBook
	musicWriter     musicWriter
	flashAvailable  bool   // runtime is part of the app bundle, not a downloaded asset
	musicModel      string // catalogue ID
	musicMode       int    // 0 Vocal song, 1 Instrumental
	musicPrompt     string
	musicLyrics     string
	musicDuration   float64
	musicLang       string
	musicBPM        string
	musicKey        string
	musicTimeSig    string
	musicSteps      int
	musicSeed       string
	musicNormalize  bool
	musicAlignWords bool

	musicPanelTab  int // 0 Settings, 1 History
	musicPanelOpen bool
	musicPanelSet  bool
	musicModelOpen bool
	musicLangOpen  bool

	musicRunning bool
	musicCancel  context.CancelFunc
	musicStage   string
	musicFrac    float64
	musicMsg     string
	musicStarted time.Time
	musicErr     string
	musicNeedDL  *catalog.Entry
	musicNeedLic *catalog.Entry
	musicLastID  string
	musicPolish  *musicPolishDialog

	aceMusicStatus   music.ACEMusicStatus
	aceMusicProbing  bool
	aceMusicProbed   time.Time
	aceMusicURLDraft string
}

// openMusic initialises the /music page state and subscribes to music progress events.
func (a *app) openMusic(lib *library) {
	a.flashAvailable = music.FlashAvailable()
	a.musicModel = a.prefs.Music.Model
	if a.musicModel == "" {
		a.musicModel = catalog.DefaultMusic
	}
	a.musicDuration = musicDefaultDuration
	a.musicSteps = 0 // 0 = model default (8 for Turbo, 32 + CFG 5.0 for SFT)
	a.musicNormalize = true
	a.aceMusicURLDraft = a.prefs.Music.ACEMusicURL
	if lib != nil && lib.bus != nil {
		core.On(lib.bus, func(ev services.MusicProgress) {
			a.post(func() {
				if !a.musicRunning {
					return
				}
				a.musicStage = ev.Stage
				a.musicFrac = ev.Fraction
				a.musicMsg = ev.Message
				a.markLive()
			})
		})
	}
}

// musicBadge returns a short badge for the sidebar when music is generating.
func (a *app) musicBadge() string {
	if !a.musicRunning {
		return ""
	}
	if a.musicFrac > 0 && a.musicFrac < 1 {
		return fmt.Sprintf("%d%%", int(a.musicFrac*100))
	}
	return "…"
}

// musicLastTake returns the latest generated music take, if still present.
func (a *app) musicLastTake() *core.Take {
	if a.musicLastID == "" {
		return nil
	}
	return a.findTake(a.musicLastID)
}

// musicTakes returns music takes newest first, fetching an indexed page when paged.
func (a *app) musicTakes() []*core.Take {
	var out []*core.Take
	takes := a.takes
	if a.paged() {
		p := &a.takePages.music
		a.fetchTakes(p, takeFilter{origin: core.TakeMusic}, 0, core.TakeQuery{Origin: core.TakeMusic, Limit: studioHistoryMax})
		if !p.loading && !p.failed {
			takes = p.rows
		}
	}
	for i := range takes {
		tk := &takes[i]
		if tk.Origin == core.TakeMusic || tk.Music != nil {
			out = append(out, tk)
		}
	}
	return out
}

// reuseMusic loads a music take's prompt, lyrics and parameters back into /music.
func (a *app) reuseMusic(tk *core.Take) {
	if tk == nil {
		return
	}
	e, ok := musicTakeEntry(tk)
	if !ok {
		a.toastWarn(i18n.T("This music model is no longer available."))
		return
	}
	a.musicModel = e.ID
	a.musicErr, a.musicNeedDL, a.musicNeedLic = "", nil, nil
	if tk.Music != nil {
		a.musicPrompt = tk.Music.Prompt
		a.musicLyrics = tk.Music.Lyrics
		if tk.Music.Instrumental {
			a.musicMode = musicModeInstrumental
		} else {
			a.musicMode = musicModeVocal
		}
		if tk.Music.BPM > 0 {
			a.musicBPM = strconv.Itoa(tk.Music.BPM)
		} else {
			a.musicBPM = ""
		}
		a.musicKey = tk.Music.Key
		a.musicTimeSig = tk.Music.TimeSignature
	} else {
		a.musicPrompt = tk.Text
	}
	a.musicDuration = musicDefaultDuration
	if tk.Duration > 0 {
		a.musicDuration = musicDurationFor(e, tk.Duration)
	}
	a.musicLang = tk.Language
	a.musicSteps = max(0, tk.Steps)
	if tk.Seed > 0 || e.ID == music.FlashModelID {
		a.musicSeed = strconv.FormatInt(tk.Seed, 10)
	} else {
		a.musicSeed = ""
	}
	// A polished copy records its mix, not the original generation master.
	source := tk
	if tk.Music != nil && tk.Music.Polish != nil {
		source = a.findTake(tk.Music.Polish.SourceID)
	}
	if source != nil && source.Render != nil && (source.Music == nil || source.Music.Polish == nil) {
		a.musicNormalize = source.Render.Master == "loudnorm-16"
	}
	a.musicLastID, a.takePages.musicLatest = tk.ID, *tk
	a.navigate("/music")
}

// musicPage renders /music.
func (a *app) musicPage() {
	c := ui.Current()
	t := c.Theme()
	inline, shown := a.musicPanelShown()
	pageHeaderBar(pageHead{
		title: pageTitle("/music"),
		inline: func() {
			headerFit(segmentedTabs("music-mode-seg", usePtr(a, &a.musicMode), i18n.T("Vocal song"), i18n.T("Instrumental"))).
				Label(i18n.T("Music mode")).Style(style.NoShrink(true)).OnChange(a.bump)
		},
		tools: func(bool) {
			tip := i18n.T("Show settings and history")
			if shown {
				tip = i18n.T("Hide settings and history")
			}
			panelToggle(icons.PanelRight, shown, tip).OnClick(func() {
				a.musicPanelOpen, a.musicPanelSet = !shown, true
				a.bump()
			})
		},
	})
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		a.musicMainColumn(shown)
		a.floating(floatPanel{key: "music-panel", label: i18n.T("Music panel"), w: px(t, studioPanelWidth),
			lane: inline, fill: true, close: func() { a.musicPanelOpen, a.musicPanelSet = false, true; a.bump() }},
			shown, func() { a.musicPanel(!inline) })
	})
}

func (a *app) musicPanelShown() (inline, shown bool) {
	c := ui.Current()
	t := c.Theme()
	w := c.Size().Peek().Width
	side := a.sideW
	if a.railMode() {
		side = px(t, railWidth)
	}
	inline = w-side-px(t, studioPanelWidth) >= px(t, 440)
	shown = inline
	if a.musicPanelSet {
		shown = a.musicPanelOpen
	}
	return inline, shown
}

// musicMainColumn renders the prompt-first creation canvas and bottom bar.
func (a *app) musicMainColumn(panelShown bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	inline, _ := a.musicPanelShown()
	right := gutterRBeside(t, px(t, studioPanelWidth), inline && panelShown)
	ui.Column().Key("music-column").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
		styleArea := func(e ui.Element) ui.Element {
			return e.Style(
				style.Background(k.Bg), style.BorderWidth(1), style.BorderColor(k.Line),
				style.Radius(px(t, radiusControl)), style.Padding(px(t, sp3)), style.FontSize(px(t, 14)),
			)
		}
		// Writing canvas: Prompt + (in Vocal mode) expanding Lyrics, with
		// example chips anchored cleanly at the bottom above the divider.
		ui.Column().Key("music-canvas").Style(
			style.Grow(1),
			style.MinHeight(0),
			style.Padding(bodyTop(t), right, px(t, sp3), gutterL(t)),
			style.Gap(px(t, sp4)),
		).Children(func() {
			instrumental := a.musicMode == musicModeInstrumental
			promptBox := ui.Column().Key("music-prompt-box").Style(style.Gap(px(t, sp2)))
			if instrumental {
				promptBox.Style(style.Grow(1), style.MinHeight(0))
			} else {
				promptBox.Style(style.NoShrink(true))
			}
			promptBox.Children(func() {
				a.musicPromptHeading()
				promptArea := keepTextAreaCaret(a, &a.musicPrompt, uiTextArea(usePtr(a, &a.musicPrompt)).
					Placeholder(i18n.T("Describe genre, mood, instruments, vocal style")))
				if !instrumental {
					promptArea.Lines(3, 5)
				}
				promptEl := styleArea(promptArea.Key("music-prompt").Label(i18n.T("Style and prompt")))
				if instrumental {
					promptEl.Style(style.Grow(1), style.MinHeight(px(t, 120)))
				}
			})

			if !instrumental {
				ui.Column().Key("music-lyrics-box").Style(style.Grow(1), style.MinHeight(0), style.Gap(px(t, sp2))).Children(func() {
					ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
						ui.Text(i18n.T("Lyrics")).Style(style.FontWeight(600), style.TextColor(k.Text))
						for _, tag := range []string{"[Verse]", "[Chorus]", "[Bridge]"} {
							tag := tag
							pill := ui.ButtonBase().Key("music-tag-"+tag).Style(
								style.Padding(px(t, 2), px(t, 8)), style.Radius(px(t, radiusTag)),
								style.BorderWidth(1), style.BorderColor(k.Line), style.Background(k.Bg),
								style.Hover(style.Background(k.Hover)), style.Pressed(style.Background(k.Pressed)),
								style.NoShrink(true),
							).Label(tag).Tooltip(i18n.T("Insert %s", tag))
							pill.Children(func() {
								ui.Text(tag).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.SingleLine(true))
							})
							pill.OnClick(func() {
								defer a.bump()
								a.insertMusicSectionTag(tag)
							})
						}
					})
					styleArea(keepTextAreaCaret(a, &a.musicLyrics, uiTextArea(usePtr(a, &a.musicLyrics)).
						Placeholder(i18n.T("[Verse]\nWrite your lyrics here\n\n[Chorus]\nSing the hook here"))).
						Key("music-lyrics").
						Label(i18n.T("Lyrics"))).
						Style(style.Grow(1), style.MinHeight(px(t, 120)))
				})
			}

			prompt := readPtr(a, &a.musicPrompt)
			ui.Show(func() bool { return strings.TrimSpace(prompt.Get()) == "" }, a.musicExampleChips)
		})
		ui.Column().Key("music-foot").Style(style.Padding(0, right, px(t, sp4), gutterL(t)), style.Gap(px(t, sp3)), style.NoShrink(true)).Children(func() {
			if tk := a.musicLastTake(); tk != nil {
				a.takePanel(tk, true, false)
			}
			if a.musicRunning {
				a.liveRegion(a.musicProgressView)
			} else if a.musicErr != "" {
				a.musicErrorView()
			}
			a.musicAttributionBar()
			a.musicBottomBar(panelShown)
		})
	})
}

// musicAttributionBar renders the clickable compliance attribution link ONLY
// when the selected model, latest or currently playing take specifies one.
func (a *app) musicAttributionBar() {
	text, url := a.musicAttribution()
	if text == "" || url == "" {
		return
	}
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("music-attribution").Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
		caption(i18n.T("Music powered by")).Style(style.TextColor(k.Text2))
		ui.Link(text, url).Key("music-attribution-link").Style(style.FontSize(px(t, fsCaption)))
	})
}

// musicProgressView shows the generation progress bar and current stage.
func (a *app) musicProgressView() {
	c := ui.Current()
	t := curTheme(c)
	a.afterSecond(a.musicStarted)
	stage := musicStageLabel(a.musicStage)
	ui.Column().Key("music-progress").Style(style.Gap(px(t, 6))).Children(func() {
		ui.ProgressBar(a.musicFrac).Label(stage)
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			ui.Text(stage).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
			caption(i18n.T("%.0f s", a.since(a.musicStarted).Seconds())).Style(style.SingleLine(true))
		})
	})
}

func musicStageLabel(stage string) string {
	switch stage {
	case "planning":
		return i18n.T("Planning musical structure…")
	case "rendering":
		return i18n.T("Rendering audio…")
	case "decoding":
		return i18n.T("Decoding 48 kHz stereo…")
	case "finalizing":
		return i18n.T("Finalising track…")
	case "aligning":
		return i18n.T("Aligning lyrics…")
	default:
		return i18n.T("Generating music…")
	}
}

// musicErrorView shows the last generation error with a Download or Accept action if applicable.
func (a *app) musicErrorView() {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Key("music-error").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		ui.Icon(icons.DangerCircle.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(style.Palette.Danger), style.NoShrink(true))
		ui.Text(a.musicErr).Style(style.TextColor(style.Palette.Danger), style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0)).Selectable()
		if e := a.musicNeedLic; e != nil {
			uiButton(i18n.T("Review licence")).Key("music-review-lic").OnClick(func() {
				defer a.bump()
				a.askMusicLicence(*e)
			})
			return
		}
		if e := a.musicNeedDL; e != nil && !a.flashUnavailable(*e) {
			m := a.model(*e)
			if m.downloading {
				caption(i18n.T("Downloading %s", modelRef(*e)))
			} else {
				secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Download")).Label(i18n.T("Download")).OnClick(func() {
					defer a.bump()
					a.download(*e)
				})
			}
		}
	})
}

// musicBottomBar renders the duration badge and the single Generate/Cancel primaryButton.
func (a *app) musicBottomBar(panelShown bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	modeLabel := i18n.T("Vocal song")
	if a.musicMode == musicModeInstrumental {
		modeLabel = i18n.T("Instrumental")
	}
	duration := readPtr(a, &a.musicDuration)
	entry := a.musicEntry()
	if !panelShown && entry.ID != "" {
		modeLabel += " · " + entry.DisplayName()
	}
	prompt, lyrics := readPtr(a, &a.musicPrompt), readPtr(a, &a.musicLyrics)
	instrumental := a.musicMode == musicModeInstrumental
	length := func() int { return flashTextLength(prompt.Get(), lyrics.Get(), instrumental) }
	unavailable := a.flashUnavailable(entry)
	overLimit := func() bool { return entry.ID == music.FlashModelID && length() > flashTextLimit }
	if unavailable {
		caption(flashUnavailableHint()).Style(style.TextColor(style.Palette.Warning))
	} else if entry.ID == music.FlashModelID {
		ui.Show(overLimit, func() { caption(flashTextHint()).Style(style.TextColor(style.Palette.Danger)) })
	}
	summary := func() string {
		text := formatMusicDuration(musicDurationFor(entry, duration.Get())) + " · " + modeLabel
		if entry.ID == music.FlashModelID {
			return fmt.Sprintf("%d/%d · %s", length(), flashTextLimit, text)
		}
		return text
	}
	ui.Row().Key("music-bar").Style(
		style.Gap(px(t, sp2)),
		style.Align(style.Center),
		style.BorderColor(k.Line),
		style.BorderWidth(1, 0, 0, 0),
		style.Padding(px(t, sp3), 0, 0),
	).Children(func() {
		ui.Text(summary).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
		if a.musicRunning {
			primaryButton(i18n.T("Cancel")).Key("music-cancel").OnClick(func() {
				defer a.bump()
				a.cancelMusic()
			})
			return
		}
		primaryButton(i18n.T("Generate")).
			Key("music-generate").
			Disabled(func() bool { return unavailable || strings.TrimSpace(prompt.Get()) == "" || overLimit() }).
			OnClick(func() {
				defer a.bump()
				a.generateMusic()
			})
	})
}

func formatMusicDuration(secs float64) string {
	s := int(secs + 0.5)
	if s >= 60 {
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	}
	return fmt.Sprintf("%d s", s)
}

// generateMusic validates inputs, checks the licence gate, and runs MusicService.Generate.
func (a *app) generateMusic() {
	if a.musicRunning || a.lib == nil || a.lib.svc.Music == nil {
		return
	}
	prompt := strings.TrimSpace(a.musicPrompt)
	if prompt == "" {
		return
	}
	e := a.musicEntry()
	a.musicErr, a.musicNeedDL, a.musicNeedLic = "", nil, nil
	if a.flashUnavailable(e) {
		a.musicErr = flashUnavailableHint()
		return
	}
	if e.ID == music.FlashModelID && flashTextLength(prompt, a.musicLyrics, a.musicMode == musicModeInstrumental) > flashTextLimit {
		a.musicErr = flashTextHint()
		return
	}
	if licence.Required(e) != nil && !licence.Covers(a.accepted, e) {
		a.askMusicLicence(e)
		return
	}

	req := services.MusicRequest{
		Prompt:        prompt,
		Lyrics:        a.musicLyrics,
		Instrumental:  a.musicMode == musicModeInstrumental,
		Language:      a.musicLang,
		Model:         e.ID,
		Duration:      a.musicDuration,
		Key:           strings.TrimSpace(a.musicKey),
		TimeSignature: a.musicTimeSig,
		Steps:         a.musicSteps,
		Normalize:     a.musicNormalize,
		AlignWords:    a.musicAlignWords && a.musicMode != musicModeInstrumental,
	}
	if req.Instrumental {
		req.Lyrics = ""
	}
	if bpm, err := strconv.Atoi(strings.TrimSpace(a.musicBPM)); err == nil && bpm > 0 {
		req.BPM = bpm
	}
	if text := strings.TrimSpace(a.musicSeed); text != "" {
		seed, err := strconv.ParseUint(text, 10, 32)
		if err != nil {
			a.musicErr = i18n.T("Use a seed between 0 and 4294967295, or leave it blank.")
			return
		}
		value := int64(seed)
		req.Seed = &value
	}

	applyMusicLimits(e, &req)
	ctx, cancel := context.WithCancel(context.Background())
	a.musicRunning = true
	a.musicCancel = cancel
	a.musicStage = "planning"
	a.musicFrac = 0
	a.musicMsg = ""
	a.musicStarted = a.now()

	svc := a.lib.svc.Music
	a.async(func() {
		tk, err := svc.Generate(ctx, req)
		cancel()
		a.post(func() {
			a.musicRunning = false
			a.musicCancel = nil
			if err != nil {
				if errors.Is(err, context.Canceled) {
					a.toast(i18n.T("Music generation cancelled"))
					return
				}
				a.musicErr = musicErrorText(err)
				if errors.Is(err, core.ErrLicenceRequired) {
					ec := e
					a.musicErr = i18n.T("Licence acceptance required before generating")
					a.musicNeedLic = &ec
				} else if errors.Is(err, core.ErrNotDownloaded) {
					ec := e
					a.musicErr = i18n.T("Not downloaded · %s", catalog.HumanSize(e.Size))
					a.musicNeedDL = &ec
				}
				return
			}
			a.musicLastID = tk.ID
			a.musicErr = ""
		})
	})
}

func (a *app) cancelMusic() {
	if a.musicCancel != nil {
		a.musicCancel()
	}
}
