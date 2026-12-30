package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// fakeMusicRunner writes a valid 48 kHz stereo WAV and records requests.
type fakeMusicRunner struct {
	reqs []music.Request
	seed int64
}

func (f *fakeMusicRunner) Generate(_ context.Context, req music.Request, onProgress func(music.Progress)) (music.Result, error) {
	f.reqs = append(f.reqs, req)
	if onProgress != nil {
		onProgress(music.Progress{Stage: "planning", Fraction: 0.25})
		onProgress(music.Progress{Stage: "rendering", Fraction: 0.65})
		onProgress(music.Progress{Stage: "decoding", Fraction: 0.90})
	}
	dur := req.Duration
	if dur <= 0 {
		dur = 1.0
	}
	// Write a short valid stereo WAV (0.5 s) so peak extraction & playback work quickly.
	const sr = 48000
	n := sr / 2
	samples := make([]float32, n*2)
	for i := 0; i < n; i++ {
		v := float32(0.1)
		if i%2 == 1 {
			v = -0.1
		}
		samples[i*2] = v
		samples[i*2+1] = v
	}
	buf := dsp.Buffer{Rate: sr, Channels: 2, Samples: samples}
	if err := wav.WriteFile(req.OutPath, buf, wav.PCM16, wav.Options{}); err != nil {
		return music.Result{}, err
	}
	seed := f.seed
	if seed == 0 {
		seed = 12345
	}
	return music.Result{
		OutPath:    req.OutPath,
		SampleRate: sr,
		Channels:   2,
		Duration:   dur,
		Seed:       &seed,
		BPM:        req.BPM,
		Key:        req.Key,
		GenSeconds: 1.2,
	}, nil
}

// newMusicTestApp creates a headless AudioSmith app wired with a fake music runner
// and locally staged ACE-Step 1.5 GGUF snapshot files.
func newMusicTestApp(t *testing.T, runner music.Runner) (*app, *ui.Tester) {
	t.Helper()
	dir := testDir(t)
	eng := newFakeEngine()
	lib := openTestLibraryWith(t, dir, libraryOptions{
		Sched: eng.host.sched,
		Async: inline,
		MusicRunner: func(services.MusicModelInfo) music.Runner {
			return runner
		},
	})
	cacheDir := useLocalModels(t, lib)
	// Also stage the explicit GGUF files required by ace-step-1.5-turbo-gguf.
	if e, ok := catalog.Builtin().ByID(catalog.DefaultMusic); ok {
		snap := filepath.Join(hub.RepoDir(cacheDir, e.Repo), "snapshots", e.Revision)
		if err := os.MkdirAll(snap, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range e.Files {
			if err := os.WriteFile(filepath.Join(snap, f.Path), []byte("gguf"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	a := newApp(eng.host, lib)
	a.router.Replace("/home")
	eng.a = a
	a.connectEngine(eng.host)
	a.autoplay = false
	a.noIntros = true
	a.startEngine()
	eng.ready()
	t.Cleanup(a.pl.Stop)
	tt := ui.NewTester(a.view, 1200, 760)
	pinTester(tt)
	return a, tt
}

func TestMusicNavigationFromHomeAndSidebar(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	tt.Frame()

	// Home page shows the Music quick-action tile.
	if !tt.HasText("Music") {
		t.Fatalf("Home lacks Music tile: %q", tt.Texts())
	}
	// Click Music tile on Home.
	if err := tt.Click("Music"); err != nil {
		t.Fatalf("click Music: %v", err)
	}
	tt.Frame()
	if got := a.router.Path(); got != "/music" {
		t.Fatalf("after Home tile click: path=%q, want /music", got)
	}
	if !tt.HasText("Style and prompt") || !tt.HasText("Vocal song") || !tt.HasText("Instrumental") {
		t.Fatalf("/music view missing expected controls: %q", tt.Texts())
	}

	// Navigate away to Studio, then click Music in the sidebar.
	a.navigate("/studio")
	tt.Frame()
	if err := tt.Click("Music"); err != nil {
		t.Fatalf("sidebar Music click: %v", err)
	}
	tt.Frame()
	if got := a.router.Path(); got != "/music" {
		t.Fatalf("after sidebar click: path=%q, want /music", got)
	}
}

func TestMusicVocalVsInstrumentalTogglesLyrics(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/music")
	tt.Frame()

	// Default mode is Vocal song: Lyrics editor is visible.
	if a.musicMode != musicModeVocal {
		t.Fatalf("default mode=%d, want vocal(0)", a.musicMode)
	}
	if !tt.HasText("Lyrics") {
		t.Fatalf("Vocal mode should show Lyrics: %q", tt.Texts())
	}

	// Switch to Instrumental: Lyrics editor hides cleanly.
	if err := tt.Click("Instrumental"); err != nil {
		t.Fatalf("click Instrumental: %v", err)
	}
	tt.Frame()
	if a.musicMode != musicModeInstrumental {
		t.Fatalf("mode=%d, want instrumental(1)", a.musicMode)
	}
	if tt.HasText("Lyrics") {
		t.Fatalf("Instrumental mode should hide Lyrics: %q", tt.Texts())
	}

	// Switch back to Vocal song: Lyrics editor returns with quick-insert section pills.
	if err := tt.Click("Vocal song"); err != nil {
		t.Fatalf("click Vocal song: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Lyrics") {
		t.Fatalf("Vocal mode should show Lyrics again: %q", tt.Texts())
	}
	if err := tt.Click("[Verse]"); err != nil {
		t.Fatalf("click [Verse] pill: %v", err)
	}
	tt.Frame()
	if err := tt.Click("[Chorus]"); err != nil {
		t.Fatalf("click [Chorus] pill: %v", err)
	}
	tt.Frame()
	if !strings.Contains(a.musicLyrics, "[Verse]") || !strings.Contains(a.musicLyrics, "[Chorus]") {
		t.Fatalf("section pills did not insert tags: lyrics=%q", a.musicLyrics)
	}
	if musicIcon.Name == isolateIcon.Name {
		t.Fatalf("musicIcon (%q) must differ from isolateIcon (%q)", musicIcon.Name, isolateIcon.Name)
	}
}

func TestMusicExampleChipsPopulatePromptAndLyrics(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/music")
	tt.Frame()

	if !tt.HasText("Lo-fi guitar BGM") || !tt.HasText("Acoustic pop vocal") {
		t.Fatalf("empty-state example chips missing: %q", tt.Texts())
	}

	// Click an instrumental chip.
	if err := tt.Click("Lo-fi guitar BGM"); err != nil {
		t.Fatalf("click lofi chip: %v", err)
	}
	tt.Frame()
	if a.musicMode != musicModeInstrumental || a.musicPrompt == "" || a.musicLyrics != "" {
		t.Fatalf("after lofi chip: mode=%d prompt=%q lyrics=%q", a.musicMode, a.musicPrompt, a.musicLyrics)
	}

	// Clear prompt to reveal chips again, then click a vocal chip.
	a.musicPrompt = ""
	a.bump()
	tt.Frame()
	if err := tt.Click("Acoustic pop vocal"); err != nil {
		t.Fatalf("click pop chip: %v", err)
	}
	tt.Frame()
	if a.musicMode != musicModeVocal || a.musicPrompt == "" || !strings.Contains(a.musicLyrics, "[Verse]") {
		t.Fatalf("after pop chip: mode=%d prompt=%q lyrics=%q", a.musicMode, a.musicPrompt, a.musicLyrics)
	}
	if a.musicLang == "" {
		t.Fatalf("vocal example chip must set musicLang, got empty")
	}

	// Switching to SFT Clear vocals without touching Advanced passes Steps=0 and Guidance=0
	// so AceStepRunner applies SFT defaults (32 steps + CFG 5.0) instead of Turbo's 8.
	if a.musicSteps != 0 {
		t.Fatalf("default musicSteps=%d, want 0 (model default)", a.musicSteps)
	}
	a.selectMusicModel("ace-step-1.5-sft-gguf")
	if a.musicModel != "ace-step-1.5-sft-gguf" {
		t.Fatalf("musicModel=%q, want ace-step-1.5-sft-gguf", a.musicModel)
	}
	if musicDefaultStepsFor(a.musicModel) != 32 {
		t.Fatalf("musicDefaultStepsFor(sft)=%d, want 32", musicDefaultStepsFor(a.musicModel))
	}
	if a.musicSteps != 0 {
		t.Fatalf("musicSteps after switching to SFT=%d, want 0", a.musicSteps)
	}
}

func TestMusicGenerateUpdatesHistoryAndAssets(t *testing.T) {
	runner := &fakeMusicRunner{seed: 777}
	a, tt := newMusicTestApp(t, runner)
	a.navigate("/music")
	a.musicPrompt = "Warm indie folk guitar with soft vocals"
	a.musicLyrics = "[Verse]\nMorning sun through the pines"
	a.musicDuration = 20
	a.bump()
	tt.Frame()

	if err := tt.Click("Generate"); err != nil {
		t.Fatalf("click Generate: %v", err)
	}
	tt.Frame()

	if len(runner.reqs) != 1 {
		t.Fatalf("runner called %d times, want 1", len(runner.reqs))
	}
	if runner.reqs[0].Prompt != "Warm indie folk guitar with soft vocals" || runner.reqs[0].Instrumental {
		t.Fatalf("unexpected request: %+v", runner.reqs[0])
	}
	takes := a.musicTakes()
	if len(takes) != 1 {
		t.Fatalf("musicTakes=%d, want 1", len(takes))
	}
	if takes[0].Origin != core.TakeMusic || takes[0].Music == nil {
		t.Fatalf("saved take not TakeMusic: %+v", takes[0])
	}
	// Latest take panel renders playback & export controls, without Studio's Revoice button.
	if !tt.HasText("Play") {
		t.Fatalf("latest music take missing Play button: %q", tt.Texts())
	}
	if tt.HasText("Another voice") {
		t.Fatalf("latest music take must not show Studio Another voice button: %q", tt.Texts())
	}

	// Switch right drawer to History tab: generated take appears there.
	panel, ok := tt.Find("Music panel")
	if !ok {
		t.Fatalf("cannot find Music panel: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: panel.X + 115, Y: panel.Y + 30})
	tt.Frame()
	if !tt.HasText("Warm indie folk guitar with soft vocals") {
		t.Fatalf("History tab missing generated track: %q", tt.Texts())
	}

	// Assets page displays the TakeMusic item under Music.
	a.navigate("/assets")
	tt.Frame()
	if !tt.HasText("Warm indie folk guitar with soft vocals") {
		t.Fatalf("Assets page missing music take: %q", tt.Texts())
	}
	foundMusicAsset := false
	for _, as := range a.assets() {
		if as.kind == assetMusic && as.tool == "/music" && as.take != nil && as.take.ID == takes[0].ID {
			foundMusicAsset = true
			break
		}
	}
	if !foundMusicAsset {
		t.Fatalf("Assets did not classify TakeMusic as assetMusic (/music)")
	}
}

func TestMusicAttributionAndLicenceGate(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/music")
	tt.Frame()

	// Default model is ACE-Step 1.5 (MIT): attribution link MUST NOT appear.
	if a.musicEntry().ID != catalog.DefaultMusic {
		t.Fatalf("default model=%q, want %q", a.musicEntry().ID, catalog.DefaultMusic)
	}
	if tt.HasText("Music powered by") || slices.Contains(tt.Texts(), "ACE Music") {
		t.Fatalf("MIT default model must not show ACE Music attribution: %q", tt.Texts())
	}

	// Selecting ace-music-v1-flash-local via the Model picker popover shows clickable
	// ACE Music attribution AND triggers the licence acceptance gate.
	def, _ := catalog.Builtin().ByID(catalog.DefaultMusic)
	ace := aceMusicEntry()
	if ace.ID == "" {
		t.Fatal("ace-music-v1-flash-local missing from catalog")
	}
	if err := tt.Click(def.DisplayName()); err != nil {
		t.Fatalf("open Music model picker: %v", err)
	}
	tt.Frame()
	if err := tt.Click(ace.DisplayName()); err != nil {
		t.Fatalf("click ACE Music model option: %v", err)
	}
	tt.Frame()

	if !a.licenceOpen || a.licenceEntry.ID != ace.ID {
		t.Fatalf("selecting ACE-Music-V1-Flash did not open licence gate: open=%v entry=%q", a.licenceOpen, a.licenceEntry.ID)
	}
	// Dismiss licence dialog to inspect the music canvas attribution bar.
	a.licenceOpen = false
	a.bump()
	tt.Frame()
	if !tt.HasText("Music powered by") || !slices.Contains(tt.Texts(), "ACE Music") {
		t.Fatalf("ACE-Music-V1-Flash must show clickable ACE Music attribution: %q", tt.Texts())
	}

	// Switching back to ACE-Step 1.5 hides the attribution bar again.
	if err := tt.Click(ace.DisplayName()); err != nil {
		t.Fatalf("reopen Music model picker: %v", err)
	}
	tt.Frame()
	if err := tt.Click(def.DisplayName()); err != nil {
		t.Fatalf("click default model option: %v", err)
	}
	tt.Frame()
	if tt.HasText("Music powered by") {
		t.Fatalf("switching back to ACE-Step 1.5 should hide attribution: %q", tt.Texts())
	}
}

func TestSettingsModelsMusicTabAndConnectorCard(t *testing.T) {
	// Spin up a local fake ACE-Music HTTP server to test live connector probing.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/identity":
			_ = json.NewEncoder(w).Encode(map[string]any{"service": "acemusic", "version": "1.0"})
		case "/api/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"readiness": "ready", "backend": "ggml"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.updateSettings(func(s *settings.Settings) { s.Music.ACEMusicURL = srv.URL })
	a.aceMusicURLDraft = srv.URL

	openModels(a)
	tt.Frame()

	// Models page shows Music filter tab.
	hasMusicTab := false
	for _, txt := range tt.Texts() {
		if strings.HasPrefix(txt, "Music") {
			hasMusicTab = true
			break
		}
	}
	if !hasMusicTab {
		t.Fatalf("Settings -> Models missing Music tab: %q", tt.Texts())
	}

	// Switch to Music tab: shows ACE-Step 1.5 card and ACE-Music-V1-Flash connector card.
	a.modelsKind = modelKindMusic
	a.bump()
	tt.Frame()

	def, _ := catalog.Builtin().ByID(catalog.DefaultMusic)
	ace := aceMusicEntry()
	if !tt.HasText(def.DisplayName()) {
		t.Fatalf("Music tab missing ACE-Step 1.5 card (%q): %q", def.DisplayName(), tt.Texts())
	}
	if !tt.HasText(ace.DisplayName()) || !tt.HasText("ACE Music") {
		t.Fatalf("Music tab missing ACE-Music-V1-Flash connector card: %q", tt.Texts())
	}

	// Clicking Test probes the fake loopback server and updates status to Running.
	if err := tt.Click("Test"); err != nil {
		t.Fatalf("click Test on ACE-Music connector card: %v", err)
	}
	tt.Frame()
	if !a.aceMusicStatus.Reachable || !a.aceMusicStatus.Ready {
		t.Fatalf("ACE-Music probe did not succeed: %+v", a.aceMusicStatus)
	}
	if !tt.HasText("Running") {
		t.Fatalf("connector card did not show Running: %q", tt.Texts())
	}

	// Settings -> About lists ACE Music attribution data-driven from catalog.
	a.navigate("/settings/about")
	tt.Frame()
	if !tt.HasText("ACE Music") {
		t.Fatalf("Settings -> About missing ACE Music attribution: %q", tt.Texts())
	}
}

func TestMusicVariantAndControls(t *testing.T) {
	entry, ok := catalog.Builtin().ByID("ace-step-1.5-sft-gguf")
	if !ok {
		t.Fatal("missing SFT")
	}
	take := core.Take{Model: entry.Repo, Music: &core.TakeMusicMeta{ModelID: entry.ID}}
	if e, ok := musicTakeEntry(&take); !ok || e.ID != entry.ID {
		t.Fatal("lost SFT on shared snapshot")
	}
	old := core.Take{Model: aceMusicEntry().Repo, Music: &core.TakeMusicMeta{}}
	if e, ok := musicTakeEntry(&old); !ok || !e.IsExternal() {
		t.Fatal("legacy HTTP recipe selected a local model")
	}
	seed := int64(0)
	r := services.MusicRequest{Duration: 90, Language: "zh", Steps: 32, BPM: 96, Key: "C", TimeSignature: "4", Seed: &seed}
	applyMusicLimits(catalog.Entry{ID: music.FlashModelID}, &r)
	if r.Duration != 30 || r.Steps != 0 || r.BPM != 0 || r.Key != "" || r.TimeSignature != "" || r.Language != "" || r.Seed != &seed {
		t.Fatalf("hidden Flash settings: %+v", r)
	}
}

func TestMusicModelPickerShowsShortLabels(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/music")
	a.musicPanelOpen, a.musicPanelSet = true, true
	a.musicPanelTab = musicTabSettings
	a.bump()
	tt.Frame()

	// Trigger button displays the active model's concise technical name.
	if !tt.HasText("ACE-Step 1.5 Turbo") {
		t.Fatalf("music model trigger lacks ACE-Step 1.5 Turbo: %q", tt.Texts())
	}

	// Open the music model list popover: every entry shows both friendly name and short label.
	a.musicModelOpen = true
	a.bump()
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"ACE-Step 1.5 Turbo", "ACE-Step 1.5 SFT Q8", "ACE-Music V1 Flash"} {
		if !tt.HasText(want) {
			t.Errorf("music model popover lacks %q: %q", want, tt.Texts())
		}
	}
	// Clicking by DisplayName still selects the entry.
	sft, _ := catalog.Builtin().ByID("ace-step-1.5-sft-gguf")
	if err := tt.Click(sft.DisplayName()); err != nil {
		t.Fatalf("click %q: %v", sft.DisplayName(), err)
	}
	tt.Frame()
	if a.musicModel != sft.ID {
		t.Errorf("musicModel = %q, want %q", a.musicModel, sft.ID)
	}
}
