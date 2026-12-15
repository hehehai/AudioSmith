package main

import (
	"context"
	"slices"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/services"
)

var _ api.Music = (*apiBackend)(nil)

// musicModels describes every catalogue music model (built-in and external)
// with its current download and licence-acceptance state.
func (l *library) musicModels(ctx context.Context) ([]services.MusicModelInfo, error) {
	caches := modelCaches(l.settings.Get())
	accepted, _ := l.licences.List(ctx)
	entries := catalog.Builtin().AllForTask(catalog.TaskMusic)
	out := make([]services.MusicModelInfo, 0, len(entries))
	for _, e := range entries {
		info := services.MusicModelInfo{
			ID:              e.ID,
			Label:           e.Label,
			Name:            e.Name,
			Repo:            e.Repo,
			Runtime:         e.Runtime,
			External:        e.IsExternal(),
			DefaultURL:      e.DefaultURL,
			LicenceNeeded:   e.Licence.RequiresAcceptance && !licence.Covers(accepted, e),
			AttributionText: e.Licence.AttributionText,
			AttributionURL:  e.Licence.AttributionURL,
			Capabilities:    capNames(e),
			Recommended:     slices.Contains(e.RecommendedFor, catalog.TaskMusic),
		}
		if !e.IsExternal() {
			if loc, err := hub.StatusIn(caches, e); err == nil {
				info.Downloaded = loc.State == hub.Downloaded
				if info.Downloaded {
					info.Snapshot = loc.Snapshot
				}
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// useMusicUnloadGPU wires the engine supervisor's models.unload call as
// the memory guardrail before music generation.
func (l *library) useMusicUnloadGPU(host *engineHost) {
	l.synthMu.Lock()
	l.unloadGPU = func(ctx context.Context) error {
		if host == nil || host.sup == nil {
			return nil
		}
		_, err := host.sup.Call(ctx, proto.RoleGPU, "", proto.MethodModelsUnload, proto.UnloadParams{}, nil)
		return err
	}
	l.synthMu.Unlock()
}

// unloadIdleGPU unloads resident GPU models before music generation so 16 GB
// machines stay within memory bounds.
func (l *library) unloadIdleGPU(ctx context.Context) error {
	l.synthMu.Lock()
	fn := l.unloadGPU
	l.synthMu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx)
}

func (b *apiBackend) GenerateMusic(ctx context.Context, req api.MusicRequest) (api.MusicResult, error) {
	take, err := b.lib.svc.Music.Generate(ctx, services.MusicRequest{
		Prompt:        req.Prompt,
		Lyrics:        req.Lyrics,
		Instrumental:  req.Instrumental,
		Duration:      req.Duration,
		Language:      req.Language,
		Model:         req.Model,
		BPM:           req.BPM,
		Key:           req.Key,
		TimeSignature: req.TimeSignature,
		Seed:          req.Seed,
		Steps:         req.Steps,
		Guidance:      req.Guidance,
		ScoreABC:      req.ScoreABC,
		Normalize:     req.Normalize,
		Client:        req.Client,
	})
	if err != nil {
		return api.MusicResult{}, err
	}
	modelID := take.Model
	if e, ok := musicTakeEntry(&take); ok {
		modelID = e.ID
	}
	res := api.MusicResult{
		TakeID:     take.ID,
		Model:      modelID,
		File:       b.lib.svc.Music.AudioPath(take),
		AudioURL:   "/api/takes/" + take.ID + "/audio",
		Duration:   take.AudioSeconds,
		GenSeconds: take.GenSeconds,
		SampleRate: take.SampleRate,
		Seed:       take.Seed,
		Credit:     take.Credit,
	}
	if take.Music != nil {
		res.BPM = take.Music.BPM
		res.Key = take.Music.Key
		res.ScoreABC = take.Music.ScoreABC
	}
	return res, nil
}

func (b *apiBackend) MusicModels(ctx context.Context) ([]api.MusicModelJSON, error) {
	list, err := b.lib.svc.Music.Models(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.MusicModelJSON, 0, len(list))
	for _, m := range list {
		item := api.MusicModelJSON{
			ID:               m.ID,
			Label:            m.Label,
			DisplayName:      m.Name,
			Repo:             m.Repo,
			External:         m.External,
			DefaultURL:       m.DefaultURL,
			Downloaded:       m.Downloaded,
			AcceptanceNeeded: m.LicenceNeeded,
			AttributionText:  m.AttributionText,
			AttributionURL:   m.AttributionURL,
			Capabilities:     m.Capabilities,
			Recommended:      m.Recommended,
		}
		if e, ok := catalog.Builtin().ByID(m.ID); ok {
			item.Licence = e.Licence.ID
		}
		if m.External && m.Runtime == "acemusic" {
			st := b.lib.svc.Music.ACEMusicStatus(ctx)
			item.Reachable = st.Reachable
			item.Ready = st.Ready
		} else {
			item.Ready = m.Downloaded && (m.ID != music.FlashModelID || music.FlashAvailable())
		}
		out = append(out, item)
	}
	return out, nil
}
