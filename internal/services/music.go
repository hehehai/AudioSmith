package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/loudness"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/store"
)

// MusicModelInfo describes one music generation model for Music.Models and
// Music.Generate. The app populates it from catalog.Builtin().AllForTask(TaskMusic).
type MusicModelInfo struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Name            string   `json:"name"`
	Repo            string   `json:"repo"`
	Runtime         string   `json:"runtime,omitempty"` // "" = acestep.cpp, "acemusic" = ACE-Music-V1-Flash HTTP
	External        bool     `json:"external,omitempty"`
	DefaultURL      string   `json:"defaultURL,omitempty"`
	Downloaded      bool     `json:"downloaded"`
	Snapshot        string   `json:"-"` // per-entry local snapshot path when Downloaded
	LicenceNeeded   bool     `json:"licenceNeeded,omitempty"`
	AttributionText string   `json:"attributionText,omitempty"`
	AttributionURL  string   `json:"attributionURL,omitempty"`
	Capabilities    []string `json:"capabilities,omitempty"`
	Recommended     bool     `json:"recommended,omitempty"`
}

// MusicRequest describes a music generation request.
type MusicRequest struct {
	Prompt        string
	Lyrics        string
	Instrumental  bool
	Language      string
	Model         string // catalogue id, repo, or label; "" = recommended default
	Duration      float64
	BPM           int
	Key           string
	TimeSignature string
	Seed          *int64
	Steps         int
	Guidance      float64
	ScoreABC      string
	Normalize     bool
	AlignWords    bool   // align vocal lyrics after generation (off by default)
	Client        string // API/MCP client name, if any
	OnProgress    func(music.Progress)
}

// MusicProgress is published on core.Bus during music generation.
type MusicProgress struct {
	TakeID       string
	Model        string
	Stage        string
	Fraction     float64
	AudioSeconds float64
	Message      string
}

func (MusicProgress) Topic() string { return "music.progress" }

// Music coordinates music generation, licence checks, GPU memory guardrails,
// persistence to the takes library, and external ACE-Music status checks.
type Music struct {
	genSlot     chan struct{} // a local generation must not overlap another via API/MCP
	takes       store.Takes
	takeSvc     *Takes
	align       *Align
	bus         *core.Bus
	licences    core.LicenceService
	ready       func(context.Context, string) error
	modelPath   func(context.Context, string) (string, error)
	musicModels func(context.Context) ([]MusicModelInfo, error)
	aceMusicURL func() string
	runnerFn    func(MusicModelInfo) music.Runner
	unloadGPU   func(context.Context) error
	now         func() time.Time
	logf        func(string, ...any)
}

func newMusic(cfg Config) *Music {
	return &Music{
		genSlot:     make(chan struct{}, 1),
		takes:       cfg.Store.Takes(),
		bus:         cfg.Bus,
		licences:    cfg.Licences,
		ready:       cfg.Ready,
		modelPath:   cfg.ModelPath,
		musicModels: cfg.MusicModels,
		aceMusicURL: cfg.ACEMusicURL,
		runnerFn:    cfg.MusicRunner,
		unloadGPU:   cfg.UnloadGPU,
		now:         cfg.Now,
		logf:        cfg.Logf,
	}
}

// Models returns the configured music models with their local status.
func (s *Music) Models(ctx context.Context) ([]MusicModelInfo, error) {
	if s.musicModels == nil {
		return nil, nil
	}
	return s.musicModels(ctx)
}

// ACEMusicStatus probes the configured local ACE-Music-V1-Flash server.
func (s *Music) ACEMusicStatus(ctx context.Context) music.ACEMusicStatus {
	u := s.resolveACEMusicURL("")
	r := &music.ACEMusicRunner{BaseURL: u}
	st, _ := r.Health(ctx)
	return st
}

func (s *Music) resolveACEMusicURL(fallback string) string {
	if s.aceMusicURL != nil {
		if u := strings.TrimSpace(s.aceMusicURL()); u != "" {
			return u
		}
	}
	if fallback != "" {
		return fallback
	}
	return music.DefaultACEMusicURL
}

func (s *Music) runnerFor(m MusicModelInfo) music.Runner {
	if s.runnerFn != nil {
		if r := s.runnerFn(m); r != nil {
			return r
		}
	}
	if !m.External && m.ID == music.FlashModelID {
		return music.FlashRunner{}
	}
	if m.External && m.Runtime == "acemusic" {
		return &music.ACEMusicRunner{BaseURL: s.resolveACEMusicURL(m.DefaultURL)}
	}
	return &music.AceStepRunner{}
}

func (s *Music) resolveModel(ctx context.Context, name string) (MusicModelInfo, error) {
	models, err := s.Models(ctx)
	if err != nil {
		return MusicModelInfo{}, err
	}
	if len(models) == 0 {
		return MusicModelInfo{}, fmt.Errorf("music: no music models configured: %w", core.ErrUnsupported)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		for _, m := range models {
			if m.Recommended {
				return m, nil
			}
		}
		return models[0], nil
	}
	// Exact IDs and labels select a variant. For legacy repo-only requests,
	// preserve the original backend even after adding an on-device download.
	var repo *MusicModelInfo
	for i, m := range models {
		if strings.EqualFold(m.ID, name) || strings.EqualFold(m.Label, name) {
			return m, nil
		}
		if strings.EqualFold(m.Repo, name) && (repo == nil || m.Recommended || m.External) {
			repo = &models[i]
		}
	}
	if repo != nil {
		return *repo, nil
	}
	return MusicModelInfo{}, fmt.Errorf("music: unknown model %q: %w", name, core.ErrNotFound)
}

// Generate validates the request, enforces the licence gate, unloads idle
// GPU models (memory guardrail), runs the selected music runner, optionally
// normalizes loudness, and persists the resulting track as a Take.
func (s *Music) Generate(ctx context.Context, req MusicRequest) (core.Take, error) {
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Prompt == "" {
		return core.Take{}, fmt.Errorf("music: prompt is required: %w", core.ErrInvalid)
	}
	m, err := s.resolveModel(ctx, req.Model)
	if err != nil {
		return core.Take{}, err
	}

	// 1. Licence gate (blocks Community License models until accepted).
	if s.licences != nil {
		if err := s.licences.Check(ctx, m.Repo); err != nil {
			return core.Take{}, err
		}
	}

	// 2. Model availability check.
	// When MusicModels already resolved a per-entry snapshot path (important
	// when two variants share one HF repo, e.g. ACE-Step Turbo and SFT), use it
	// directly so each entry's pinned files are checked independently.
	var modelPath string
	if !m.External {
		if m.Snapshot != "" {
			modelPath = m.Snapshot
		} else {
			if !m.Downloaded {
				name := m.Name
				if name == "" {
					name = m.Label
				}
				if name == "" {
					name = m.ID
				}
				return core.Take{}, fmt.Errorf("%s: %w", name, core.ErrNotDownloaded)
			}
			if s.ready != nil {
				if err := s.ready(ctx, m.Repo); err != nil {
					return core.Take{}, err
				}
			}
			if s.modelPath != nil {
				p, err := s.modelPath(ctx, m.Repo)
				if err != nil {
					return core.Take{}, err
				}
				modelPath = p
			}
		}
	}

	slotHeld := false
	select {
	case <-ctx.Done():
		return core.Take{}, ctx.Err()
	case s.genSlot <- struct{}{}:
		slotHeld = true
		defer func() {
			if slotHeld {
				<-s.genSlot
			}
		}()
	}
	if err := ctx.Err(); err != nil {
		return core.Take{}, err
	}

	// 3. Memory guardrail: unload idle heavy GPU models before music generation.
	if s.unloadGPU != nil {
		if err := s.unloadGPU(ctx); err != nil {
			s.logf("music: unload idle GPU models: %v", err)
		}
	}

	// 4. Prepare destination inside the takes audio directory.
	createdAt := s.now()
	takeID := core.NewID(createdAt)
	fileName := takeID + ".wav"
	outPath := filepath.Join(s.takes.AudioDir(), fileName)

	onProgress := func(p music.Progress) {
		if req.OnProgress != nil {
			req.OnProgress(p)
		}
		if s.bus != nil {
			s.bus.Publish(MusicProgress{
				TakeID:       takeID,
				Model:        m.ID,
				Stage:        p.Stage,
				Fraction:     p.Fraction,
				AudioSeconds: p.AudioSeconds,
				Message:      p.Message,
			})
		}
	}

	runner := s.runnerFor(m)
	res, err := runner.Generate(ctx, music.Request{
		Model:         m.ID,
		ModelPath:     modelPath,
		Prompt:        req.Prompt,
		Lyrics:        req.Lyrics,
		Instrumental:  req.Instrumental,
		Language:      req.Language,
		Duration:      req.Duration,
		BPM:           req.BPM,
		Key:           req.Key,
		TimeSignature: req.TimeSignature,
		Seed:          req.Seed,
		Steps:         req.Steps,
		Guidance:      req.Guidance,
		ScoreABC:      req.ScoreABC,
		Stream:        true,
		OutPath:       outPath,
	}, onProgress)
	if err != nil {
		_ = os.Remove(outPath)
		return core.Take{}, err
	}

	// 5. Optional loudness normalization (-16 LUFS stereo target).
	masterPreset := ""
	if req.Normalize {
		if err := normalizeMusicWAV(outPath); err != nil {
			s.logf("music: normalize %s: %v", outPath, err)
		} else {
			masterPreset = "loudnorm-16"
		}
	}

	var fileBytes int64
	if info, err := os.Stat(outPath); err == nil {
		fileBytes = info.Size()
	}

	credit := formatMusicCredit(m.AttributionText, m.AttributionURL)
	var seed int64
	if res.Seed != nil {
		seed = *res.Seed
	} else if req.Seed != nil {
		seed = *req.Seed
	}

	take := core.Take{
		ID:        takeID,
		CreatedAt: createdAt,
		File:      fileName,
		Text:      req.Prompt,
		Model:     m.Repo,
		Language:  req.Language,
		Seed:      seed,
		Duration:  req.Duration,
		Steps:     req.Steps,
		Guidance:  req.Guidance,
		Credit:    credit,
		Origin:    core.TakeMusic,
		Client:    req.Client,
		Music: &core.TakeMusicMeta{
			ModelID:       m.ID,
			Prompt:        req.Prompt,
			Lyrics:        req.Lyrics,
			Instrumental:  req.Instrumental,
			BPM:           res.BPM,
			Key:           res.Key,
			TimeSignature: req.TimeSignature,
			ScoreABC:      res.ScoreABC,
		},
		Render: &core.TakeRender{
			Bits:     16,
			Master:   masterPreset,
			Channels: res.Channels,
			Bytes:    fileBytes,
		},
		SampleRate:   res.SampleRate,
		AudioSeconds: res.Duration,
		GenSeconds:   res.GenSeconds,
	}

	if err := s.takes.Put(ctx, take); err != nil {
		_ = os.Remove(outPath)
		return core.Take{}, err
	}
	if s.bus != nil {
		s.bus.Publish(core.TakeCreated{Take: take})
	}
	// Release the music generation slot before waiting on LaneGPU alignment so
	// another music generation is not blocked behind GPU alignment queue time.
	if slotHeld {
		<-s.genSlot
		slotHeld = false
	}
	if req.AlignWords && !req.Instrumental {
		aligned, aerr := s.alignMusicTake(ctx, take, outPath, req.Lyrics, req.Language, onProgress)
		if aerr != nil {
			return aligned, aerr
		}
		take = aligned
	}
	return take, nil
}

// List returns generated music takes, newest first. limit <= 0 returns all.
func (s *Music) List(ctx context.Context, limit int) ([]core.Take, error) {
	if limit < 0 {
		limit = 0
	}
	return s.takes.List(ctx, core.TakeQuery{Origin: core.TakeMusic, Limit: limit})
}

// Delete removes a music take and its audio file.
func (s *Music) Delete(ctx context.Context, id string) error {
	if err := s.takes.Delete(ctx, id); err != nil {
		return err
	}
	if s.bus != nil {
		s.bus.Publish(core.TakeDeleted{ID: id})
	}
	return nil
}

// AudioPath returns the absolute path of a music take's WAV file.
func (s *Music) AudioPath(t core.Take) string { return s.takes.AudioPath(t) }

func formatMusicCredit(text, url string) string {
	text = strings.TrimSpace(text)
	url = strings.TrimSpace(url)
	if text == "" {
		return ""
	}
	if url == "" {
		return text
	}
	return text + " (" + url + ")"
}

func normalizeMusicWAV(path string) error {
	buf, fm, err := wav.ReadFile(path)
	if err != nil {
		return err
	}
	norm, _ := loudness.Normalize(buf, loudness.Podcast, loudness.NormalizeOptions{})
	enc := fm.Encoding
	if enc != wav.PCM16 && enc != wav.PCM24 && enc != wav.Float32 {
		enc = wav.PCM16
	}
	return wav.WriteFile(path, norm, enc, wav.Options{})
}
