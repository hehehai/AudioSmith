package main

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// musicEntry returns the currently selected TaskMusic catalogue entry.
func (a *app) musicEntry() catalog.Entry {
	if e, ok := catalog.Builtin().ByID(a.musicModel); ok && slices.Contains(e.Tasks, catalog.TaskMusic) {
		return e
	}
	if e, ok := catalog.Builtin().RecommendedForTask(catalog.TaskMusic); ok {
		return e
	}
	if all := catalog.Builtin().AllForTask(catalog.TaskMusic); len(all) > 0 {
		return all[0]
	}
	return catalog.Entry{}
}

// aceMusicEntry returns the external ACE-Music-V1-Flash catalogue entry.
func aceMusicEntry() catalog.Entry {
	e, _ := catalog.Builtin().ByID("ace-music-v1-flash-local")
	return e
}

// selectMusicModel switches the selected music model, persists the choice, and
// triggers the licence gate if the model requires acceptance.
func (a *app) selectMusicModel(id string) {
	e, ok := catalog.Builtin().ByID(id)
	if !ok || !slices.Contains(e.Tasks, catalog.TaskMusic) || a.flashUnavailable(e) {
		return
	}
	a.musicModel = e.ID
	a.musicDuration = musicDurationFor(e, a.musicDuration)
	a.musicErr, a.musicNeedDL, a.musicNeedLic = "", nil, nil
	a.updateSettings(func(s *settings.Settings) { s.Music.Model = e.ID })
	if e.IsExternal() && e.Runtime == "acemusic" {
		a.probeACEMusic(false)
	}
	if licence.Required(e) != nil && !licence.Covers(a.accepted, e) {
		a.askLicence(e, nil)
	}
}

// Takes written before modelId only identify the repository. Before local
// Flash existed all such ACE Music takes came from the external connector.
func musicTakeEntry(tk *core.Take) (catalog.Entry, bool) {
	c := catalog.Builtin()
	if tk.Music != nil && tk.Music.ModelID != "" {
		e, ok := c.ByID(tk.Music.ModelID)
		return e, ok && slices.Contains(e.Tasks, catalog.TaskMusic)
	}
	if external := aceMusicEntry(); tk.Model != "" && tk.Model == external.Repo {
		return external, true
	}
	e, ok := c.ByRepo(tk.Model)
	return e, ok && slices.Contains(e.Tasks, catalog.TaskMusic)
}

func musicDurationMin(e catalog.Entry) float64 {
	if e.ID == music.FlashModelID {
		return 1
	}
	return musicMinDuration
}

func musicDurationLimit(e catalog.Entry) float64 {
	if e.ID == music.FlashModelID {
		return 30
	}
	return musicMaxDuration
}

// Switching models preserves the user's draft but must not send hidden
// controls from a different backend to the selected runner.
func applyMusicLimits(e catalog.Entry, r *services.MusicRequest) {
	r.Duration = musicDurationFor(e, r.Duration)
	if !e.Has(catalog.CapMusicMeta) {
		r.BPM = 0
		r.Key = ""
		r.TimeSignature = ""
	}
	if !e.Has(catalog.CapSteps) {
		r.Steps = 0
	}
	if !e.Has(catalog.CapLanguage) || e.IsExternal() {
		r.Language = ""
	}
}

func musicDurationFor(e catalog.Entry, seconds float64) float64 {
	return max(musicDurationMin(e), min(seconds, musicDurationLimit(e)))
}

func (a *app) flashUnavailable(e catalog.Entry) bool {
	return e.ID == music.FlashModelID && !a.flashAvailable
}

func flashUnavailableHint() string {
	return i18n.T("On-device Flash needs Apple silicon, macOS 15 or later and an AudioSmith build with the Flash runtime.")
}

func musicErrorText(err error) string {
	switch {
	case errors.Is(err, music.ErrFlashUnavailable):
		return flashUnavailableHint()
	case errors.Is(err, music.ErrFlashMemory):
		return i18n.T("Not enough memory for Flash. You need at least 16 GB of unified memory. Close other apps and try again.")
	}
	return err.Error()
}

// Use the runner's character count, not catalog.TextLength's TTS weighting.
const flashTextLimit = 4096

func flashTextLength(prompt, lyrics string, instrumental bool) int {
	n := utf8.RuneCountInString(strings.TrimSpace(prompt))
	if !instrumental {
		n += utf8.RuneCountInString(strings.TrimSpace(lyrics))
	}
	return n
}

func flashTextHint() string {
	return i18n.T("Prompt and lyrics: %d characters maximum in total.", flashTextLimit)
}

// Keep the canonical technical labels in the catalogue and on the wire.
func modelDetailLabel(e catalog.Entry) string {
	if e.ID == music.FlashModelID {
		return i18n.T("ACE-Music V1 Flash (MLX)")
	}
	if e.Runtime == "acemusic" {
		return i18n.T("ACE-Music V1 Flash (HTTP)")
	}
	return e.Label
}

// musicAttribution returns the attribution text and URL to display in the
// compliance bar when the selected model, latest or currently playing take
// carries one (e.g. ACE-Music-V1-Flash Community License Sec 3).
func (a *app) musicAttribution() (text, url string) {
	e := a.musicEntry()
	if e.Licence.AttributionText != "" && e.Licence.AttributionURL != "" {
		return e.Licence.AttributionText, e.Licence.AttributionURL
	}
	if id := a.pl.Current(); id != "" {
		if text, url := musicTakeAttribution(a.findTake(id)); text != "" {
			return text, url
		}
	}
	return musicTakeAttribution(a.musicLastTake())
}

func musicTakeAttribution(tk *core.Take) (string, string) {
	if tk != nil && (tk.Origin == core.TakeMusic || tk.Music != nil) {
		if e, ok := musicTakeEntry(tk); ok && e.Licence.AttributionURL != "" {
			return e.Licence.AttributionText, e.Licence.AttributionURL
		}
	}
	return "", ""
}

// Licence storage is asynchronous. Never start a different model if the
// selection changed while saving the acceptance.
func (a *app) askMusicLicence(e catalog.Entry) {
	a.askLicence(e, func() {
		if a.musicEntry().ID == e.ID {
			a.generateMusic()
		}
	})
}
