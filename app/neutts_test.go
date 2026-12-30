package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/editor"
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

func TestNeuttsReadinessAndLongformWithoutMLXEngine(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	a, _, tt := newTestApp(t)
	nt := entry(t, "neutts-mini-1")
	a.selectModel(nt)
	a.text = "Hello world"
	m := a.model(nt)
	m.known = true
	m.local.State = hub.Missing

	for _, state := range []engineState{engineStarting, engineFailed} {
		a.engState = state
		a.bump()
		tt.Frame()
		msg, warn := a.readiness(a.scriptStats())
		if !warn || !strings.Contains(msg, "not downloaded yet") {
			t.Fatalf("state=%v: readiness = (%q, %v), want not-downloaded warning", state, msg, warn)
		}
		if !tt.HasText("Download") {
			t.Fatalf("state=%v: Download button was shadowed in Studio readiness line: %q", state, tt.Texts())
		}
	}

	// Once downloaded, readiness is clear even if MLX engine failed.
	m.local.State = hub.Downloaded
	a.engState = engineFailed
	a.bump()
	tt.Frame()
	if msg, warn := a.readiness(a.scriptStats()); msg != "" || warn {
		t.Fatalf("downloaded neutts with engineFailed: readiness = (%q, %v), want empty", msg, warn)
	}
	if !a.canGenerate() {
		t.Fatal("downloaded neutts should be able to generate with engineFailed")
	}

	// Longform lfBlocker must not report MLX engine failure for NeuTTS Mini 1.
	a.navigate("/audiobook")
	p := a.lfBook
	p.doc.Model = nt.Repo
	a.setManuscript(p, "# Chapter One\n\nHello from NeuTTS.")
	a.bump()
	tt.Frame()
	if blocker := a.lfBlocker(p); strings.Contains(blocker, "engine") {
		t.Fatalf("lfBlocker should not block neutts_mini on MLX state, got %q", blocker)
	}
	// Switching back to an MLX model does block when engineFailed.
	p.doc.Model = entry(t, "kokoro-82m-bf16").Repo
	if blocker := a.lfBlocker(p); !strings.Contains(blocker, "not running") {
		t.Fatalf("lfBlocker should block MLX model when engineFailed, got %q", blocker)
	}
}

func TestNeuttsPreloadSkippedAndDisabledInQuickSwitch(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("en")

	a, eng, tt := newTestApp(t)
	a.engState = engineReady
	a.selectModel(entry(t, "neutts-mini-1"))

	// Direct preload() skips neutts_mini.
	a.preload()
	if a.job != nil || len(eng.sent) != 0 {
		t.Fatalf("preload() should skip neutts_mini: job=%+v sent=%+v", a.job, eng.sent)
	}

	// ⌘E quick switch dialog disables Preload for neutts_mini.
	a.switchOpen = true
	a.bump()
	tt.Frame()
	_ = tt.Click("Preload")
	tt.Frame()
	if a.job != nil || len(eng.sent) != 0 {
		t.Fatalf("⌘E Preload should be disabled for neutts_mini: job=%+v sent=%+v", a.job, eng.sent)
	}

	// Switching to an MLX model enables Preload in ⌘E.
	a.selectModel(entry(t, "kokoro-82m-bf16"))
	a.bump()
	tt.Frame()
	if err := tt.Click("Preload"); err != nil {
		t.Fatalf("clicking Preload for MLX model failed: %v", err)
	}
	tt.Frame()
	if a.job == nil || len(eng.sent) != 1 || eng.sent[0].Spec.Kind != proto.MethodModelsLoad {
		t.Fatalf("MLX model Preload did not submit models.load: job=%+v sent=%+v", a.job, eng.sent)
	}
}

func TestStudioFlushForQuitSavesDebouncedDraft(t *testing.T) {
	studioDeferAlways = true
	t.Cleanup(func() { studioDeferAlways = false })

	a, _, tt := newTestApp(t)
	q := make(chan func(), 64)
	a.postQueue = func(fn func()) { q <- fn }
	drain := func() {
		for {
			select {
			case fn := <-q:
				fn()
			default:
				return
			}
		}
	}

	a.text = "initial"
	a.bump()
	tt.Frame()

	// Edit in buffer -> schedules debounced autosave (not yet written).
	a.script.st.Buffer.Edit(editor.Edit{Start: len("initial"), End: len("initial"), Text: " unsaved edit"})
	tt.Frame()
	if a.script.saveTimer == nil {
		t.Fatal("expected debounced saveTimer to be armed")
	}

	// Flush on quit writes the latest Studio draft immediately and invalidates pending timer.
	a.flushForQuit()
	var d studioDraft
	if ok, err := a.lib.svc.Drafts.Load(context.Background(), studioDraftKey, &d); err != nil || !ok {
		t.Fatalf("Load studio draft after flushForQuit: ok=%v err=%v", ok, err)
	}
	if d.Text != "initial unsaved edit" {
		t.Fatalf("flushed Studio draft text = %q, want %q", d.Text, "initial unsaved edit")
	}

	// Stale timer callback (or post-quit callback) must not overwrite the flushed draft.
	a.text = "stale-after-quit"
	a.quitStart = time.Now()
	time.Sleep(studioAutosaveDelay + 50*time.Millisecond)
	drain()
	if err := a.lib.svc.Drafts.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	var after studioDraft
	if ok, err := a.lib.svc.Drafts.Load(context.Background(), studioDraftKey, &after); err != nil || !ok {
		t.Fatalf("Load studio draft after stale timer: ok=%v err=%v", ok, err)
	}
	if after.Text != "initial unsaved edit" {
		t.Fatalf("stale timer overwrote flushed draft: got %q", after.Text)
	}
}
