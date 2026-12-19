package sqlitestore

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
)

func seedPerfTakes(b *testing.B, s *Store, total, musicCount int) {
	b.Helper()
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	txt := strings.Repeat("AudioSmith benchmark script line with enough text to represent real takes. ", 12)
	speech := take("t00000", t0, txt)
	speech.Origin = core.TakeStudio
	if err := s.Takes().Put(ctx, speech); err != nil {
		b.Fatal(err)
	}
	if _, err := s.db.Execute(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO takes (id, created_at, file, text, model, origin, recipe)
		SELECT printf('t%05d', i), b.created_at + i * 1000, b.file, b.text, b.model, b.origin, b.recipe
		FROM n, takes b WHERE b.id = 't00000'`, total-musicCount-1); err != nil {
		b.Fatal(err)
	}
	for i := range musicCount {
		at := t0.Add(time.Duration(total+i) * time.Second)
		m := core.Take{
			ID:        fmt.Sprintf("m%05d", i),
			CreatedAt: at,
			File:      fmt.Sprintf("m%05d.wav", i),
			Text:      "Warm acoustic folk song",
			Model:     "Serveurperso/ACE-Step-1.5-GGUF",
			Origin:    core.TakeMusic,
			Music:     &core.TakeMusicMeta{ModelID: "ace-step-1.5-turbo-gguf", Prompt: "Warm acoustic folk song"},
		}
		if err := s.Takes().Put(ctx, m); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLibraryCounts(b *testing.B) {
	s := openTest(b, b.TempDir())
	seedPerfTakes(b, s, 5000, 50)
	lib := s.Library()
	b.ReportAllocs()
	for b.Loop() {
		counts, err := lib.Counts(ctx, "")
		if err != nil || counts[""] != 5000 {
			b.Fatalf("counts %v %v", counts, err)
		}
	}
}

func BenchmarkTakesPrunable(b *testing.B) {
	s := openTest(b, b.TempDir())
	seedPerfTakes(b, s, 5000, 50)
	takes := s.Takes()
	b.ReportAllocs()
	for b.Loop() {
		ids, err := takes.Prunable(ctx, 500)
		if err != nil || len(ids) != 4500 {
			b.Fatalf("prunable %d %v", len(ids), err)
		}
	}
}

func BenchmarkPruneRecentJobs(b *testing.B) {
	s := openTest(b, b.TempDir())
	cutoff := time.Unix(1700000000, 0)
	if _, err := s.db.Execute(ctx, `WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i + 1 FROM n WHERE i < 1999)
		INSERT INTO jobs (id, kind, lane, priority, state, params, created_at, finished_at)
		SELECT 'j'||i, 'longform.chapter', 'gpu', 0, 'succeeded', json_object('model', 'known/repo', 'chapter', i, 'text', ?), ? + i, ? + i FROM n`,
		strings.Repeat("words ", 600), cutoff.UnixMilli(), cutoff.UnixMilli()); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if n, err := s.PruneJobs(ctx, cutoff, []string{"model.download"}, []string{"known/repo"}); err != nil || n != 0 {
			b.Fatalf("pruned %d: %v", n, err)
		}
	}
}
