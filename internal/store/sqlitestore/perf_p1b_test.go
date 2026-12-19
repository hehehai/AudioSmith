package sqlitestore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store"
)

// TestUpgradeMigration8BackfillsOriginAndDubCovers verifies that upgrading a
// migration-7 database backfills takes.origin (including legacy music takes
// with recipe.music but empty origin) and dubs.cover_path (poster > thumbnail).
func TestUpgradeMigration8BackfillsOriginAndDubCovers(t *testing.T) {
	dir := t.TempDir()
	saved := migrations
	t.Cleanup(func() { migrations = saved })

	migrations = saved[:7]
	s := openTest(t, dir)
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).UnixMilli()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO projects (id, kind, title, created_at, updated_at, body) VALUES ('p1', 'story', 'S', ?, ?, '{}')`, []any{t0, t0}},
		{`INSERT INTO takes (id, created_at, file, text, model, project_id, starred, recipe) VALUES
			('t-mvp', ?, 'a.wav', 'hello studio', 'm/tts', NULL, 0, '{"id":"t-mvp","file":"a.wav","text":"hello studio","model":"m/tts"}'),
			('t-studio', ?, 'b.wav', 'second studio', 'm/tts', NULL, 0, '{"id":"t-studio","file":"b.wav","text":"second studio","model":"m/tts","origin":"studio"}'),
			('t-star', ?, 'c.wav', 'starred', 'm/tts', NULL, 1, '{"id":"t-star","file":"c.wav","text":"starred","model":"m/tts","origin":"studio"}'),
			('t-proj', ?, 'd.wav', 'project line', 'm/tts', 'p1', 0, '{"id":"t-proj","file":"d.wav","text":"project line","model":"m/tts","origin":"studio"}'),
			('t-music', ?, 'e.wav', 'acoustic folk', 'm/ace', NULL, 0, '{"id":"t-music","file":"e.wav","text":"acoustic folk","model":"m/ace","origin":"music","music":{"prompt":"acoustic folk"}}'),
			('t-music-legacy', ?, 'f.wav', 'legacy folk song', 'm/ace', NULL, 0, '{"id":"t-music-legacy","file":"f.wav","text":"legacy folk song","model":"m/ace","music":{"prompt":"legacy folk song"}}')`,
			[]any{t0, t0 + 1000, t0 + 2000, t0 + 3000, t0 + 4000, t0 + 5000}},
		{`INSERT INTO dubs (id, created_at, updated_at, batch, title, source, languages, phase, duration, doc) VALUES
			('d-poster', ?, ?, '', 'Poster', '/v/a.mp4', 'zh', 'done', 10, '{"id":"d-poster","media":{"poster":"poster.jpg"},"source":{"meta":{"thumbnail":"thumb.jpg"}}}'),
			('d-thumb', ?, ?, '', 'Thumb', 'https://example.com/v', 'zh', 'source', 10, '{"id":"d-thumb","media":{},"source":{"meta":{"thumbnail":"thumb.jpg"}}}'),
			('d-none', ?, ?, '', 'None', '/v/b.wav', 'zh', 'source', 10, '{"id":"d-none","media":{}}')`,
			[]any{t0, t0 + 3000, t0, t0 + 2000, t0, t0 + 1000}},
	} {
		if _, err := s.db.Execute(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	migrations = saved
	s = openTest(t, dir)
	if v, _ := userVersion(ctx, s.db); v != Version() || Version() < 8 {
		t.Fatalf("user_version %d, want %d (>= 8)", v, Version())
	}
	if _, err := os.Stat(filepath.Join(dir, FileName+".bak-7")); err != nil {
		t.Errorf("no backup of version-7 db: %v", err)
	}

	// Origin filter returns both explicit and legacy music takes, newest first.
	music, err := s.Takes().List(ctx, core.TakeQuery{Origin: core.TakeMusic})
	if err != nil || len(music) != 2 || music[0].ID != "t-music-legacy" || music[1].ID != "t-music" {
		t.Fatalf("music takes = %+v, err=%v", music, err)
	}
	if music[0].Origin != "" {
		t.Errorf("scanTake mutated legacy Origin to %q", music[0].Origin)
	}
	musicPage, err := s.Takes().List(ctx, core.TakeQuery{Origin: core.TakeMusic, Limit: 1})
	if err != nil || len(musicPage) != 1 || musicPage[0].ID != "t-music-legacy" {
		t.Fatalf("music page = %+v, err=%v", musicPage, err)
	}

	// Library.Counts and Search use indexed origin column.
	counts, err := s.Library().Counts(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if counts[store.LibMusic] != 2 || counts[store.LibTake] != 4 || counts[store.LibDub] != 3 || counts[store.LibStory] != 1 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
	searchCounts, err := s.Library().Counts(ctx, "folk")
	if err != nil || searchCounts[store.LibMusic] != 2 || searchCounts[""] != 2 {
		t.Fatalf("unexpected search counts: %+v, err=%v", searchCounts, err)
	}
	musicItems, err := s.Library().Search(ctx, store.LibraryQuery{Category: store.LibMusic})
	if err != nil || len(musicItems) != 2 || musicItems[0].ID != "t-music-legacy" {
		t.Fatalf("Library(LibMusic) = %+v, err=%v", musicItems, err)
	}
	takeItems, err := s.Library().Search(ctx, store.LibraryQuery{Category: store.LibTake})
	if err != nil || len(takeItems) != 4 {
		t.Fatalf("Library(LibTake) = %d, err=%v", len(takeItems), err)
	}

	// TakeCount and TakeModels work without loading recipes.
	if n, err := s.TakeCount(ctx, core.TakeQuery{Origin: core.TakeMusic}); err != nil || n != 2 {
		t.Fatalf("TakeCount(music) = %d, %v", n, err)
	}
	models, err := s.TakeModels(ctx)
	slices.Sort(models)
	if err != nil || !slices.Equal(models, []string{"m/ace", "m/tts"}) {
		t.Fatalf("TakeModels = %v, %v", models, err)
	}

	// Prunable excludes starred ('t-star') and project ('t-proj') takes before keeping newest 2.
	// Eligible newest-first: t-music-legacy, t-music, t-studio, t-mvp -> keep 2 drops t-studio, t-mvp.
	prunable, err := s.Takes().Prunable(ctx, 2)
	if err != nil || !slices.Equal(prunable, []string{"t-studio", "t-mvp"}) {
		t.Fatalf("Prunable(2) = %v, err=%v", prunable, err)
	}

	// Dub covers backfilled directly into List projection without returning Doc.
	dubs, err := s.Dubs().List(ctx, store.DubQuery{})
	if err != nil || len(dubs) != 3 {
		t.Fatalf("Dubs.List = %+v, err=%v", dubs, err)
	}
	wantCovers := map[string]string{"d-poster": "poster.jpg", "d-thumb": "thumb.jpg", "d-none": ""}
	for _, d := range dubs {
		if d.Doc != nil {
			t.Errorf("Dubs.List(%s) loaded Doc", d.ID)
		}
		if d.CoverPath != wantCovers[d.ID] {
			t.Errorf("dub %s cover = %q, want %q", d.ID, d.CoverPath, wantCovers[d.ID])
		}
	}
}

func TestDubPutCoverFallbackAndExplicit(t *testing.T) {
	s := openTest(t, t.TempDir())
	now := time.UnixMilli(1_700_000_000_000)
	// Explicit CoverPath wins.
	if err := s.Dubs().Put(ctx, store.DubRecord{
		ID: "explicit", CreatedAt: now, UpdatedAt: now, Title: "E", CoverPath: "poster.jpg", Doc: json.RawMessage(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	// Empty CoverPath falls back to extracting from Doc JSON.
	if err := s.Dubs().Put(ctx, store.DubRecord{
		ID: "fallback", CreatedAt: now, UpdatedAt: now.Add(time.Second), Title: "F",
		Doc: json.RawMessage(`{"source":{"meta":{"thumbnail":"thumb.jpg"}}}`),
	}); err != nil {
		t.Fatal(err)
	}
	list, err := s.Dubs().List(ctx, store.DubQuery{})
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
	if list[0].ID != "fallback" || list[0].CoverPath != "thumb.jpg" || list[1].ID != "explicit" || list[1].CoverPath != "poster.jpg" {
		t.Fatalf("covers: %+v", list)
	}
}

func TestPruneJobsShortCircuitAndCutoff(t *testing.T) {
	s := openTest(t, t.TempDir())
	if _, err := s.db.Execute(ctx, `INSERT INTO jobs (id, kind, lane, priority, state, params, created_at, finished_at) VALUES
		('old','tts','gpu',0,'succeeded','{"model":"custom"}',0,9),
		('cutoff','tts','gpu',0,'succeeded','{"model":"custom"}',0,10),
		('keep','download','gpu',0,'succeeded','{}',0,1)`); err != nil {
		t.Fatal(err)
	}
	// First call prunes 'old' (superseded by 'cutoff'); second call short-circuits with 0 candidates.
	for _, want := range []int64{1, 0} {
		n, err := s.PruneJobs(ctx, time.UnixMilli(10), []string{"download"}, nil)
		if n != want || err != nil {
			t.Fatalf("pruned %d, want %d: %v", n, want, err)
		}
	}
}
