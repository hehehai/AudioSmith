package main

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/store"
)

// seedPagedTakes inserts n takes directly into SQLite (bypassing event bursts)
// and reloads the app's hot snapshot so len(a.takes) == takePageSize.
func seedPagedTakes(t *testing.T, a *app, takes []core.Take) {
	t.Helper()
	ctx := context.Background()
	for _, tk := range takes {
		if tk.File == "" {
			tk.File = tk.ID + ".wav"
		}
		if err := a.lib.store.Takes().Put(ctx, tk); err != nil {
			t.Fatalf("put %s: %v", tk.ID, err)
		}
	}
	a.loadTakes()
}

func TestTakePagesHistoryPaginationAndFilters(t *testing.T) {
	i18n.SetLocale("en")
	a, _, tt := newTestApp(t)
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	const total = 125
	takes := make([]core.Take, 0, total)
	for i := range total {
		id := fmt.Sprintf("T%03d", i)
		tk := core.Take{
			ID:           id,
			CreatedAt:    base.Add(time.Duration(i) * time.Minute),
			File:         id + ".wav",
			Text:         fmt.Sprintf("History item %03d standard line", i),
			Model:        kokoro,
			Origin:       core.TakeStudio,
			SampleRate:   24000,
			AudioSeconds: 1.5,
		}
		switch {
		case i == 0:
			tk.Text = "Oldest archive needle-zero script"
		case i == 5:
			tk.Starred = true
			tk.Text = "Starred archive take five"
		case i >= 10 && i < 15:
			// Place music takes well outside the newest 50 takes.
			tk.Origin = core.TakeMusic
			tk.Model = "Serveurperso/ACE-Step-1.5-GGUF"
			mid := "ace-step-1.5-turbo-gguf"
			if i == 14 {
				mid = "ace-step-1.5-sft-gguf"
			}
			tk.Music = &core.TakeMusicMeta{ModelID: mid, Prompt: fmt.Sprintf("Song %03d", i)}
			tk.Text = fmt.Sprintf("Song %03d acoustic melody", i)
		}
		takes = append(takes, tk)
	}
	seedPagedTakes(t, a, takes)

	// Hot RAM holds only the newest 50 takes.
	if len(a.takes) != takePageSize || a.takePages.total != total {
		t.Fatalf("hot takes=%d total=%d, want %d / %d", len(a.takes), a.takePages.total, takePageSize, total)
	}
	if a.takes[0].ID != "T124" || a.takes[len(a.takes)-1].ID != "T075" {
		t.Fatalf("hot window = %s..%s, want T124..T075", a.takes[0].ID, a.takes[len(a.takes)-1].ID)
	}

	a.navigate("/assets")
	tt.Frame()
	if !tt.HasText("125 items") || !tt.HasText("1 / 3") {
		t.Fatalf("page 1 header/pager missing: %q", tt.Texts())
	}
	if !tt.HasText("History item 124 standard line") || tt.HasText("Oldest archive needle-zero script") {
		t.Fatalf("page 1 rows wrong: %q", tt.Texts())
	}

	// Turn to page 2, then page 3 via real Next clicks.
	if err := tt.Click("Next"); err != nil {
		t.Fatalf("click Next -> page 2: %v", err)
	}
	tt.Frame()
	if !tt.HasText("2 / 3") || !tt.HasText("History item 074 standard line") || tt.HasText("History item 124 standard line") {
		t.Fatalf("page 2 wrong: %q", tt.Texts())
	}

	if err := tt.Click("Next"); err != nil {
		t.Fatalf("click Next -> page 3: %v", err)
	}
	tt.Frame()
	if !tt.HasText("3 / 3") || a.takePages.assets.index != 2 {
		t.Fatalf("page 3 wrong: index=%d texts=%q", a.takePages.assets.index, tt.Texts())
	}
	if !slices.ContainsFunc(a.assetTakes(), func(tk core.Take) bool { return tk.ID == "T000" }) {
		t.Fatalf("page 3 missing oldest take T000")
	}

	// Turn back to page 1 via Back clicks -> returns to hot a.takes.
	if err := tt.Click("Back"); err != nil {
		t.Fatalf("click Back -> page 2: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Back"); err != nil {
		t.Fatalf("click Back -> page 1: %v", err)
	}
	tt.Frame()
	if !tt.HasText("1 / 3") || a.takePages.assets.cancel != nil {
		t.Fatalf("back to page 1 should reuse hot takes: cancel=%v", a.takePages.assets.cancel != nil)
	}

	// Search finds off-page take T000 across all 125 takes.
	a.history.query = "needle-zero"
	a.searchTakes()
	a.bump()
	tt.Frame()
	if !tt.HasText("1 found") || !tt.HasText("Oldest archive needle-zero script") {
		t.Fatalf("search for off-page T000 failed: %q", tt.Texts())
	}
	a.history.query = ""
	a.searchTakes()
	a.bump()
	tt.Frame()

	// Filter by Music finds the 5 off-page music takes.
	a.history.kind = slices.Index(assetKinds, assetMusic)
	a.bump()
	tt.Frame()
	if !tt.HasText("5 found") || !tt.HasText("Song 014 acoustic melody") {
		t.Fatalf("music filter failed: %q", tt.Texts())
	}

	// Filter by shared-repo Music model variant (SFT Q8) finds only T014.
	sftTake := core.Take{Model: "Serveurperso/ACE-Step-1.5-GGUF", Origin: core.TakeMusic, Music: &core.TakeMusicMeta{ModelID: "ace-step-1.5-sft-gguf"}}
	a.history.model = takeModelName(&sftTake)
	a.bump()
	tt.Frame()
	if !tt.HasText("1 found") || !tt.HasText("Song 014 acoustic melody") || tt.HasText("Song 013 acoustic melody") {
		t.Fatalf("music variant model filter failed: %q", tt.Texts())
	}

	// Filter by Speech excludes music takes.
	a.history.model = ""
	a.history.kind = slices.Index(assetKinds, assetSpeech)
	a.bump()
	tt.Frame()
	if !tt.HasText("120 found") {
		t.Fatalf("speech filter count wrong: %q", tt.Texts())
	}

	// Filter by Starred finds off-page T005.
	a.history.kind = 0
	a.history.filter = 1
	a.bump()
	tt.Frame()
	if !tt.HasText("1 found") || !tt.HasText("Starred archive take five") {
		t.Fatalf("starred filter failed: %q", tt.Texts())
	}
}

func TestTakePagesOffPageOpenByID(t *testing.T) {
	i18n.SetLocale("en")
	a, _, tt := newTestApp(t)
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	takes := make([]core.Take, 0, 110)
	for i := range 110 {
		id := fmt.Sprintf("T%03d", i)
		tk := core.Take{
			ID:           id,
			CreatedAt:    base.Add(time.Duration(i) * time.Minute),
			File:         id + ".wav",
			Text:         fmt.Sprintf("Off-page line %03d", i),
			Model:        kokoro,
			Origin:       core.TakeStudio,
			Seed:         int64(1000 + i),
			SampleRate:   24000,
			AudioSeconds: 0.2,
		}
		if i == 0 {
			tk.Text = "Ancient take zero script for direct link"
			writeTestWAV(t, a.takeStore.AudioPath(tk), 24000, 0.2)
		}
		takes = append(takes, tk)
	}
	seedPagedTakes(t, a, takes)
	if a.findTake("T000") != nil {
		t.Fatal("T000 should not be in hot 50 takes")
	}

	// 1. Selecting an off-page take by ID on History page 1 loads it via Takes.Get.
	a.history.selected = "T000"
	a.navigate("/assets")
	tt.Frame()
	if !tt.HasText("Take details") || !tt.HasText("Ancient take zero script for direct link") {
		t.Fatalf("off-page selected take details did not load: %q", tt.Texts())
	}
	// Audio playback works on the fetched off-page take.
	sel := a.findTake("T000")
	if sel == nil {
		t.Fatal("T000 not pinned in detail after loadSelectedTake")
	}
	a.play(sel)
	if a.pl.Current() != "T000" {
		t.Fatalf("expected T000 playing, got %q", a.pl.Current())
	}
	a.pl.Stop()

	// 2. openItem("take", "T000") uses withTake to reuse off-page take in Studio.
	a.history.selected = ""
	a.takePages.detail = core.Take{}
	a.openItem(store.LibraryItem{Source: "take", ID: "T000", Category: store.LibTake})
	if a.currentPage() != "studio" || a.text != "Ancient take zero script for direct link" || a.seed != 1000 {
		t.Fatalf("openItem off-page reuse failed: page=%q text=%q seed=%v", a.currentPage(), a.text, a.seed)
	}

	// 3. exportAsset for an off-page take opens via withTake.
	as, ok := a.exportAsset(core.Export{ID: "EX1", Kind: "take", SourceID: "T000", Title: "Old export", Path: "/tmp/old.wav"}, nil)
	if !ok || as.open == nil || as.studio == nil {
		t.Fatalf("exportAsset off-page take missing open/studio handlers: ok=%v", ok)
	}
	a.text = ""
	as.open()
	if a.text != "Ancient take zero script for direct link" {
		t.Fatalf("exportAsset off-page open did not load take: %q", a.text)
	}
}

func TestTakePagesDelayedReplyDoesNotOverwriteNewerFilter(t *testing.T) {
	i18n.SetLocale("en")
	a, _, tt := newTestApp(t)
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	takes := make([]core.Take, 0, 110)
	for i := range 110 {
		id := fmt.Sprintf("T%03d", i)
		text := fmt.Sprintf("Common script %03d", i)
		if i == 1 {
			text = "alpha-marker unique script"
		}
		if i == 2 {
			text = "beta-marker unique script"
		}
		takes = append(takes, core.Take{
			ID: id, CreatedAt: base.Add(time.Duration(i) * time.Minute),
			File: id + ".wav", Text: text, Model: kokoro, Origin: core.TakeStudio,
		})
	}
	seedPagedTakes(t, a, takes)
	a.navigate("/assets")
	tt.Frame()

	// Intercept async replies to simulate out-of-order / delayed completions.
	var queued []func()
	a.postQueue = func(fn func()) { queued = append(queued, fn) }
	defer func() { a.postQueue = nil }()

	// Query 1: "alpha-marker"
	a.history.query = "alpha-marker"
	a.searchTakes()
	if len(queued) != 1 {
		t.Fatalf("expected 1 queued reply for alpha, got %d", len(queued))
	}
	alphaReply := queued[0]
	queued = nil

	// User types "beta-marker" BEFORE alphaReply arrives -> cancels alpha context.
	a.history.query = "beta-marker"
	a.searchTakes()
	if len(queued) != 1 {
		t.Fatalf("expected 1 queued reply for beta, got %d", len(queued))
	}
	betaReply := queued[0]
	queued = nil

	// Deliver beta first, then delayed stale alpha -> alpha must NOT overwrite beta!
	betaReply()
	alphaReply()
	a.postQueue = nil
	a.bump()
	tt.Frame()

	if a.history.searchFor != "beta-marker" || !a.history.results["T002"] || a.history.results["T001"] {
		t.Fatalf("stale alpha reply corrupted beta results: searchFor=%q results=%v", a.history.searchFor, a.history.results)
	}
	if !tt.HasText("beta-marker unique script") || tt.HasText("alpha-marker unique script") {
		t.Fatalf("UI shows wrong filter results: %q", tt.Texts())
	}

	// Same race test for ⌘K palette independent search.
	a.postQueue = func(fn func()) { queued = append(queued, fn) }
	a.paletteQuery = "alpha-marker"
	a.paletteTakes("alpha-marker")
	if len(queued) != 1 {
		t.Fatalf("expected 1 queued palette reply for alpha, got %d", len(queued))
	}
	palAlpha := queued[0]
	queued = nil

	a.paletteQuery = "beta-marker"
	a.paletteTakes("beta-marker")
	if len(queued) != 1 {
		t.Fatalf("expected 1 queued palette reply for beta, got %d", len(queued))
	}
	palBeta := queued[0]
	queued = nil

	palBeta()
	palAlpha()
	a.postQueue = nil
	if len(a.takePages.palette.rows) != 1 || a.takePages.palette.rows[0].ID != "T002" {
		t.Fatalf("stale palette reply overwrote newer query: %+v", a.takePages.palette.rows)
	}
}

func TestTakePagesStudioAndPaletteIndependent(t *testing.T) {
	i18n.SetLocale("en")
	a, _, tt := newTestApp(t)
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	// 75 older Studio takes + 55 newer API takes = 130 total.
	// Hot a.takes holds only API takes (T080..T129); Studio and ⌘K must still find older Studio takes!
	takes := make([]core.Take, 0, 130)
	for i := range 130 {
		id := fmt.Sprintf("T%03d", i)
		origin := core.TakeStudio
		text := fmt.Sprintf("Studio take %03d", i)
		if i == 0 {
			text = "deep-archive-phrase studio zero"
		}
		if i >= 75 {
			origin = core.TakeAPI
			text = fmt.Sprintf("API take %03d", i)
		}
		takes = append(takes, core.Take{
			ID: id, CreatedAt: base.Add(time.Duration(i) * time.Minute),
			File: id + ".wav", Text: text, Model: kokoro, Origin: origin,
		})
	}
	seedPagedTakes(t, a, takes)

	// Studio History tab fetches StudioOnly takes on demand and offers "Show more".
	a.navigate("/studio")
	a.showStudioPanel(studioTabHistory)
	a.bump()
	tt.Frame()
	if got := a.studioTakes(); len(got) != studioHistoryMax+1 || got[0].ID != "T074" {
		t.Fatalf("studioTakes initial page = len %d first %v, want 51 starting at T074", len(got), got)
	}
	if !tt.HasText("Show more") {
		t.Fatalf("Studio history missing Show more button: %q", tt.Texts())
	}
	// Scroll the right Studio history panel down so "Show more" is in view.
	tt.Scroll(ui.Point{X: 950, Y: 400}, 0, 5000)
	tt.Frame()
	if err := tt.Click("Show more"); err != nil {
		t.Fatalf("click Show more: %v", err)
	}
	tt.Frame()
	if got := a.studioTakes(); len(got) != 75 || got[len(got)-1].ID != "T000" {
		t.Fatalf("studioTakes after Show more = len %d, want 75 ending at T000", len(got))
	}

	// ⌘K finds T000 outside the newest 50 hot takes and opens its details in History.
	a.openPaletteWith("deep-archive-phrase")
	tt.Frame()
	if !tt.HasText("deep-archive-phrase studio zero") {
		t.Fatalf("⌘K did not find off-page T000: %q", tt.Texts())
	}
	_, foundTakes := a.paletteFound("deep-archive-phrase")
	if len(foundTakes) != 1 {
		t.Fatalf("paletteFound takes = %d, want 1", len(foundTakes))
	}
	a.runPaletteRow(foundTakes[0])
	a.bump()
	tt.Frame()
	if a.currentPage() != "assets" || a.history.selected != "T000" || !tt.HasText("Take details") {
		t.Fatalf("⌘K take jump failed: page=%q sel=%q texts=%q", a.currentPage(), a.history.selected, tt.Texts())
	}
}

func TestAssetsVersionedCacheInvalidation(t *testing.T) {
	i18n.SetLocale("en")
	a, _, _ := newTestApp(t)
	now := time.Now()
	a.takes = []core.Take{{ID: "T1", CreatedAt: now, Text: "one", Model: kokoro, File: "T1.wav"}}
	a.history.exLoaded = true

	first := a.assets()
	second := a.assets()
	if len(first) != 1 || &first[0] != &second[0] {
		t.Fatal("assets() did not reuse cached slice when unchanged")
	}

	// Isolation update bumps otherRev -> invalidates cache without FNV hashing.
	a.isoChanged(services.IsolationChanged{Isolation: services.Isolation{
		ID: "I1", Title: "Iso 1", Input: "/tmp/a.wav", State: services.IsolateDone,
		CreatedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second),
	}})
	third := a.assets()
	if len(third) != 2 {
		t.Fatalf("assets() after isoChanged = %d, want 2", len(third))
	}

	// In-place transcript rename bumps otherRev -> invalidates cache.
	a.transcriptChanged(core.TranscriptChanged{Transcript: core.Transcript{
		ID: "TR1", Title: "Before", Source: core.SourceFile, SourcePath: "/tmp/tr.wav",
		CreatedAt: now.Add(2 * time.Second), UpdatedAt: now.Add(2 * time.Second),
	}})
	fourth := a.assets()
	if len(fourth) != 3 || fourth[0].title != "Before" {
		t.Fatalf("assets() after transcript add: len=%d first=%+v", len(fourth), fourth[0])
	}
	a.transcriptChanged(core.TranscriptChanged{Transcript: core.Transcript{
		ID: "TR1", Title: "After", Source: core.SourceFile, SourcePath: "/tmp/tr.wav",
		CreatedAt: now.Add(2 * time.Second), UpdatedAt: now.Add(3 * time.Second),
	}})
	fifth := a.assets()
	if len(fifth) != 3 || fifth[0].title != "After" {
		t.Fatalf("assets() after transcript rename: first=%+v", fifth[0])
	}
}
