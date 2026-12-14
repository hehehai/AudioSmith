package main

import (
	"slices"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/licence"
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
	if !ok {
		return
	}
	a.musicModel = e.ID
	a.musicDuration = max(musicDurationMin(e), min(a.musicDuration, musicDurationLimit(e)))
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
	if e.ID == "ace-music-v1-flash-mlx" {
		return 1
	}
	return musicMinDuration
}

func musicDurationLimit(e catalog.Entry) float64 {
	if e.ID == "ace-music-v1-flash-mlx" {
		return 30
	}
	return musicMaxDuration
}

// Switching models preserves the user's draft but must not send hidden
// controls from a different backend to the selected runner.
func applyMusicLimits(e catalog.Entry, r *services.MusicRequest) {
	r.Duration = max(musicDurationMin(e), min(r.Duration, musicDurationLimit(e)))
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
