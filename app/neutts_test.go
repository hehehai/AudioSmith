package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/neutts"
	"github.com/hehehai/AudioSmith/internal/settings"
)

func TestNeuttsSynthRoutingAndModelReady(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	modelsDir := filepath.Join(dir, "models")
	missingBin := filepath.Join(dir, "missing-neutts")
	lib, err := openLibrary(dir, filepath.Join(dir, "cache"), libraryOptions{
		Neutts: neutts.New(neutts.Options{Bin: missingBin}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lib.close)
	if err := lib.settings.Update(ctx, func(s *settings.Settings) {
		s.Models.CacheDir = modelsDir
	}); err != nil {
		t.Fatal(err)
	}

	e := entry(t, "neutts-mini-1")

	// 1. Model weights not downloaded yet -> ErrNotDownloaded.
	if err := lib.modelReady(ctx, e.Repo); !errors.Is(err, core.ErrNotDownloaded) {
		t.Fatalf("expected ErrNotDownloaded, got %v", err)
	}

	// 2. Simulate downloaded model snapshot, but helper binary is still absent.
	snapDir := filepath.Join(hub.RepoDir(modelsDir, e.Repo), "snapshots", e.Revision)
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapDir, "model.gguf"), []byte("GGUF"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = lib.modelReady(ctx, e.Repo)
	var unavail errNeuttsUnavailable
	if !errors.As(err, &unavail) {
		t.Fatalf("expected errNeuttsUnavailable when helper binary missing, got %v", err)
	}

	// 3. Once the helper binary exists, modelReady succeeds even without MLX engine.
	if err := os.WriteFile(missingBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := lib.modelReady(ctx, e.Repo); err != nil {
		t.Fatalf("expected modelReady == nil when weights + helper exist, got %v", err)
	}

	// 4. synthExecutor routes neutts_mini directly to neutts executor without Swift MLX engine.
	ex := lib.synthExecutor()
	if ex == nil {
		t.Fatal("expected non-nil synthExecutor")
	}
	// Non-neutts model with no MLX engine returns engine_unavailable.
	otherParams, _ := json.Marshal(proto.SynthesizeParams{
		Model:  entry(t, "kokoro-82m-bf16").Repo,
		Text:   "Hello",
		Output: proto.Output{Path: filepath.Join(dir, "other.wav")},
	})
	_, err = ex.Run(ctx, jobs.Job{ID: "j-other", Spec: jobs.Spec{Params: otherParams}}, func(jobs.Progress) {}, nil)
	var je *jobs.Error
	if !errors.As(err, &je) || je.Code != "engine_unavailable" {
		t.Fatalf("expected engine_unavailable for non-neutts model, got %v", err)
	}

	// NeuTTS model routes to neutts executor (validates params there, not engine_unavailable).
	badOutParams, _ := json.Marshal(proto.SynthesizeParams{
		Model:  e.Repo,
		Text:   "Hello",
		Output: proto.Output{Path: "relative.wav"},
	})
	_, err = ex.Run(ctx, jobs.Job{ID: "j-neutts", Spec: jobs.Spec{Params: badOutParams}}, func(jobs.Progress) {}, nil)
	if !errors.As(err, &je) || je.Code != proto.CodeBadRequest {
		t.Fatalf("expected bad_request from neutts executor (not engine_unavailable), got %v", err)
	}
}

func TestNeuttsLicenceDialogCardAndSettings(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	a, _, tt := newTestApp(t)
	_ = useFakeHub(t, a)
	nt := entry(t, "neutts-mini-1")

	openModels(a)
	tt.Frame()
	if !tt.HasText("Fast multilingual · Mini") || !tt.HasText("Free under $1M/yr revenue") {
		t.Fatalf("Models card missing NeuTTS Mini 1 or licence label: %q", tt.Texts())
	}

	// Downloading triggers NeuTTS Open License 1.1 acceptance dialog.
	a.download(nt)
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if !a.licenceOpen || !strings.Contains(joined, "NeuTTS Open License 1.1") || !strings.Contains(joined, "$1,000,000 annual revenue") {
		t.Fatalf("licence modal missing NeuTTS terms: open=%v texts=%q", a.licenceOpen, joined)
	}

	// Accept the licence -> listed in Settings → Licences with $1M note & link.
	tt.Click("I have read the licence and will use this model only as it allows.")
	tt.Click("Accept")
	tt.Frame()
	if a.licenceOpen {
		t.Fatal("licence dialog did not close after Accept")
	}
	joined = strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "NeuTTS Open License 1.1") || !strings.Contains(joined, "Read the licence") {
		t.Fatalf("Settings -> Licences missing NeuTTS acceptance or link: %q", joined)
	}
}

func TestStudioCanGenerateNeuttsWithoutMLXEngine(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.engState = engineStarting
	a.text = "Hello world"

	a.selectModel(entry(t, "kokoro-82m-bf16"))
	if a.canGenerate() {
		t.Fatal("non-neutts model should require MLX engineReady")
	}

	a.selectModel(entry(t, "neutts-mini-1"))
	if !a.canGenerate() {
		t.Fatal("neutts-mini-1 should be allowed to generate without Swift MLX engineReady")
	}
}

func TestNeuttsPresetAutoLanguageAndLocaleVoice(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	cases := []struct {
		locale    string
		wantVoice string
	}{
		{"zh-Hans", "lin"},
		{"ja", "haruka"},
		{"es", "javier"},
		{"en", "arthur"},
	}
	for _, tc := range cases {
		a, _, _ := newTestApp(t)
		i18n.SetLocale(tc.locale)
		a.selectModel(entry(t, "neutts-mini-1"))
		if a.language != "" {
			t.Errorf("locale %s: language = %q, want empty (auto-detect)", tc.locale, a.language)
		}
		if a.voice != tc.wantVoice {
			t.Errorf("locale %s: voice = %q, want %q", tc.locale, a.voice, tc.wantVoice)
		}
	}
}
