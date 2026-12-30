package main

// The domain library (openTakeStore / openLibrary): SQLite store, bus,
// settings, licence gate, job scheduler, downloader and services.

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/hehehai/AudioSmith/internal/audio"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/family"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/neutts"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
	"github.com/hehehai/AudioSmith/internal/voicevox"
)

// peakCount is how many peaks a waveform draws.
const peakCount = 160

// library is the app's domain, opened once by main (openTakeStore): the
// SQLite store and the bus, the settings and the licence gate kept in it,
// the job scheduler over its jobs table, the model downloader the
// settings configure, and the services over all of them. The UI areas
// reach the domain through it; everything in it is goroutine-safe.
type library struct {
	store    *sqlitestore.Store
	bus      *core.Bus
	settings *settings.Store
	licences *licence.Gate
	sched    jobs.Scheduler
	svc      *services.Services
	peaks    audio.PeakCache
	// peakSlots bounds concurrent waveform decodes for imported alignment files.
	peakSlots chan struct{}

	hubMu  sync.Mutex
	hubCli *hub.Client    // for the current settings; nil until needed
	fam    *family.Family // claims what downloads finish (family_app.go); nil in tests
	keys   *family.Keys   // own and shared API keys, HF token (family_keys.go); nil in tests
	// keyGone ends a key whose shared copy was deleted (family_keys_gone.go).
	keyGone func(keySlot)

	synthMu sync.Mutex
	synth   func() jobs.Executor // the engine's tts.synthesize, for renders (useEngine)
	// engineFn is the engine's executor of other gpu methods, for renders
	// that align or check what they made (useEngine).
	engineFn  func(method string) jobs.Executor
	unloadGPU func(context.Context) error // memory guardrail before music generation
	encode    func() jobs.Executor        // M3: the engine's media.encode, for M4B books (useEncoder, longform.go)

	wm watermarkState // watermark_app.go (thread #14)

	vv        *voicevox.Manager      // VOICEVOX / AivisSpeech (voicevox_app.go, thread #171)
	vvChanged atomic.Pointer[func()] // redraws when vv learns something

	neutts *neutts.Manager // NeuTTS Mini 1 standalone helper (internal/neutts)
}

// libraryOptions adjust openLibrary for tests.
type libraryOptions struct {
	// Sched replaces the job scheduler (tests drive a fake); nil makes the
	// real one over the store's jobs table.
	Sched jobs.Scheduler
	// Async runs the services' background work; nil = goroutines.
	Async func(func())
	// MusicRunner replaces the music runner in tests; nil = default runners.
	MusicRunner func(services.MusicModelInfo) music.Runner
	// Resources is the app's Resources directory (Contents/Resources or repo resources/).
	Resources string
	// Neutts overrides the NeuTTS helper manager in tests; nil creates the default one.
	Neutts *neutts.Manager
}

// openLibrary opens the store in dataDir (migrating it, and importing the
// MVP's history.json the first time), then the domain over it (see
// library). Peaks are cached in cacheDir/peaks. Executors that need the
// engine are registered later (connectEngine), and the scheduler starts
// when the engine does (startEngine).
func openLibrary(dataDir, cacheDir string, opts ...libraryOptions) (*library, error) {
	var o libraryOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	ctx := context.Background()
	st, err := sqlitestore.Open(ctx, dataDir)
	if err != nil {
		return nil, err
	}
	if n, err := st.ImportHistoryJSON(ctx); err != nil {
		log.Printf("history.json: %v", err) // tried again at the next start
	} else if n > 0 {
		log.Printf("history.json: imported %d takes", n)
	}
	go cleanLeftovers(dataDir, cacheDir) // writes a crash or a quit cut short (audit A13, #101 L3, code review 1102 M2)
	bus := core.NewBus()
	logJobFailures(bus)
	l := &library{
		store:     st,
		bus:       bus,
		peaks:     audio.PeakCache{Dir: filepath.Join(cacheDir, "peaks"), N: peakCount},
		peakSlots: make(chan struct{}, 2),
	}
	l.vv = l.newCharacterEngines(cacheDir)
	if o.Neutts != nil {
		l.neutts = o.Neutts
	} else {
		l.neutts = neutts.New(neutts.Options{
			Resources: o.Resources,
			CacheDir:  filepath.Join(dataDir, "neutts-voices"),
			ModelPath: l.modelSnapshot,
			Logf:      log.Printf,
		})
	}
	l.settings, err = settings.Open(ctx, st.Documents(), func(ev settings.Changed) { bus.Publish(ev) })
	if err != nil {
		log.Printf("settings: %v", err) // the defaults, until the next change saves them
	}
	core.On(bus, func(ev settings.Changed) {
		m, n := ev.Old.Models, ev.New.Models
		if !slices.Equal(m.Endpoints, n.Endpoints) || m.CacheDir != n.CacheDir || m.MovingTo != n.MovingTo || m.Proxy != n.Proxy {
			l.resetHub()
		}
	})
	l.licences = licence.New(st.Licences(), nil, bus)
	l.sched = o.Sched
	if l.sched == nil {
		l.sched = jobs.New(jobs.Options{
			Store:   st.Jobs(),
			Publish: func(u jobs.Updated) { bus.Publish(u) },
			NewID:   func() string { return core.NewID(time.Now()) },
			// A full disk is disk_full, not internal (code review 1102 M4).
			ClassifyError: services.DiskFullJob,
		})
	}
	l.sched.Register(hub.KindDownload, hub.DownloadExecutor(
		func() hub.Downloader { return l.hub() },
		func(p hub.Progress) { bus.Publish(hub.DownloadProgress{Progress: p}) }))
	l.svc = services.New(services.Config{
		Store: st, Bus: bus, Scheduler: l.sched, Licences: l.licences,
		Ready: l.modelReady, Async: o.Async,
		Synth:       l.synthExecutor,
		ModelPath:   l.modelSnapshot,
		Models:      modelInfo,
		Replace:     replaceRemovedTake, // models_removed.go
		CacheDir:    cacheDir,
		KeepTakes:   func() int { return l.settings.Get().Studio.KeepTakes },
		Encode:      l.encodeExecutor,  // M3: longform.go
		Watermark:   l.watermarkRender, // watermark_app.go (thread #14)
		Engine:      l.engineExecutor,
		Aligner:     modelRepo(catalog.DefaultAlign),
		Recognizer:  modelRepo(catalog.DefaultSTT),
		Credit:      l.takeCredit, // voicevox_app.go
		MusicModels: l.musicModels,
		ACEMusicURL: func() string { return l.settings.Get().Music.URL() },
		MusicRunner: o.MusicRunner,
		UnloadGPU:   l.unloadIdleGPU,
	})
	async := o.Async
	if async == nil {
		async = func(fn func()) { go fn() }
	}
	core.On(bus, func(ev settings.Changed) {
		if n := ev.New.Studio.KeepTakes; n > 0 && (ev.Old.Studio.KeepTakes == 0 || n < ev.Old.Studio.KeepTakes) {
			async(func() {
				if _, err := l.svc.Render.Prune(context.Background()); err != nil {
					log.Printf("history: %v", err)
				}
			})
		}
	})
	return l, nil
}

// capNames are a catalogue entry's capabilities as the services name them.
func capNames(e catalog.Entry) []string {
	caps := make([]string, len(e.Capabilities))
	for i, c := range e.Capabilities {
		caps[i] = string(c)
	}
	return caps
}

// modelInfo describes a model to the services: its render traits (by
// family), pinned revision, and the languages of its language values and
// voices.
func modelInfo(repo string) services.ModelInfo {
	e := entryFor(repo)
	caps := capNames(e)
	info := services.ModelInfo{Traits: services.TraitsFor(e.Family, caps).WithCatalog(e.MaxChars, e.NonVerbal), ID: e.ID, Revision: e.Revision,
		Languages: map[string]string{}, VoiceLanguages: map[string]string{}}
	info.NeedsReference = e.NeedsReference
	if e.ID != "custom" {
		info.Label = e.Label
	}
	for _, l := range e.Languages {
		if l.Value != "" {
			info.Languages[l.Value] = l.Code
		}
	}
	for _, v := range e.Voices {
		if v.Language != "" {
			info.VoiceLanguages[v.ID] = v.Language
		}
	}
	info.Defaults = presetDefaults(e)
	return info
}

// presetDefaults are entry e's recommended parameters per workflow (the
// catalogue's presets), as the services take them.
func presetDefaults(e catalog.Entry) map[string]services.ParamDefaults {
	p, ok := catalog.PresetFor(e.ID)
	if !ok {
		return nil
	}
	f := func(v *float64) float64 {
		if v == nil {
			return 0
		}
		return *v
	}
	conv := func(pp catalog.Params) services.ParamDefaults {
		d := services.ParamDefaults{Temperature: f(pp.Temperature), TopP: f(pp.TopP), Guidance: f(pp.Guidance)}
		if pp.Steps != nil {
			d.Steps = *pp.Steps
		}
		return d
	}
	out := map[string]services.ParamDefaults{"": conv(p.ParamsFor(catalog.WorkflowStudio))}
	for _, w := range []catalog.Workflow{catalog.WorkflowStory, catalog.WorkflowAudiobook, catalog.WorkflowDub} {
		out[string(w)] = conv(p.ParamsFor(w))
	}
	return out
}

// hubToken finds the HF token for downloads (tests replace it); shared
// reads the family's shared token (nil = none: family_keys.go).
var hubToken = func(shared func() (string, error)) string {
	t, _ := hub.TokenFrom(shared, hub.DefaultKeychain)
	return t
}

// modelCache is the model folder of the settings: AudioSmith's own, or
// the family's while it follows it (written into Models.CacheDir by
// family.Shared) (spec §7.1);
// else the family's library (hub.CacheDir, spec v1.0.9).
func modelCache(s settings.Settings) string {
	if s.Models.CacheDir != "" {
		return s.Models.CacheDir
	}
	return hub.CacheDir()
}

// modelCaches are the folders models are looked for in: the model folder,
// then the target of a move that did not finish (#101 M2).
func modelCaches(s settings.Settings) []string {
	dirs := []string{modelCache(s)}
	if to := s.Models.MovingTo; to != "" && filepath.Clean(to) != filepath.Clean(dirs[0]) {
		dirs = append(dirs, to)
	}
	return dirs
}

// hub is the downloader for the current settings (folder, endpoints, proxy).
func (l *library) hub() *hub.Client {
	l.hubMu.Lock()
	defer l.hubMu.Unlock()
	if l.hubCli == nil {
		s := l.settings.Get()
		m := s.Models
		o := hub.Options{CacheDir: modelCache(s), AlsoIn: modelCaches(s)[1:], Endpoints: downloadEndpoints(s), Proxy: m.Proxy, Token: func() string { return hubToken(l.sharedHFToken()) }}
		l.familyOptions(&o)
		l.hubCli = hub.New(o)
	}
	return l.hubCli
}

// resetHub makes the next download use the settings as they are now;
// downloads running keep their client.
func (l *library) resetHub() {
	l.hubMu.Lock()
	l.hubCli = nil
	l.hubMu.Unlock()
}

// entryFor is the catalogue entry of a repo (a removed model's
// replacement: models_removed.go), or a custom entry for it.
func entryFor(repo string) catalog.Entry {
	if e, ok := catalog.Builtin().ByRepo(repo); ok {
		return e
	}
	if e, _, ok := replaceRemovedAny(repo); ok {
		return e
	}
	return catalog.Custom(repo)
}

// modelSnapshot is the local snapshot directory of a model, or an error
// wrapping core.ErrNotDownloaded. Generate checks it before queueing, and
// the engine executors fill it into the job as it starts (engines run
// offline: they load only what the hub downloaded).
func (l *library) modelSnapshot(ctx context.Context, repo string) (string, error) {
	if entryFor(repo).IsExternal() {
		return "", nil // nothing on disk: an engine the user runs
	}
	loc, err := hub.StatusIn(modelCaches(l.settings.Get()), entryFor(repo))
	if err != nil {
		return "", err
	}
	if loc.State != hub.Downloaded {
		return "", fmt.Errorf("%s: %w", catalog.Builtin().DisplayName(repo), core.ErrNotDownloaded)
	}
	return loc.Snapshot, nil
}

// close writes pending drafts, waits for takes being saved and closes the store.
// Bounded (#101 L6): it runs on the main thread at quit.
func (l *library) close() {
	ctx, cancel := context.WithTimeout(context.Background(), quitStepLimit)
	defer cancel()
	if !waitFor(func() {
		if err := l.svc.Close(ctx); err != nil {
			log.Printf("library: %v", err)
		}
	}, quitStepLimit+time.Second) {
		log.Printf("library: closing the services took over %s; going on", quitStepLimit)
	}
	if l.neutts != nil {
		if err := l.neutts.Close(); err != nil {
			log.Printf("library: neutts: %v", err)
		}
	}
	if err := l.store.Close(); err != nil {
		log.Printf("library: %v", err)
	}
}

// openTakeStore opens the library in the app's data directory; main
// closes it when the app quits. Without its database the app cannot keep
// takes: when it cannot be opened (a database from a newer AudioSmith, a
// missing SQLite library) main shows why and quits (showFatal).
func openTakeStore(dataDir, resources string) (*library, error) {
	cacheDir, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		cacheDir = filepath.Join(dataDir, "cache")
	}
	lib, err := openLibrary(dataDir, cacheDir, libraryOptions{Resources: resources})
	if err != nil {
		return nil, fmt.Errorf("opening the library in %s: %w", dataDir, err)
	}
	return lib, nil
}
