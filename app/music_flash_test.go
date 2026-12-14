package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// Populate only the file names StatusIn needs. No runtime or real weights.
func stageTestFlash(t *testing.T, a *app) catalog.Entry {
	t.Helper()
	e, ok := catalog.Builtin().ByID(music.FlashModelID)
	if !ok {
		t.Fatal("missing local Flash")
	}
	root := filepath.Join(hub.RepoDir(modelCache(a.lib.settings.Get()), e.Repo), "snapshots", e.Revision)
	for _, file := range e.Files {
		path := filepath.Join(root, file.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fake"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshModel(e)
	return e
}

func TestMusicFlashUnavailable(t *testing.T) {
	runner := &fakeMusicRunner{}
	a, tt := newMusicTestApp(t, runner)
	a.flashAvailable = false
	e, _ := catalog.Builtin().ByID(music.FlashModelID)
	a.modelsKind, a.modelsFind = modelKindMusic, e.ID
	openModels(a)
	tt.Frame()
	if !tt.HasExactText(flashUnavailableHint()) || tt.HasExactText("Resume") || tt.HasExactText("Download") {
		t.Fatalf("unsupported device offered a download: %q", tt.Texts())
	}
	a.download(e)
	if a.licenceOpen || a.model(e).downloading {
		t.Fatal("download started on unsupported device")
	}
	// A saved on-device choice must not silently fall back to HTTP even with
	// the settings drawer hidden.
	a.musicModel, a.musicPrompt = e.ID, "strings"
	a.musicPanelSet, a.musicPanelOpen = true, false
	a.navigate("/music")
	a.bump()
	tt.Frame()
	if !tt.HasExactText(flashUnavailableHint()) || tt.HasExactText("Download") {
		t.Fatal(tt.Texts())
	}
	a.generateMusic()
	if len(runner.reqs) != 0 || a.musicErr != flashUnavailableHint() || a.licenceOpen {
		t.Fatal("unavailable runtime did not stop generation")
	}
}

func TestMusicFlashPickerAndReuse(t *testing.T) {
	runner := &fakeMusicRunner{}
	a, tt := newMusicTestApp(t, runner)
	a.flashAvailable = true
	local := stageTestFlash(t, a)
	a.musicDuration, a.musicPrompt = 120, "风"
	a.musicBPM, a.musicKey, a.musicTimeSig, a.musicLang, a.musicSteps = "124", "F", "3", "ja", 32
	a.navigate("/music")
	tt.Frame()
	click := func(label string) { t.Helper(); musicClick(t, tt, label); tt.Frame() }
	click(a.musicEntry().DisplayName())
	click(local.DisplayName())
	if !a.licenceOpen || a.licenceEntry.ID != local.ID || a.settings.Get().Music.Model != local.ID || a.musicDuration != 30 {
		t.Fatal("selection must persist and ask for the local licence")
	}
	click("Cancel")
	if !tt.HasExactText("Review licence") || !tt.HasExactText(flashTextHint()) || tt.HasExactText("Language") || !tt.HasExactText("1 s") || !tt.HasExactText("30 s") {
		t.Fatal(tt.Texts())
	}
	click("Advanced")
	if tt.HasExactText("BPM") || tt.HasExactText("Steps") || tt.HasExactText("Key") || tt.HasExactText("Time signature") || !tt.HasExactText("Seed") {
		t.Fatal(tt.Texts())
	}
	click("Review licence")
	click("I have read the licence and will use this model only as it allows.")
	click("Accept")
	if !licence.Covers(a.accepted, local) || len(runner.reqs) != 0 {
		t.Fatal("acceptance should not generate on its own")
	}
	a.musicLyrics = strings.Repeat("歌", 4096)
	a.bump()
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), " "), "4097/4096") {
		t.Fatal("missing combined text counter")
	}
	a.generateMusic()
	if a.musicErr != flashTextHint() || len(runner.reqs) != 0 {
		t.Fatal("over-limit text reached the runner")
	}
	click("Instrumental")
	a.musicSeed = "4294967296"
	a.generateMusic()
	if !strings.Contains(a.musicErr, "4294967295") || len(runner.reqs) != 0 {
		t.Fatal("seed out of range")
	}
	a.musicDuration, a.musicSeed = 1, "0"
	a.bump()
	tt.Frame()
	click("Generate")
	if len(runner.reqs) != 1 {
		t.Fatalf("unexpected generation count %d: %s", len(runner.reqs), a.musicErr)
	}
	r := runner.reqs[0]
	if r.Model != local.ID || r.Seed == nil || *r.Seed != 0 || r.Duration != 1 || !r.Instrumental || r.Lyrics != "" || r.Language != "" || r.Key != "" || r.BPM != 0 || r.TimeSignature != "" || r.Steps != 0 {
		t.Fatalf("unexpected Flash request: %+v", r)
	}
	source := a.musicLastTake()
	if source == nil || source.Music.ModelID != local.ID || !strings.Contains(source.Credit, "https://acemusic.ai") {
		t.Fatalf("original: %+v", source)
	}
	click("Enhance sound")
	click("Save a copy")
	copy := a.musicLastTake()
	if copy == nil || copy.ID == source.ID || copy.Music.Polish == nil || copy.Music.ModelID != local.ID || copy.Credit != source.Credit {
		t.Fatalf("polished: %+v", copy)
	}
	a.selectMusicModel(catalog.DefaultMusic)
	a.bump()
	tt.Frame()
	if !tt.HasExactText("Music powered by") || !strings.Contains(clipMeta(copy), local.DisplayName()) {
		t.Fatal("lost latest track attribution or variant")
	}
	a.reuse(copy)
	if a.musicEntry().ID != local.ID || a.musicDuration != 1 {
		t.Fatal("wrong variant on reuse")
	}
	zero := *source
	zero.Seed = 0
	a.reuseMusic(&zero)
	if a.musicSeed != "0" {
		t.Fatal("seed zero became random")
	}
	old := core.Take{Model: local.Repo, Origin: core.TakeMusic, Music: &core.TakeMusicMeta{Prompt: "legacy"}}
	a.reuseMusic(&old)
	if a.musicEntry().ID != aceMusicEntry().ID || takeModelName(&old) != aceMusicEntry().DisplayName() || a.musicDuration < 15 {
		t.Fatal("legacy HTTP take selected local Flash")
	}
}

func TestMusicFlashInputsAndErrors(t *testing.T) {
	if flashTextLength(" 月 ", "\n"+strings.Repeat("♫", 4095), false) != 4096 || flashTextLength(" 月 ", "ignored", true) != 1 {
		t.Fatal("runner and UI counts differ")
	}
	defer i18n.SetLocale(i18n.Locale())
	for _, locale := range i18n.Supported() {
		i18n.SetLocale(locale)
		for _, err := range []error{music.ErrFlashMemory, music.ErrFlashUnavailable} {
			got := musicErrorText(fmt.Errorf("stage: %w", err))
			if got == "" || strings.Contains(got, "stage:") || got == err.Error() {
				t.Errorf("%s: %q", locale, got)
			}
		}
	}
}

type musicDownloads struct {
	jobs.Scheduler
	active []jobs.Job
}

func (d *musicDownloads) List(context.Context, jobs.Filter) ([]jobs.Job, error) { return d.active, nil }
func (d *musicDownloads) Submit(_ context.Context, s jobs.Spec) (string, error) {
	id := fmt.Sprint(len(d.active) + 1)
	d.active = append(d.active, jobs.Job{ID: id, Spec: s})
	return id, nil
}

func TestMusicDownloadVariant(t *testing.T) {
	sched := &musicDownloads{}
	b := apiBackend{lib: &library{sched: sched}}
	for _, tc := range []struct{ id, job string }{{catalog.DefaultMusic, "1"}, {"ace-step-1.5-sft-gguf", "2"}, {catalog.DefaultMusic, "1"}, {"ace-step-1.5-sft-gguf", "2"}} {
		if job, err := b.DownloadModel(t.Context(), tc.id); err != nil || job != tc.job {
			t.Fatalf("%s: job=%s, %v", tc.id, job, err)
		}
	}
	if _, err := b.DownloadModel(t.Context(), aceMusicEntry().ID); !errors.Is(err, core.ErrUnsupported) {
		t.Fatal("HTTP service offered for download")
	}
	if !music.FlashAvailable() {
		if _, err := b.DownloadModel(t.Context(), music.FlashModelID); !errors.Is(err, music.ErrFlashUnavailable) {
			t.Fatal("missing Flash runtime not detected")
		}
	}
}

func TestMusicFlashModelReadiness(t *testing.T) {
	a, _ := newMusicTestApp(t, &fakeMusicRunner{})
	e := stageTestFlash(t, a)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	a.updateSettings(func(s *settings.Settings) { s.Music.ACEMusicURL = srv.URL })
	b := apiBackend{lib: a.lib}
	models, err := b.MusicModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range models {
		if m.Repo != e.Repo {
			continue
		}
		ids = append(ids, m.ID)
		if m.ID == e.ID && (!m.Downloaded || m.Ready != music.FlashAvailable()) {
			t.Fatalf("runtime vs weights: %+v", m)
		}
		if m.ID == aceMusicEntry().ID && (m.Ready || m.Downloaded || !m.External) {
			t.Fatalf("server used local files: %+v", m)
		}
	}
	if !slices.Contains(ids, e.ID) || !slices.Contains(ids, aceMusicEntry().ID) {
		t.Fatal(ids)
	}
}
