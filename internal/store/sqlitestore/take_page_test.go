package sqlitestore

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
)

func TestTakePageFilters(t *testing.T) {
	s := openTest(t, t.TempDir())
	for _, id := range []string{"b", "a", "e", "d", "c"} {
		tk := core.Take{
			ID:        id,
			File:      id + ".wav",
			Model:     id,
			Text:      "Hello 世界",
			CreatedAt: time.Unix(1, 0),
			Starred:   id != "b",
		}
		if id == "e" {
			tk.Origin = core.TakeAPI
		}
		if id == "a" {
			tk.Origin = core.TakeStudio
		}
		if err := s.Takes().Put(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}
	// Add two music takes sharing a repo but distinct Music.ModelID.
	for _, tc := range []struct {
		id, modelID string
		ts          int64
	}{
		{"m1", "ace-step-1.5-turbo-gguf", 2},
		{"m2", "ace-step-1.5-sft-gguf", 3},
	} {
		tk := core.Take{
			ID:        tc.id,
			File:      tc.id + ".wav",
			Model:     "Serveurperso/ACE-Step-1.5-GGUF",
			Text:      "Warm folk song 世界",
			CreatedAt: time.Unix(tc.ts, 0),
			Origin:    core.TakeMusic,
			Starred:   true,
			Music:     &core.TakeMusicMeta{ModelID: tc.modelID, Prompt: "Warm folk song"},
		}
		if err := s.Takes().Put(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}

	repos, err := s.Takes().Models(ctx)
	slices.Sort(repos)
	wantRepos := []string{"Serveurperso/ACE-Step-1.5-GGUF", "a", "b", "c", "d", "e"}
	if err != nil || !slices.Equal(repos, wantRepos) {
		t.Fatalf("Models = %v, err=%v; want %v", repos, err, wantRepos)
	}

	musicModels, err := s.TakeMusicModels(ctx)
	if err != nil || len(musicModels) != 2 {
		t.Fatalf("TakeMusicModels = %+v, err=%v", musicModels, err)
	}

	// StudioOnly + Models + Starred + FTS/LIKE search + Limit/Offset/Total.
	for _, q := range []core.TakeQuery{
		{StudioOnly: true, Models: []string{"a", "e", "c", "b"}, Starred: true, Search: "世界"},
		{StudioOnly: true, Models: []string{"a", "e", "c", "b"}, Starred: true, Search: "LLO"},
	} {
		q.Limit, q.Offset = 1, 1
		pg, err := s.Takes().Page(ctx, q)
		if err != nil || pg.Total != 2 || len(pg.Items) != 1 || pg.Items[0].ID != "a" {
			t.Fatalf("Page(%+v) = %+v, err=%v", q, pg, err)
		}
	}

	// ExcludeOrigin filters out music takes; Origin filters to music only.
	speechPg, err := s.Takes().Page(ctx, core.TakeQuery{ExcludeOrigin: core.TakeMusic, Limit: 10})
	if err != nil || speechPg.Total != 5 || len(speechPg.Items) != 5 {
		t.Fatalf("speech page = %+v, err=%v", speechPg, err)
	}
	musicPg, err := s.Takes().Page(ctx, core.TakeQuery{Origin: core.TakeMusic, Limit: 10})
	if err != nil || musicPg.Total != 2 || len(musicPg.Items) != 2 || musicPg.Items[0].ID != "m2" {
		t.Fatalf("music page = %+v, err=%v", musicPg, err)
	}

	// MusicModels discriminates variants sharing one repo.
	sftPg, err := s.Takes().Page(ctx, core.TakeQuery{
		Origin:      core.TakeMusic,
		Models:      []string{"Serveurperso/ACE-Step-1.5-GGUF"},
		MusicModels: []string{"ace-step-1.5-sft-gguf"},
		Limit:       10,
	})
	if err != nil || sftPg.Total != 1 || len(sftPg.Items) != 1 || sftPg.Items[0].ID != "m2" {
		t.Fatalf("sft page = %+v, err=%v", sftPg, err)
	}

	// Cancelled context stops Page/List promptly.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Takes().Page(cctx, core.TakeQuery{Limit: 10}); err == nil {
		t.Fatal("expected error for cancelled context")
	}
}

func BenchmarkTakePage(b *testing.B) {
	s := openTest(b, b.TempDir())
	const total = 10000
	if _, err := s.db.Execute(ctx, `WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i < ?)
 INSERT INTO takes(id, created_at, file, text, model, origin, starred, recipe)
 SELECT printf('t%05d', i), i * 1000, printf('t%05d.wav', i),
        CASE WHEN i = 0 THEN 'unique-needle-0000 script' ELSE 'AudioSmith studio line ' || i END,
        CASE WHEN i % 200 = 0 THEN 'Serveurperso/ACE-Step-1.5-GGUF' ELSE 'mlx-community/Kokoro-82M-bf16' END,
        CASE WHEN i % 200 = 0 THEN 'music' ELSE 'studio' END,
        CASE WHEN i % 50 = 0 THEN 1 ELSE 0 END,
        json_object('id', printf('t%05d', i), 'text', CASE WHEN i = 0 THEN 'unique-needle-0000 script' ELSE 'AudioSmith studio line ' || i END,
                    'file', printf('t%05d.wav', i), 'model', CASE WHEN i % 200 = 0 THEN 'Serveurperso/ACE-Step-1.5-GGUF' ELSE 'mlx-community/Kokoro-82M-bf16' END,
                    'origin', CASE WHEN i % 200 = 0 THEN 'music' ELSE 'studio' END)
 FROM n`, total-1); err != nil {
		b.Fatal(err)
	}
	takes := s.Takes()
	for _, tc := range []struct {
		name      string
		q         core.TakeQuery
		wantLen   int
		wantTotal int
		wantFirst string
	}{
		{"First50", core.TakeQuery{Limit: 50}, 50, total, fmt.Sprintf("t%05d", total-1)},
		{"Page2", core.TakeQuery{Limit: 50, Offset: 50}, 50, total, fmt.Sprintf("t%05d", total-51)},
		{"Studio50", core.TakeQuery{StudioOnly: true, Limit: 50}, 50, total - total/200, fmt.Sprintf("t%05d", total-1)},
		{"Music50", core.TakeQuery{Origin: core.TakeMusic, Limit: 50}, 50, total / 200, fmt.Sprintf("t%05d", total-200)},
		{"Starred50", core.TakeQuery{Starred: true, Limit: 50}, 50, total / 50, fmt.Sprintf("t%05d", total-50)},
		{"FindOld", core.TakeQuery{Search: "unique-needle-0000", Limit: 50}, 1, 1, "t00000"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				pg, err := takes.Page(ctx, tc.q)
				if err != nil || len(pg.Items) != tc.wantLen || pg.Total != tc.wantTotal || pg.Items[0].ID != tc.wantFirst {
					b.Fatalf("Page = len=%d total=%d first=%v err=%v", len(pg.Items), pg.Total, pg.Items, err)
				}
			}
		})
	}
	b.Run("TakeModels", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ms, err := takes.Models(ctx)
			if err != nil || len(ms) != 2 {
				b.Fatalf("Models = %v err=%v", ms, err)
			}
		}
	})
}
