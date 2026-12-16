package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/llm"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/settings"
)

func writeTestMusicWAV(t *testing.T, path string, amp float64) {
	t.Helper()
	x := dsp.New(48000, 2, 48000)
	for i := range x.Frames() {
		sec := float64(i) / 48000
		v := float32(amp * math.Sin(2*math.Pi*440*sec))
		x.Samples[2*i] = v
		x.Samples[2*i+1] = v
	}
	if err := wav.WriteFile(path, x, wav.PCM16, wav.Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestAPIMusicToolsAndProjects(t *testing.T) {
	e := newStudioEnv(t)

	// 1. list_music_models includes max_duration_seconds.
	var modelsOut struct {
		Count  int                  `json:"count"`
		Models []api.MusicModelJSON `json:"models"`
	}
	if msg := e.call(t, "list_music_models", nil, &modelsOut); msg != "" {
		t.Fatalf("list_music_models: %s", msg)
	}
	if modelsOut.Count < 3 {
		t.Fatalf("expected at least 3 music models, got %+v", modelsOut)
	}
	foundTurbo, foundFlash := false, false
	for _, m := range modelsOut.Models {
		if m.ID == "ace-step-1.5-turbo-gguf" && m.MaxDuration == musicMaxDuration {
			foundTurbo = true
		}
		if m.ID == music.FlashModelID && m.MaxDuration == 30 {
			foundFlash = true
		}
	}
	if !foundTurbo || !foundFlash {
		t.Fatalf("missing expected models/max_duration: %+v", modelsOut.Models)
	}

	// 2. list_music_styles returns built-in + custom + starred and filters properly.
	if err := e.lib.settings.Update(t.Context(), func(s *settings.Settings) {
		s.Music.Recipes = []settings.MusicRecipe{{
			ID:           "custom-jazz",
			Name:         "Midnight Jazz",
			Prompt:       "Smoky midnight jazz trio with upright bass",
			Instrumental: true,
			Duration:     40,
			BPM:          "94",
			Key:          "Bb major",
		}}
		s.Music.StyleStars = []string{"custom-jazz", "lofi"}
	}); err != nil {
		t.Fatal(err)
	}
	var stylesOut struct {
		Count  int                  `json:"count"`
		Styles []api.MusicStyleJSON `json:"styles"`
	}
	if msg := e.call(t, "list_music_styles", map[string]any{"search": "midnight", "instrumental": true}, &stylesOut); msg != "" {
		t.Fatalf("list_music_styles: %s", msg)
	}
	if stylesOut.Count != 2 || stylesOut.Styles[0].ID != "custom-jazz" || !stylesOut.Styles[0].Custom || !stylesOut.Styles[0].Starred || stylesOut.Styles[0].BPM != 94 || stylesOut.Styles[0].Key != "Bb major" || stylesOut.Styles[1].ID != "jazz" {
		t.Fatalf("stylesOut = %+v", stylesOut)
	}

	// 3. Put a music take, verify list_projects(category=music) & list_takes(kind=music).
	tk := core.Take{
		ID:           "01JTESTMUSIC01",
		File:         "01JTESTMUSIC01.wav",
		CreatedAt:    time.Now(),
		Text:         "Warm indie folk",
		Model:        "ace-step-1.5-turbo-gguf",
		Origin:       core.TakeMusic,
		SampleRate:   48000,
		AudioSeconds: 1.0,
		Credit:       "ACE Music",
		Music: &core.TakeMusicMeta{
			ModelID:      "ace-step-1.5-turbo-gguf",
			Prompt:       "Warm indie folk guitar",
			Lyrics:       "[Verse]\nGolden leaves",
			Instrumental: false,
			BPM:          96,
			Key:          "G major",
		},
	}
	writeTestMusicWAV(t, e.lib.svc.Music.AudioPath(tk), 0.08)
	if err := e.lib.store.Takes().Put(t.Context(), tk); err != nil {
		t.Fatal(err)
	}

	var projOut struct {
		Count int               `json:"count"`
		Items []api.ProjectJSON `json:"items"`
	}
	if msg := e.call(t, "list_projects", map[string]any{"category": "music"}, &projOut); msg != "" {
		t.Fatalf("list_projects(music): %s", msg)
	}
	if projOut.Count != 1 || projOut.Items[0].ID != tk.ID || projOut.Items[0].Tool != "list_takes" {
		t.Fatalf("list_projects(music) = %+v", projOut)
	}

	var takesOut struct {
		Count int `json:"count"`
		Takes []struct {
			ID     string `json:"take_id"`
			Kind   string `json:"kind"`
			Prompt string `json:"prompt"`
			BPM    int    `json:"bpm"`
			Key    string `json:"key"`
			Credit string `json:"credit"`
		} `json:"takes"`
	}
	if msg := e.call(t, "list_takes", map[string]any{"kind": "music"}, &takesOut); msg != "" {
		t.Fatalf("list_takes(music): %s", msg)
	}
	if takesOut.Count != 1 || takesOut.Takes[0].Kind != "music" || takesOut.Takes[0].Prompt != "Warm indie folk guitar" || takesOut.Takes[0].BPM != 96 || takesOut.Takes[0].Key != "G major" || takesOut.Takes[0].Credit != "ACE Music" {
		t.Fatalf("list_takes(music) = %+v", takesOut)
	}

	// 4. polish_music on take_id with normalize=true saves a new take and outputs WAV.
	type polishResp struct {
		TakeID     string  `json:"take_id"`
		Preset     string  `json:"preset"`
		Normalized bool    `json:"normalized"`
		File       string  `json:"file"`
		AudioURL   string  `json:"audio_url"`
		BeforeLUFS float64 `json:"before_lufs"`
		AfterLUFS  float64 `json:"after_lufs"`
		Credit     string  `json:"credit"`
	}
	var pout polishResp
	if msg := e.call(t, "polish_music", map[string]any{
		"take_id":   tk.ID,
		"preset":    "standard",
		"normalize": true,
		"filename":  "folk-master.wav",
	}, &pout); msg != "" {
		t.Fatalf("polish_music(take_id): %s", msg)
	}
	if pout.TakeID == "" || pout.TakeID == tk.ID || !pout.Normalized || pout.AudioURL == "" || pout.Credit != "ACE Music" {
		t.Fatalf("polish_music(take_id) = %+v", pout)
	}
	if pout.AfterLUFS <= pout.BeforeLUFS {
		t.Fatalf("expected normalize to raise quiet track LUFS: before=%.2f after=%.2f", pout.BeforeLUFS, pout.AfterLUFS)
	}
	if _, err := os.Stat(pout.File); err != nil {
		t.Fatalf("polished output missing: %v", err)
	}

	// 5. polish_music on a sandbox WAV path (without saving take).
	sandboxClip := filepath.Join(e.out, "raw-clip.wav")
	writeTestMusicWAV(t, sandboxClip, 0.1)
	var pout2 polishResp
	if msg := e.call(t, "polish_music", map[string]any{
		"path":     "raw-clip.wav",
		"preset":   "soft",
		"filename": "clip-soft.wav",
	}, &pout2); msg != "" {
		t.Fatalf("polish_music(path): %s", msg)
	}
	if pout2.TakeID != "" || pout2.Preset != "soft" || pout2.File == "" {
		t.Fatalf("polish_music(path) = %+v", pout2)
	}
	if _, err := os.Stat(pout2.File); err != nil {
		t.Fatalf("polished sandbox output missing: %v", err)
	}

	// 6. assist_music_writing: fails when local LLM is not registered, succeeds once registered.
	e.a.llmReg.Register(localProvider, nil)
	e.fails(t, "assist_music_writing", map[string]any{"mode": "refine_prompt", "prompt": "lofi beat"}, "model_not_downloaded")

	entry := localLLMEntryFor(e.lib.settings.Get())
	e.a.llmReg.Register(localProvider, &llm.EngineBackend{
		ID:           localProvider,
		DefaultModel: entry.Repo,
		Call: func(_ context.Context, _ string, _ any, _ func(string, json.RawMessage)) (json.RawMessage, error) {
			return json.Marshal(map[string]any{
				"text":          "Warm lo-fi acoustic guitar with soft Rhodes and subtle vinyl warmth",
				"finish_reason": "stop",
			})
		},
	})
	var wout api.MusicWritingResult
	if msg := e.call(t, "assist_music_writing", map[string]any{
		"mode":         "refine_prompt",
		"prompt":       "lofi beat",
		"instrumental": true,
		"language":     "en",
	}, &wout); msg != "" {
		t.Fatalf("assist_music_writing: %s", msg)
	}
	if wout.Mode != "refine_prompt" || !strings.Contains(wout.Text, "Rhodes") || wout.Model != entry.ID {
		t.Fatalf("assist_music_writing = %+v", wout)
	}
}
