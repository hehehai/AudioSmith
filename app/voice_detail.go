package main

// A voice's detail (0.5 F4; after ElevenLabs' voice panel): a panel at
// the right of Discover's and Mine's tables, beside them when the window
// is wide and a drawer over them when it is narrow (sidePanel). A panel
// rather than a page of its own (/voices/{id}): the list stays in view,
// so one can step through voices, preview them and compare, as in
// ElevenLabs; the panel scrolls on its own.
//
// From the top: the name, description and tags; a large preview; the
// hand-offs (「用于文字转语音」, 「用于故事角色」, 「为有声书朗读」, and
// for a Discover voice 「保存到我的音色」); 「试一句」, a line said with
// the voice by the model that speaks it. A saved voice then has its
// reference with the checker's grade, its settings, where it is used,
// its lock, ownership and export (voice_editor.go). 「用于配音」 is left
// out: a dub's cast picker offers every saved voice already, and a dub
// needs a video first, so there is nothing to hand over.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/gallery"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	vd "github.com/hehehai/AudioSmith/internal/voicedesign"
)

// voiceDetailW is the detail panel's width, DIPs at 100 %.
const voiceDetailW = 380

// voiceTry is a detail's 「试一句」: the line typed.
type voiceTry struct {
	text string
	set  bool // the line was given (else the voice's language's default)
}

// tryLine is the default 「试一句」 line in a language.
func tryLine(lang string) string {
	switch {
	case strings.HasPrefix(lang, "zh"):
		return "你好，这是用这个音色说的一句话。听起来怎么样？"
	case strings.HasPrefix(lang, "ja"):
		return "こんにちは。この声で話すと、こんな感じになります。"
	}
	return "Hello — this is a line in this voice. How does it sound?"
}

// detailAvatarD is the avatar of a voice's detail: as tall as the name
// and the line under it.
const detailAvatarD = 36

// detailHead is a detail's top: the avatar (or the portrait picker:
// avatar builds it), the name, a line under it, marks, ⋯ (menu), ✕; then the
// description and the tags.
func detailHead(name, sub, desc string, tags []string, avatar, marks, menu func(), close func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("detail-head").Style(s.Gap(px(t, sp3)), s.Align(s.Start)).Children(func() {
		avatar()
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 2))).Children(func() {
			ui.Text(name).Style(s.FontSize(px(t, fsTitle)), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0)).Tooltip(name).Role(ui.RoleHeading)
			if sub != "" {
				ui.Text(sub).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			}
		})
		ui.Row().Key("detail-head-actions").Style(s.Gap(px(t, 4)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			if marks != nil {
				marks()
			}
			// The row's ⋯, which the floating panel covers (#126).
			menu()
			iconButton(icons.Close, i18n.T("Close")).OnClick(func() {
				close()
			})
		})
	})
	if desc != "" {
		ui.Text(desc).Style(s.TextColor(k.Text2)).Selectable()
	}
	if len(tags) > 0 {
		ui.Row().Key("detail-tags").Style(s.Gap(px(t, 4)), s.Wrap(true)).Children(func() {
			for _, tg := range tags {
				tagChip(tg)
			}
		})
	}
}

// detailPlayer is the large preview (a voice's detail, its editor): a
// round ▶ keyed playKey and what plays, or busy with a spinner, then
// trailing (nil none: the editor's Replace / Open in Design).
func detailPlayer(key, playKey string, playing bool, title, line string, busy string, play, trailing func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key(key).Style(s.Gap(px(t, sp3)), s.Align(s.Center), s.Padding(px(t, sp3)), s.Radius(px(t, radiusCard)), s.Background(k.Subtle)).Children(func() {
		if busy != "" {
			ui.Spinner()
			caption(busy).Style(s.Grow(1), s.MinWidth(0))
			return
		}
		b := playButton(playing, true, 44)
		if !playing {
			b.Label(i18n.T("Preview voice")).Tooltip(i18n.T("Preview voice"))
		}
		if play != nil {
			b.OnClick(play)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 2))).Children(func() {
			tx := ui.Text(title).Style(s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			if playing {
				tx.Style(s.TextColor(k.AccentInk))
			}
			if line != "" {
				ui.Text(line).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.MaxLines(2), s.Ellipsis("…"), s.MinWidth(0)).Tooltip(line)
			}
		})
		if trailing != nil {
			trailing()
		}
	})
}

// detailSection is a titled part of a detail, after a hairline.
func detailSection(key, title string, fn func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.Column().Key(key).Style(s.Gap(px(t, sp2)), s.BorderColor(tok(t).Line), s.BorderWidth(1, 0, 0, 0), s.Padding(px(t, sp3), 0, 0)).Children(func() {
		ui.Text(title).Style(s.FontWeight(600)).Role(ui.RoleHeading)
		fn()
	})
}

// handoffRow is a detail's hand-offs: the primary first (nil none), then
// the others as plain buttons; they wrap.
func handoffRow(key string, primary func(), others func()) {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Key(key).Style(s.Gap(px(t, sp2)), s.Wrap(true), s.Align(s.Center)).Children(func() {
		if primary != nil {
			primary()
		}
		if others != nil {
			others()
		}
	})
}

// tryResult is a 「试一句」 job's state: progress, an error with Download,
// or the take with ▶ (and extra, beside it).
func (a *app) tryResult(key string, j *voiceJob, extra func(take *core.Take)) {
	c := ui.Current()
	t := curTheme(c)
	switch {
	case j == nil:
	case j.running():
		// Live (live.go): the job's progress makes these again.
		status := func() string { a.liveTick(); return j.status }
		ui.ProgressBar(func() float64 { a.liveTick(); return j.fraction }).Label(status)
		ui.Text(status).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2))
	case j.err != "":
		ui.Text(j.err).Style(s.FontSize(px(t, fsCaption)), s.TextColor(s.Palette.Danger)).Selectable()
		if j.needDownload != nil {
			dl := *j.needDownload
			secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Download")).Label(i18n.T("Download")).OnClick(func() {
				defer a.bump()
				a.download(dl)
			})
		}
	default:
		take := j.take
		ui.Row().Key(key+"-take").Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
			playButton(a.pl.Playing(take.ID), true, 28).OnClick(func() {
				defer a.bump()
				a.play(take)
			})
			caption(i18n.T("%.1f s · seed %d", take.AudioSeconds, take.Seed)).Style(s.SingleLine(true), s.Grow(1))
			if extra != nil {
				extra(take)
			}
		})
	}
}

// --- a Discover voice ---------------------------------------------------

// archetypeDetail is a Discover voice's detail.
func (a *app) archetypeDetail(arch gallery.Archetype) {
	c := ui.Current()
	t := c.Theme()
	g := &a.gallery
	loc := i18n.Locale()
	name := arch.Name.In(loc)
	p := archetypePreview(arch)
	playing := p.ok() && a.pl.Playing(p.id)
	saved := a.savedFrom(arch.ID)
	ui.Column().Key("arch-detail-"+arch.ID).Style(s.Padding(px(t, panelPad)), s.Gap(px(t, sp3))).Children(func() {
		kind := i18n.T("Designed voice")
		if !arch.Designed() {
			kind = i18n.T("Built-in voice")
		}
		detailHead(name, kind, arch.Description.In(loc), archetypeTags(arch, loc),
			func() {
				a.voiceOrb(voiceOrbOpts{ID: arch.ID, Name: name, Size: detailAvatarD, Playing: playing, Ambient: true})
			},
			func() {
				fav := g.favs.Has(arch.ID)
				tip := i18n.T("Add to favorites")
				if fav {
					tip = i18n.T("Remove from favorites")
				}
				iconToggle(icons.Star, fav, tip).OnClick(func() {
					defer a.bump()
					a.toggleFavorite(arch.ID)
				})
				if saved != nil {
					statusMark(icons.CheckCircle, s.Palette.Success, i18n.T("In My voices"))
				}
			},
			func() { a.archetypeMenu(arch, i18n.T("More actions for %s", name)) },
			a.dismissPanel("voice-detail"))
		line, _ := arch.PreviewLine()
		if p.ok() {
			detailPlayer("detail-player", "detail-play", playing, i18n.T("Preview"), line, "", func() { a.previewArchetype(arch) }, nil)
		}
		handoffRow("detail-handoffs", func() {
			primaryButton(i18n.T("Use in Text to speech")).Disabled(g.using).OnClick(func() {
				defer a.bump()
				a.useArchetype(arch, true)
			})
		}, func() {
			uiButton(i18n.T("Use as a story character")).Key("detail-stories").Disabled(g.using).OnClick(func() {
				defer a.bump()
				a.useArchetypeThen(arch, a.useVoiceInStories)
			})
			uiButton(i18n.T("Narrate an audiobook")).Key("detail-book").Disabled(g.using).OnClick(func() {
				defer a.bump()
				a.useArchetypeThen(arch, a.useVoiceInAudiobook)
			})
			if saved == nil {
				uiButton(i18n.T("Save to My voices")).Key("detail-save").Disabled(g.using).OnClick(func() {
					defer a.bump()
					a.saveArchetype(arch)
				})
			} else {
				ghostButton(i18n.T("Open in My voices") + " ›").OnClick(func() {
					a.openVoiceEditor(saved.ID)
					a.bump()
				})
			}
		})
		a.archetypeTry(arch)
		if arch.Designed() && arch.Persona != "" {
			detailSection("detail-persona", i18n.T("How it was designed"), func() {
				ui.Text(arch.Persona).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2)).Selectable()
				ghostButton(i18n.T("Open in Design without saving")).OnClick(func() {
					defer a.bump()
					a.designFromArchetype(arch)
				})
			})
		}
	})
}

// archetypeTry is a Discover voice's 「试一句」: a built-in speaker says
// it with its model; a designed voice with the model that designed it.
func (a *app) archetypeTry(arch gallery.Archetype) {
	c := ui.Current()
	t := curTheme(c)
	g := &a.gallery
	_, lang := arch.PreviewLine()
	if !g.try.set {
		g.try.text, g.try.set = tryLine(lang), true
	}
	e, ok := archetypeModel(arch)
	detailSection("detail-try", i18n.T("Try a line"), func() {
		if !ok {
			caption(i18n.T("No model can speak with this voice."))
			return
		}
		uiTextArea(usePtr(a, &g.try.text)).Lines(2, 4).Key("try-text").Label(i18n.T("Test phrase"))
		key := "arch:" + arch.ID
		j := a.voiceJob("try", key)
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			caption(i18n.T("Said by %s", e.DisplayName())).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
			uiButton(i18n.T("Generate")).Key("try-go").Disabled(j.running() || strings.TrimSpace(g.try.text) == "").OnClick(func() {
				defer a.bump()
				a.tryArchetype(arch)
			})
		})
		a.tryResult("try", j, nil)
	})
}

// archetypeModel is the model that speaks a Discover voice: a built-in
// speaker's, or the one that designed it.
func archetypeModel(arch gallery.Archetype) (catalog.Entry, bool) {
	if arch.Kind == gallery.KindBuiltin {
		return catalog.Builtin().ByID(arch.Model)
	}
	return catalog.Builtin().ByID(archetypeDesignModel(arch))
}

// tryArchetype says 「试一句」's line with a Discover voice, unsaved.
func (a *app) tryArchetype(arch gallery.Archetype) {
	g := &a.gallery
	e, ok := archetypeModel(arch)
	text := strings.TrimSpace(g.try.text)
	if !ok || text == "" {
		return
	}
	_, lang := arch.PreviewLine()
	tk := core.Take{Text: text, Model: e.Repo, Language: modelLanguage(e, lang)}
	if arch.Kind == gallery.KindBuiltin {
		tk.Voice = arch.Speaker
	} else {
		low, err := vd.Lower(designTarget(e), arch.Recipe(), vd.Options{Lang: designTextLang(lang)})
		if err != nil {
			a.toastWarn(err.Error())
			return
		}
		tk.Voice, tk.Seed = low.Voice, low.Seed
	}
	a.voiceGenerate("try", "arch:"+arch.ID, tk, func() { a.tryArchetype(arch) })
}

// --- playing --------------------------------------------------------------

// togglePreview plays (or stops) a preview; one plays at a time.
func (a *app) togglePreview(p voicePreview) {
	if !p.ok() {
		return
	}
	if a.pl.Playing(p.id) {
		a.pl.Stop()
		return
	}
	if err := a.pl.PlayPreview(p.id, p.data, p.path, 0); err != nil {
		a.toastWarn(err.Error())
	}
}

// previewSaved plays (or stops) a saved voice: its sample or reference,
// a built-in speaker's clip; a designed voice without a sample renders
// one first.
func (a *app) previewSaved(v *core.Voice) {
	if p := a.savedVoicePreview(v); p.ok() {
		a.togglePreview(p)
		return
	}
	a.playVoice(v)
}

// savedPlaying reports whether a saved voice's preview plays.
func (a *app) savedPlaying(v *core.Voice) bool {
	if p := a.savedVoicePreview(v); p.ok() && a.pl.Playing(p.id) {
		return true
	}
	return a.voicePlaying(v)
}
