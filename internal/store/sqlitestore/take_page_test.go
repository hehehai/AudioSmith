package sqlitestore

import (
	"slices"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
)

func TestTakePageFilters(t *testing.T) {
	s := openTest(t, t.TempDir())
	for _, id := range []string{"b", "a", "e", "d", "c"} {
		tk := core.Take{ID: id, File: id + ".wav", Model: id, Text: "Hello 世界", CreatedAt: time.Unix(1, 0), Starred: id != "b"}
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
	repos, err := s.TakeModels(ctx)
	slices.Sort(repos)
	if err != nil || !slices.Equal(repos, []string{"a", "b", "c", "d", "e"}) {
		t.Fatal(repos, err)
	}
	for _, q := range []core.TakeQuery{
		{StudioOnly: true, Models: []string{"a", "e", "c", "b"}, Starred: true, Search: "世界"},
		{StudioOnly: true, Models: []string{"a", "e", "c", "b"}, Starred: true, Search: "LLO"},
	} {
		q.Limit, q.Offset = 1, 1
		n, err := s.TakeCount(ctx, q)
		if err != nil || n != 2 {
			t.Fatal(n, err)
		}
		ts, err := s.Takes().List(ctx, q)
		if err != nil || len(ts) != 1 || ts[0].ID != "a" {
			t.Fatal(ts, err)
		}
	}
}

// Run with -benchtime=1x -benchmem. Real FTS triggers, intentionally short
// scripts to bound the former all-recipes startup baseline on shared hosts.
func BenchmarkTakePage100k(b *testing.B) {
	s := openTest(b, b.TempDir())
	if _, err := s.db.Execute(ctx, `WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i < 99999)
 INSERT INTO takes(id,created_at,file,text,model,recipe)
 SELECT 't'||i,i,'t.wav','words '||i,'m',json_object('id','t'||i,'text','words '||i,'file','t.wav','model','m') FROM n`); err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		q     core.TakeQuery
		count int
		first string
	}{
		{"First50", core.TakeQuery{Limit: 50}, 50, "t99999"},
		{"Last50", core.TakeQuery{Limit: 50, Offset: 99950}, 50, "t49"},
		{"FindOld", core.TakeQuery{Limit: 50, Search: "words 0"}, 1, "t0"},
		{"All", core.TakeQuery{}, 100000, "t99999"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				ts, err := s.Takes().List(ctx, tc.q)
				if err != nil || len(ts) != tc.count || ts[0].ID != tc.first {
					b.Fatal(len(ts), err)
				}
				if tc.q.Limit > 0 && tc.q.Search == "" {
					if n, err := s.TakeCount(ctx, tc.q); err != nil || n != 100000 {
						b.Fatal(n, err)
					}
				}
			}
		})
	}
}
