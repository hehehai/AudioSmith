package services

import (
	"context"
	"errors"
	"math"
	"os"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/store"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
)

type fakeMusicRunner struct {
	fn func(ctx context.Context, req music.Request, onProgress func(music.Progress)) (music.Result, error)
}

func (f *fakeMusicRunner) Generate(ctx context.Context, req music.Request, onProgress func(music.Progress)) (music.Result, error) {
	return f.fn(ctx, req, onProgress)
}

func writeMusicToneWAV(t *testing.T, path string, rate int, seconds float64) {
	t.Helper()
	n := int(float64(rate) * seconds)
	samples := make([]float32, n*2)
	for i := 0; i < n; i++ {
		v := float32(0.2 * math.Sin(2*math.Pi*440*float64(i)/float64(rate)))
		samples[2*i] = v
		samples[2*i+1] = v
	}
	if err := wav.WriteFile(path, dsp.Buffer{Rate: rate, Channels: 2, Samples: samples}, wav.PCM16, wav.Options{}); err != nil {
		t.Fatal(err)
	}
}

type fakeMusicLicences struct {
	blocked map[string]bool
}

func (f *fakeMusicLicences) Check(_ context.Context, model string) error {
	if f.blocked[model] {
		return &core.LicenceRequiredError{Model: model, Licence: "ace-music-v1-flash-community", Name: "ACE Music v1 Flash Community License"}
	}
	return nil
}
func (f *fakeMusicLicences) Accept(context.Context, core.LicenceAcceptance) error { return nil }
func (f *fakeMusicLicences) Revoke(context.Context, string, string) error         { return nil }
func (f *fakeMusicLicences) List(context.Context) ([]core.LicenceAcceptance, error) {
	return nil, nil
}

func TestMusicServiceGenerateListDeleteAndGuardrail(t *testing.T) {
	ctx := context.Background()
	st, err := sqlitestore.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	bus := core.NewBus()

	var unloaded bool
	lic := &fakeMusicLicences{blocked: map[string]bool{"ACE-Music/ACE-Music-V1-Flash": true}}
	models := []MusicModelInfo{
		{
			ID:          "ace-step-1.5-turbo-gguf",
			Label:       "ACE-Step 1.5 Turbo (GGUF)",
			Repo:        "Serveurperso/ACE-Step-1.5-GGUF",
			Downloaded:  true,
			Recommended: true,
		},
		{
			ID:              "ace-music-v1-flash-local",
			Label:           "ACE-Music V1 Flash (Local)",
			Repo:            "ACE-Music/ACE-Music-V1-Flash",
			Runtime:         "acemusic",
			External:        true,
			AttributionText: "ACE Music",
			AttributionURL:  "https://acemusic.ai",
		},
	}

	svc := New(Config{
		Store:    st,
		Bus:      bus,
		Licences: lic,
		ModelPath: func(context.Context, string) (string, error) {
			return t.TempDir(), nil
		},
		MusicModels: func(context.Context) ([]MusicModelInfo, error) { return models, nil },
		UnloadGPU: func(context.Context) error {
			unloaded = true
			return nil
		},
		MusicRunner: func(m MusicModelInfo) music.Runner {
			return &fakeMusicRunner{fn: func(_ context.Context, req music.Request, onProgress func(music.Progress)) (music.Result, error) {
				onProgress(music.Progress{Stage: "planning", Fraction: 0.2})
				onProgress(music.Progress{Stage: "rendering", Fraction: 0.8})
				writeMusicToneWAV(t, req.OutPath, 48000, 0.5)
				seed := int64(99)
				return music.Result{
					OutPath:    req.OutPath,
					SampleRate: 48000,
					Channels:   2,
					Duration:   0.5,
					Seed:       &seed,
					BPM:        110,
					Key:        "G major",
					ScoreABC:   "X:1\nK:G\nGABC|",
					GenSeconds: 1.2,
				}, nil
			}}
		},
		Now: func() time.Time { return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) },
	})
	defer svc.Close(ctx)

	// Licence gate blocks unaccepted ACE-Music V1 Flash.
	var licErr *core.LicenceRequiredError
	if _, err := svc.Music.Generate(ctx, MusicRequest{Prompt: "Jazz piano", Model: "ace-music-v1-flash-local"}); !errors.As(err, &licErr) {
		t.Fatalf("expected LicenceRequiredError, got %v", err)
	}

	// Default model succeeds, unloads idle GPU models, normalizes, persists to store.
	var gotEvents int
	unsub := core.On(bus, func(MusicProgress) { gotEvents++ })
	defer unsub()

	take, err := svc.Music.Generate(ctx, MusicRequest{
		Prompt:        "Warm acoustic folk",
		Lyrics:        "[Verse]\nHello world",
		Language:      "en",
		TimeSignature: "4/4",
		Normalize:     true,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !unloaded {
		t.Error("expected UnloadGPU memory guardrail to be called")
	}
	if gotEvents < 2 {
		t.Errorf("expected MusicProgress events, got %d", gotEvents)
	}
	if take.Origin != core.TakeMusic || take.Music == nil || take.Music.ModelID != models[0].ID || take.Music.BPM != 110 || take.Music.Key != "G major" {
		t.Fatalf("unexpected music take: %+v", take)
	}
	if _, err := os.Stat(svc.Music.AudioPath(take)); err != nil {
		t.Fatalf("audio file missing: %v", err)
	}

	// Mentioned protects the generated WAV from disk cleanup, and Library classifies it under LibMusic.
	items, err := st.Library().Search(ctx, store.LibraryQuery{Category: store.LibMusic})
	if err != nil || len(items) != 1 || items[0].ID != take.ID || items[0].Category != store.LibMusic {
		t.Fatalf("Library(LibMusic) = %+v, %v", items, err)
	}
	list, err := svc.Music.List(ctx, 10)
	if err != nil || len(list) != 1 || list[0].ID != take.ID {
		t.Fatalf("List = %+v, %v", list, err)
	}

	// Accepting licence allows ACE-Music V1 Flash and stamps Credit attribution.
	lic.blocked["ACE-Music/ACE-Music-V1-Flash"] = false
	flashTake, err := svc.Music.Generate(ctx, MusicRequest{Prompt: "Synth pop", Model: "ace-music-v1-flash-local"})
	if err != nil {
		t.Fatalf("Generate flash: %v", err)
	}
	if flashTake.Credit != "ACE Music (https://acemusic.ai)" {
		t.Fatalf("credit = %q, want ACE Music attribution", flashTake.Credit)
	}

	// Delete removes take from store.
	if err := svc.Music.Delete(ctx, take.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	list, _ = svc.Music.List(ctx, 10)
	if len(list) != 1 || list[0].ID != flashTake.ID {
		t.Fatalf("after delete List = %+v", list)
	}
}

func TestMusicConcurrentGenerationCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := sqlitestore.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	started := make(chan struct{})
	paused := make(chan struct{})
	done := make(chan error, 1)
	svc := New(Config{Store: st, MusicModels: func(context.Context) ([]MusicModelInfo, error) {
		return []MusicModelInfo{{ID: "test", External: true}}, nil
	}, MusicRunner: func(MusicModelInfo) music.Runner {
		return &fakeMusicRunner{fn: func(ctx context.Context, _ music.Request, _ func(music.Progress)) (music.Result, error) {
			close(started)
			select {
			case <-ctx.Done():
			case <-paused:
			}
			return music.Result{}, context.Canceled
		}}
	}})
	req := MusicRequest{Prompt: "test"}
	go func() { _, err := svc.Music.Generate(ctx, req); done <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	queued, stop := context.WithTimeout(ctx, 30*time.Millisecond)
	defer stop()
	_, err = svc.Music.Generate(queued, req)
	close(paused)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waiting: %v", err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("active: %v", err)
	}
}

func TestMusicVariantsPreserveLegacyRepo(t *testing.T) {
	models := []MusicModelInfo{{ID: music.FlashModelID, Repo: "ace/flash"}, {ID: "http", Repo: "ace/flash", External: true}, {ID: "sft", Repo: "ace/step"}, {ID: "turbo", Repo: "ace/step", Recommended: true}}
	s := &Music{musicModels: func(context.Context) ([]MusicModelInfo, error) { return models, nil }}
	for name, want := range map[string]string{"ace/flash": "http", music.FlashModelID: music.FlashModelID, "ace/step": "turbo", "sft": "sft"} {
		m, err := s.resolveModel(context.Background(), name)
		if err != nil || m.ID != want {
			t.Errorf("%q got %q (%v), want %q", name, m.ID, err, want)
		}
	}
}

func TestMusicListSemantics(t *testing.T) {
	ctx := context.Background()
	st, err := sqlitestore.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := New(Config{Store: st, Bus: core.NewBus()})
	defer svc.Close(ctx)

	// Empty store returns non-nil empty slice.
	if empty, err := svc.Music.List(ctx, 10); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty List = %#v, %v", empty, err)
	}

	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	takes := []core.Take{
		{ID: "s1", CreatedAt: t0, File: "s1.wav", Text: "speech", Model: "m/tts", Origin: core.TakeStudio},
		{ID: "m1", CreatedAt: t0.Add(time.Second), File: "m1.wav", Text: "song 1", Model: "m/ace", Origin: core.TakeMusic, Starred: true, Music: &core.TakeMusicMeta{Prompt: "song 1"}},
		{ID: "s2", CreatedAt: t0.Add(2 * time.Second), File: "s2.wav", Text: "speech 2", Model: "m/tts"},
		// Legacy music take with Music metadata set but empty Origin.
		{ID: "m2", CreatedAt: t0.Add(3 * time.Second), File: "m2.wav", Text: "song 2", Model: "m/ace", Music: &core.TakeMusicMeta{Prompt: "song 2"}},
		{ID: "m3", CreatedAt: t0.Add(4 * time.Second), File: "m3.wav", Text: "song 3", Model: "m/ace", Origin: core.TakeMusic},
	}
	for _, tk := range takes {
		if err := st.Takes().Put(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}

	all, err := svc.Music.List(ctx, 0)
	if err != nil || len(all) != 3 || all[0].ID != "m3" || all[1].ID != "m2" || all[2].ID != "m1" || !all[2].Starred {
		t.Fatalf("List(0) = %+v, err=%v", all, err)
	}
	neg, err := svc.Music.List(ctx, -5)
	if err != nil || len(neg) != 3 {
		t.Fatalf("List(-5) = %d, err=%v", len(neg), err)
	}
	limited, err := svc.Music.List(ctx, 2)
	if err != nil || len(limited) != 2 || limited[0].ID != "m3" || limited[1].ID != "m2" {
		t.Fatalf("List(2) = %+v, err=%v", limited, err)
	}
}
