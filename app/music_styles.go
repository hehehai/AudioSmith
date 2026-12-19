package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/settings"
)

type musicStyleBook struct {
	open               bool
	name, scene, genre string
	starred            bool
	deleting           string
	previewID          string
	undo               *musicEdit
}

// Only the fields a writing action can change. In particular, never apply a
// model, seed, steps or normalisation preference with an arrangement.
type musicComposition struct {
	settings.MusicRecipe
	lyrics, language string
}
type musicEdit struct{ before, after musicComposition }

func (a *app) composition() musicComposition {
	return musicComposition{
		MusicRecipe: settings.MusicRecipe{
			Prompt: a.musicPrompt, BPM: a.musicBPM, Instrumental: a.musicMode == musicModeInstrumental,
			Duration: a.musicDuration, Key: a.musicKey, TimeSignature: a.musicTimeSig,
		},
		lyrics: a.musicLyrics, language: a.musicLang,
	}
}
func (a *app) setComposition(m musicComposition) {
	a.musicPrompt, a.musicBPM, a.musicDuration = m.Prompt, m.BPM, a.musicStyleDuration(m.Duration)
	a.musicKey, a.musicTimeSig = m.Key, m.TimeSignature
	a.musicMode = musicModeVocal
	if m.Instrumental {
		a.musicMode = musicModeInstrumental
	}
	a.musicLyrics, a.musicLang = m.lyrics, m.language
}

func (a *app) musicStyleDuration(seconds float64) float64 {
	return musicDurationFor(a.musicEntry(), seconds)
}

func (a *app) applyMusicStyle(r settings.MusicRecipe, sample string) {
	if a.musicRunning {
		return
	}
	before := a.composition()
	m := before
	m.MusicRecipe = r
	// Instrumental mode hides the lyrics but must never erase them. A vocal
	// example can seed a blank sheet only in its supported languages.
	if !r.Instrumental && m.lyrics == "" && sample != "" && (m.language == "" || a.musicLang == a.musicExampleLang()) {
		m.lyrics, m.language = sample, a.musicExampleLang()
	}
	a.setComposition(m)
	a.musicStyles.undo = &musicEdit{before, a.composition()}
	a.musicStyles.open = false
	a.bump()
}

func (a *app) musicPromptHeading() {
	t := curTheme(ui.Current())
	book := &a.musicStyles
	ui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(px(t, sp1))).Children(func() {
		truncText(i18n.T("Style and prompt")).Style(style.FontWeight(600), style.TextColor(tok(t).Text), style.Grow(1))
		if edit := book.undo; edit != nil && edit.after == a.composition() {
			// While typing only the input signals change; never undo over newer edits.
			prompt, lyrics := readPtr(a, &a.musicPrompt), readPtr(a, &a.musicLyrics)
			iconButton(icons.UndoLeft, i18n.T("Undo suggestion")).Key("music-undo").Disabled(func() bool {
				return a.musicRunning || prompt.Get() != edit.after.Prompt || lyrics.Get() != edit.after.lyrics
			}).OnClick(func() {
				if !a.musicRunning && a.composition() == edit.after {
					a.setComposition(edit.before)
					book.undo = nil
					a.bump()
				}
			})
		}
		title := i18n.T("Style library")
		ghostIconButton(icons.Vinyl, title).Label(title).Key("music-styles").Disabled(a.musicRunning).OnClick(func() {
			book.open, book.deleting = true, ""
			book.scene, book.genre, book.starred = "", "", false
			a.scrollState("music-book-body").ScrollTo(0, 0)
			a.bump()
		})
		a.musicWriterButton()
	})
}

func (a *app) saveMusicStyle() {
	b := &a.musicStyles
	name := strings.TrimSpace(b.name)
	if name == "" || strings.TrimSpace(a.musicPrompt) == "" || a.musicRunning {
		return
	}
	r := a.composition().MusicRecipe
	r.Name, r.ID = name, core.NewID(a.now())
	b.name, b.genre, b.scene, b.starred, b.deleting = "", "", "", false, ""
	a.scrollState("music-book-body").ScrollTo(0, 0)
	a.updateSettings(func(s *settings.Settings) { s.Music.Recipes = append([]settings.MusicRecipe{r}, s.Music.Recipes...) })
}

func (a *app) musicStyleLibrary() {
	b := &a.musicStyles
	open := usePtr(a, &b.open)
	ui.Watch(open.Get, func(on, was bool) {
		if was && !on && b.previewID != "" {
			if a.pl.Current() == b.previewID {
				a.pl.Stop()
			}
			b.previewID = ""
		}
	})
	dialogFrameDynamic("music-book", open, func() (string, string) {
		return i18n.T("Style library"), i18n.T("Choose a style to apply it. Your lyrics and model stay unchanged.")
	}, func(t *ui.Theme) float32 { return px(t, 600) }, func() {
		t := curTheme(ui.Current())
		examples := musicExamples()
		var scenes, genres []string
		for _, ex := range examples {
			if !slices.Contains(scenes, ex.scene) {
				scenes = append(scenes, ex.scene)
			}
			if !slices.Contains(genres, ex.genre) {
				genres = append(genres, ex.genre)
			}
		}
		ui.Row().Style(style.Wrap(true), style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			a.musicStyleFilter(i18n.T("Scene"), &b.scene, scenes)
			a.musicStyleFilter(i18n.T("Genre"), &b.genre, genres)
			ui.Box().Style(style.Grow(1))
			ui.Checkbox(usePtr(a, &b.starred), i18n.T("Favorites")).Key("music-book-stars")
		})
		count := 0
		show := func(r settings.MusicRecipe, lyrics string, custom bool) {
			fav := slices.Contains(a.prefs.Music.StyleStars, r.ID)
			if b.starred && !fav {
				return
			}
			a.musicStyleRow(r, lyrics, custom, fav)
			count++
		}
		if b.scene == "" && b.genre == "" {
			for _, r := range a.prefs.Music.Recipes {
				show(r, "", true)
			}
		}
		lang := a.musicExampleLang()
		for _, ex := range examples {
			if (b.scene == "" || b.scene == ex.scene) && (b.genre == "" || b.genre == ex.genre) {
				show(ex.recipe(lang), ex.lyrics[lang], false)
			}
		}
		if count == 0 {
			caption(i18n.T("No styles match these filters."))
		}
	}, func() {
		if strings.TrimSpace(a.musicPrompt) == "" {
			caption(i18n.T("Write a prompt to save your own recipe."))
			return
		}
		name := usePtr(a, &b.name)
		keepTextInputCaret(a, &b.name, uiTextInput(name).Placeholder(i18n.T("Recipe name"))).Key("music-book-name").Label(i18n.T("Recipe name")).Style(style.Grow(1), style.MinWidth(0))
		uiButton(i18n.T("Save recipe")).Key("music-book-save").Tooltip(i18n.T("Save the prompt, mode, duration, tempo, key and metre without lyrics.")).Disabled(func() bool { return a.musicRunning || strings.TrimSpace(name.Get()) == "" }).OnClick(a.saveMusicStyle)
	})
}

func (a *app) musicStyleFilter(title string, selected *string, choices []string) {
	label := title
	if *selected != "" {
		label = *selected
	}
	dropText(label, *selected != "").Label(title).Menu(func(menu *ui.Menu) {
		for _, option := range append([]string{""}, choices...) {
			text := option
			if text == "" {
				text = i18n.T("Any")
			}
			menu.Item(text).Checked(option == *selected).OnClick(func() { *selected = option; a.musicStyles.deleting = ""; a.bump() })
		}
	})
}

func (a *app) musicStyleRow(r settings.MusicRecipe, sample string, custom, fav bool) {
	t := curTheme(ui.Current())
	k := tok(t)
	b := &a.musicStyles
	ui.Row().Key("music-style-"+r.ID).Style(style.Align(style.Center), style.Gap(px(t, sp1))).Children(func() {
		card := ghostBase().Style(style.Align(style.Center), style.Grow(1), style.MinWidth(0), style.Gap(px(t, sp3)), style.Padding(px(t, sp1))).Label(i18n.T("Apply %s", r.Name)).Tooltip(r.Prompt).Disabled(a.musicRunning)
		card.Children(func() {
			musicCover(r.ID, 52)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2))).Children(func() {
				truncText(r.Name).Style(style.FontWeight(600))
				mode := i18n.T("Vocal song")
				if r.Instrumental {
					mode = i18n.T("Instrumental")
				}
				meta := []string{mode, formatMusicDuration(a.musicStyleDuration(r.Duration))}
				if r.BPM != "" {
					meta = append(meta, r.BPM+" "+i18n.T("BPM"))
				}
				if r.Key != "" {
					meta = append(meta, r.Key)
				}
				caption(strings.Join(meta, " · ")).Style(style.SingleLine(true), style.Ellipsis("…"))
				caption(r.Prompt).Style(style.SingleLine(true), style.Ellipsis("…"), style.TextColor(k.Text2))
			})
		})
		card.OnClick(func() { a.applyMusicStyle(r, sample) })
		if b.deleting == r.ID && custom {
			uiButton(i18n.T("Delete")).OnClick(func() {
				b.deleting = ""
				a.updateSettings(func(s *settings.Settings) {
					s.Music.Recipes = slices.DeleteFunc(s.Music.Recipes, func(recipe settings.MusicRecipe) bool { return recipe.ID == r.ID })
					unstarMusicStyle(s, r.ID)
				})
			})
			iconButton(icons.Close, i18n.T("Cancel")).OnClick(func() { b.deleting = ""; a.bump() })
			return
		}
		if tk := a.musicStyleTake(r); tk != nil {
			ic, label := icons.Play, i18n.T("Play my track")
			if a.pl.Playing(tk.ID) {
				ic, label = icons.Pause, i18n.T("Pause")
			}
			ui.Dynamic(func() {
				narrow := ui.Current().Size().Get().Width < px(t, 560)
				labelOrIcon(ic, label, narrow).OnClick(func() { b.previewID = tk.ID; a.play(tk); a.bump() })
			})
		}
		tip := i18n.T("Favorite %s", r.Name)
		ic := icons.Star
		if fav {
			ic.Linear = ic.Bold
			tip = i18n.T("Unfavorite %s", r.Name)
		}
		iconButton(ic, tip).OnClick(func() {
			a.updateSettings(func(s *settings.Settings) {
				unstarMusicStyle(s, r.ID)
				if !fav {
					s.Music.StyleStars = append(s.Music.StyleStars, r.ID)
				}
			})
		})
		if custom {
			iconButton(icons.TrashBinMinimalistic, i18n.T("Delete recipe")).OnClick(func() { b.deleting = r.ID; a.bump() })
		}
	})
}
func unstarMusicStyle(s *settings.Settings, id string) {
	s.Music.StyleStars = slices.DeleteFunc(s.Music.StyleStars, func(star string) bool { return star == id })
}

// Nothing is bundled or synthesised as a preview. Identify a matching local
// recording as the user's own track, not a reference rendition of the style.
func (a *app) musicStyleTake(r settings.MusicRecipe) *core.Take {
	for i := range a.takes {
		tk := &a.takes[i]
		if m := tk.Music; tk.Origin == core.TakeMusic && m != nil && tk.File != "" && tk.AudioSeconds > 0 && tk.Credit == "" && m.Instrumental == r.Instrumental && m.Prompt == strings.TrimSpace(r.Prompt) {
			return tk
		}
	}
	return nil
}
