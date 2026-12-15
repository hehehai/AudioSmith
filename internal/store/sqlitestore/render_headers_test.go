package sqlitestore

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store"
)

func TestRenderHeaders(t *testing.T) {
	s := openTest(t, t.TempDir())
	if err := s.Projects().Put(ctx, core.Project{ID: "p", Kind: core.ProjectAudiobook}); err != nil {
		t.Fatal(err)
	}
	const body = `{"chapters":["序章"],"output":{"file":"book.wav"}}`
	now := time.Unix(100, 0)
	book := core.Render{ID: "book", ProjectID: "p", Kind: core.ProjectAudiobook, Title: "Book", State: core.RenderDone,
		AudioSeconds: 3.5, CreatedAt: now, UpdatedAt: now.Add(time.Minute)}
	draft := core.Render{ID: "draft", Kind: core.ProjectStory, Title: "Draft", State: core.RenderStopped,
		CreatedAt: now, UpdatedAt: now}
	preview := core.Render{ID: "preview", ProjectID: "p", Kind: core.ProjectAudiobook, Title: "Preview", State: core.RenderDone,
		Audition: true, CreatedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second)}
	renders := s.Renders()
	for _, r := range []core.Render{book, preview, draft} {
		r.Body = []byte(body)
		if err := renders.Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		query store.RenderQuery
		want  []core.Render
	}{
		{store.RenderQuery{Headers: true}, []core.Render{draft, book}},
		{store.RenderQuery{Headers: true, Auditions: true}, []core.Render{preview, draft, book}},
		{store.RenderQuery{Headers: true, Light: true, Auditions: true}, []core.Render{preview, draft, book}},
		{store.RenderQuery{Headers: true, ProjectID: "p"}, []core.Render{book}},
		{store.RenderQuery{Headers: true, States: []core.RenderState{core.RenderStopped}}, []core.Render{draft}},
		{store.RenderQuery{Headers: true, Auditions: true, Limit: 1}, []core.Render{preview}},
	} {
		got, err := renders.List(ctx, tc.query)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("query %+v: got %+v, want %+v: %v", tc.query, got, tc.want, err)
		}
	}
	light, err := renders.List(ctx, store.RenderQuery{Light: true})
	if err != nil || len(light) != 2 || string(light[0].Body) != body || string(light[1].Body) != `{"output":{"file":"book.wav"}}` {
		t.Errorf("light: %+v: %v", light, err)
	}
	for _, id := range []string{book.ID, draft.ID, preview.ID} {
		if got, err := renders.Get(ctx, id); err != nil || string(got.Body) != body {
			t.Errorf("get %s: %s: %v", id, got.Body, err)
		}
	}
}

func BenchmarkRenderList(b *testing.B) {
	s, err := Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	renders := s.Renders()
	const count, size = 16, 256 << 10
	body := []byte(`{"text":"` + strings.Repeat("x", size-len(`{"text":""}`)) + `"}`)
	for i := range count {
		r := core.Render{ID: fmt.Sprintf("book%d", i), Kind: core.ProjectAudiobook, Title: "Book", State: core.RenderDone,
			CreatedAt: time.Unix(int64(i), 0), UpdatedAt: time.Unix(int64(i), 0), Body: body}
		if err := renders.Put(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		q    store.RenderQuery
		want int
	}{
		{"Full", store.RenderQuery{}, size},
		{"Headers", store.RenderQuery{Headers: true}, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				rows, err := renders.List(ctx, tc.q)
				if err != nil || len(rows) != count || len(rows[0].Body) != tc.want {
					b.Fatalf("unexpected render list (%d rows): %v", len(rows), err)
				}
			}
		})
	}
}
