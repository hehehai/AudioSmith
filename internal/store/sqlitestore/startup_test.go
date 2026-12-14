package sqlitestore

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store"
)

// The two queries loadRenders runs at startup, in an already-open store.
func BenchmarkPruneRecentJobs(b *testing.B) {
	s := openTest(b, b.TempDir())
	cutoff := time.Unix(1700000000, 0)
	if _, err := s.db.Execute(ctx, `WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i + 1 FROM n WHERE i < 1999)
		INSERT INTO jobs (id, kind, lane, priority, state, params, created_at, finished_at)
		SELECT 'j'||i, 'longform.chapter', 'gpu', 0, 'succeeded', json_object('model', 'known/repo', 'chapter', i, 'text', ?), ? + i, ? + i FROM n`,
		strings.Repeat("words ", 600), cutoff.UnixMilli(), cutoff.UnixMilli()); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if n, err := s.PruneJobs(ctx, cutoff, []string{"model.download"}, []string{"known/repo"}); err != nil || n != 0 {
			b.Fatalf("pruned %d: %v", n, err)
		}
	}
}

func BenchmarkRecentRenders(b *testing.B) {
	s := openTest(b, b.TempDir())
	if _, err := s.db.Execute(ctx, `WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i + 1 FROM n WHERE i < 255)
		INSERT INTO renders (id, kind, title, state, created_at, updated_at, body)
		SELECT 'r'||i, 'audiobook', 'Example', 'done', i, i, json_object('text', ?) FROM n`, strings.Repeat("words ", 8192)); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if r, err := s.Renders().List(ctx, store.RenderQuery{Limit: 50}); err != nil || len(r) != 50 || r[0].ID != "r255" {
			b.Fatalf("renders %d: %v", len(r), err)
		}
	}
}

// A page must be the prefix of the filtered, ordered list. Insertion
// order differs from both creation time and the ID tie breaker.
func TestRecentRenderPage(t *testing.T) {
	s := openTest(t, t.TempDir())
	if err := s.Projects().Put(ctx, core.Project{ID: "book", Kind: core.ProjectAudiobook}); err != nil {
		t.Fatal(err)
	}
	const body = `{"chapters":["序章"],"output":{"file":"book.wav"}}`
	for _, id := range []string{"b", "a", "c", "preview", "failed", "orphan"} {
		r := core.Render{ID: id, ProjectID: "book", Kind: core.ProjectAudiobook, CreatedAt: time.Unix(1, 0), State: core.RenderDone, Body: []byte(body)}
		switch id {
		case "preview":
			r.Audition = true
		case "failed":
			r.State = core.RenderFailed
		case "orphan":
			r.ProjectID = ""
			r.CreatedAt = time.Unix(2, 0)
		}
		if err := s.Renders().Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []store.RenderQuery{
		{},
		{ProjectID: "book", States: []core.RenderState{core.RenderDone}},
		{Light: true, Auditions: true, States: []core.RenderState{core.RenderDone, core.RenderFailed}},
	} {
		all, err := s.Renders().List(ctx, q)
		if err != nil || len(all) < 3 {
			t.Fatalf("%+v: %d renders: %v", q, len(all), err)
		}
		q.Limit = 2
		page, err := s.Renders().List(ctx, q)
		if err != nil || !reflect.DeepEqual(page, all[:q.Limit]) {
			t.Fatalf("%+v: page %+v, want %+v: %v", q, page, all[:q.Limit], err)
		}
		if string(page[0].Body) != body || q.Light && string(page[1].Body) != `{"output":{"file":"book.wav"}}` {
			t.Fatalf("%+v: bodies %s and %s", q, page[0].Body, page[1].Body)
		}
	}
}

func TestPruneJobsCutoff(t *testing.T) {
	s := openTest(t, t.TempDir())
	if _, err := s.db.Execute(ctx, `INSERT INTO jobs (id, kind, lane, priority, state, params, created_at, finished_at) VALUES
		('old','tts','gpu',0,'succeeded','{"model":"custom"}',0,9),
		('cutoff','tts','gpu',0,'succeeded','{"model":"custom"}',0,10),
		('keep','download','gpu',0,'succeeded','{}',0,1)`); err != nil {
		t.Fatal(err)
	}
	// A later success outside the candidates still supersedes the old one.
	for _, want := range []int64{1, 0} {
		n, err := s.PruneJobs(ctx, time.UnixMilli(10), []string{"download"}, nil)
		if n != want || err != nil {
			t.Fatalf("pruned %d, want %d: %v", n, want, err)
		}
	}
}
