package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/AudioSmith/internal/llm"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

var (
	_ api.Music      = (*apiBackend)(nil)
	_ api.MusicTools = (*apiBackend)(nil)
)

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
		AlignWords:    req.Align,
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
	if take.HasWords() {
		res.Aligned = true
		res.WordCount = len(take.Render.Words)
		if req.Align {
			res.Words = take.Render.Words
		}
		if req.SubtitleFormat != "" {
			al := services.TakeAlignment(take, 0, 0)
			if data, err := services.ExportAlignment(al, req.SubtitleFormat, exportTitle(take.Text)); err == nil {
				res.Subtitle = string(data)
			}
		}
	} else if req.Align {
		res.AlignWarning = takeAlignWarning(take)
		if res.AlignWarning == "" {
			if req.Instrumental || services.StripMusicLyricsTags(req.Lyrics) == "" {
				res.AlignWarning = "forced alignment skipped: no vocal lyrics"
			} else {
				res.AlignWarning = "forced alignment did not produce word timestamps"
			}
		}
	}
	return res, nil
}

func takeAlignWarning(t core.Take) string {
	if t.Render == nil {
		return ""
	}
	for _, n := range t.Render.Warnings {
		if n.Code != services.NoticeAlignSkipped {
			continue
		}
		if reason := strings.TrimSpace(n.Params["reason"]); reason != "" {
			if code := strings.TrimSpace(n.Params["code"]); code != "" {
				return code + ": " + reason
			}
			return reason
		}
		return "forced alignment was skipped"
	}
	return ""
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
			item.MaxDuration = musicDurationLimit(e)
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

func (b *apiBackend) MusicStyles(_ context.Context, q api.MusicStyleQuery) ([]api.MusicStyleJSON, error) {
	st := b.lib.settings.Get()
	stars := st.Music.StyleStars
	search := strings.ToLower(strings.TrimSpace(q.Search))
	lang := catalog.BaseLanguage(i18n.Locale())
	if lang != "zh" && lang != "ja" && lang != "es" {
		lang = "en"
	}

	var out []api.MusicStyleJSON
	appendStyle := func(item api.MusicStyleJSON) {
		if q.Instrumental != nil && item.Instrumental != *q.Instrumental {
			return
		}
		if search != "" {
			hay := strings.ToLower(strings.Join([]string{
				item.ID, item.Name, item.Prompt, item.Scene, item.Genre, item.Key, strings.Join(item.Tags, " "),
			}, " "))
			if !strings.Contains(hay, search) {
				return
			}
		}
		out = append(out, item)
	}

	for _, r := range st.Music.Recipes {
		bpm, _ := strconv.Atoi(strings.TrimSpace(r.BPM))
		appendStyle(api.MusicStyleJSON{
			ID:            r.ID,
			Name:          r.Name,
			Prompt:        r.Prompt,
			Instrumental:  r.Instrumental,
			Duration:      r.Duration,
			BPM:           bpm,
			Key:           r.Key,
			TimeSignature: r.TimeSignature,
			Custom:        true,
			Starred:       slices.Contains(stars, r.ID),
		})
	}
	for _, ex := range musicExamples() {
		r := ex.recipe(lang)
		bpm, _ := strconv.Atoi(strings.TrimSpace(r.BPM))
		var tags []string
		if ex.scene != "" {
			tags = append(tags, ex.scene)
		}
		if ex.genre != "" {
			tags = append(tags, ex.genre)
		}
		appendStyle(api.MusicStyleJSON{
			ID:            r.ID,
			Name:          r.Name,
			Prompt:        r.Prompt,
			Lyrics:        ex.lyrics[lang],
			Instrumental:  r.Instrumental,
			Duration:      r.Duration,
			BPM:           bpm,
			Key:           r.Key,
			TimeSignature: r.TimeSignature,
			Scene:         ex.scene,
			Genre:         ex.genre,
			Tags:          tags,
			Starred:       slices.Contains(stars, r.ID),
		})
	}
	return out, nil
}

func (b *apiBackend) PolishMusic(ctx context.Context, req api.MusicPolishRequest) (api.MusicPolishResult, error) {
	if b.lib == nil || b.lib.svc.Music == nil {
		return api.MusicPolishResult{}, errNoModule("Music")
	}
	opt := services.MusicPreset(req.Preset)
	if req.Resonance != nil {
		opt.Resonance = *req.Resonance
	}
	if req.DeEss != nil {
		opt.DeEss = *req.DeEss
	}
	if req.Soften != nil {
		opt.Soften = *req.Soften
	}

	var (
		p   *services.MusicPreview
		err error
	)
	if req.TakeID != "" {
		p, err = b.lib.svc.Music.Preview(ctx, b.tmp, req.TakeID, opt)
		if err != nil {
			return api.MusicPolishResult{}, notFound(err, "take", req.TakeID)
		}
	} else {
		p, err = b.lib.svc.Music.PreviewFile(ctx, b.tmp, req.Path, opt)
		if err != nil {
			return api.MusicPolishResult{}, err
		}
	}
	defer p.Close()

	beforeLUFS, beforeTP := p.Original.Integrated, p.Original.TruePeak
	if req.Normalize {
		if err := b.lib.svc.Music.NormalizePreview(ctx, p); err != nil {
			return api.MusicPolishResult{}, err
		}
	}

	res := api.MusicPolishResult{
		SourceTakeID:   req.TakeID,
		Preset:         opt.Preset,
		Normalized:     req.Normalize,
		BeforeLUFS:     beforeLUFS,
		BeforeTruePeak: beforeTP,
		AfterLUFS:      p.B.Integrated,
		AfterTruePeak:  p.B.TruePeak,
		Duration:       p.Scan.Seconds,
	}

	saveTake := req.TakeID != "" && (req.Save == nil || *req.Save)
	if saveTake {
		tk, err := b.lib.svc.Music.SavePreview(ctx, p)
		if err != nil {
			return api.MusicPolishResult{}, err
		}
		res.TakeID = tk.ID
		res.File = b.lib.svc.Music.AudioPath(tk)
		res.AudioURL = "/api/takes/" + tk.ID + "/audio"
		res.Credit = tk.Credit
		return res, nil
	}

	if err := os.MkdirAll(b.tmp, 0o700); err != nil {
		return api.MusicPolishResult{}, err
	}
	dst, err := os.CreateTemp(b.tmp, "music-polish-*.wav")
	if err != nil {
		return api.MusicPolishResult{}, err
	}
	src, err := os.Open(p.Path(false))
	if err != nil {
		dst.Close()
		os.Remove(dst.Name())
		return api.MusicPolishResult{}, err
	}
	_, copyErr := io.Copy(dst, src)
	src.Close()
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(dst.Name())
		if copyErr != nil {
			return api.MusicPolishResult{}, copyErr
		}
		return api.MusicPolishResult{}, closeErr
	}
	res.File = dst.Name()
	res.TempFile = true
	return res, nil
}

func localLLMEntryFor(st settings.Settings) catalog.Entry {
	c := catalog.Builtin()
	if id := st.LLM.LocalModel; id != "" {
		if e, ok := c.ByID(id); ok && slices.Contains(e.Tasks, catalog.TaskLLM) {
			return e
		}
	}
	e, _ := c.ByID(catalog.DefaultLLM)
	return e
}

func (b *apiBackend) AssistMusicWriting(ctx context.Context, req api.MusicWritingRequest) (api.MusicWritingResult, error) {
	e := localLLMEntryFor(b.lib.settings.Get())
	if b.router == nil || b.router.Registry == nil {
		return api.MusicWritingResult{}, fmt.Errorf("%s: %w", e.Label, core.ErrNotDownloaded)
	}
	bk, ok := b.router.Registry.Backend(localProvider)
	engine, isEngine := bk.(*llm.EngineBackend)
	if !ok || !isEngine || engine.DefaultModel != e.Repo {
		return api.MusicWritingResult{}, fmt.Errorf("%s: %w", e.Label, core.ErrNotDownloaded)
	}

	var task musicTask
	switch req.Mode {
	case "write_lyrics":
		task = writeLyrics
	case "next_section":
		task = writeSection
	case "find_rhymes":
		task = writeRhyme
	case "refine_prompt":
		task = refineStyle
	case "suggest_instruments":
		task = addInstruments
	default:
		return api.MusicWritingResult{}, errBadRequest("mode", "unsupported writing mode %q", req.Mode)
	}

	bpm := ""
	if req.BPM > 0 {
		bpm = strconv.Itoa(req.BPM)
	}
	dur := req.Duration
	if dur <= 0 {
		dur = musicDefaultDuration
	}
	comp := musicComposition{
		MusicRecipe: settings.MusicRecipe{
			Prompt:        req.Prompt,
			Instrumental:  req.Instrumental,
			Duration:      dur,
			BPM:           bpm,
			Key:           req.Key,
			TimeSignature: req.TimeSignature,
		},
		lyrics:   req.Lyrics,
		language: strings.TrimSpace(req.Language),
	}
	locale := comp.language
	if locale == "" {
		locale = i18n.Locale()
	}
	llmReq := musicWritingRequest(task, comp, req.Idea, locale)
	client := llm.Client{Backend: engine, Retry: llm.RetryPolicy{MaxAttempts: 1}}
	resp, err := client.Chat(ctx, llmReq)
	if err != nil {
		return api.MusicWritingResult{}, err
	}
	text := strings.TrimSpace(resp.Text)
	if text == "" || resp.FinishReason == llm.FinishLength || resp.FinishReason == llm.FinishFilter {
		return api.MusicWritingResult{}, fmt.Errorf("local language model did not produce a complete draft")
	}
	return api.MusicWritingResult{
		Mode:  req.Mode,
		Text:  text,
		Model: e.ID,
	}, nil
}
