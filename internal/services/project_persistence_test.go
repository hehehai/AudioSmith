package services

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
	"github.com/hehehai/AudioSmith/internal/workflow"
)

// Exercises a repeated edit, including SQLite and rebuilding the summary.
func BenchmarkProjectPersistence(b *testing.B) {
	db, err := sqlitestore.Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	projects := &Projects{store: db.Projects(), bus: core.NewBus(), now: time.Now}
	lib := newLibrary(Config{Store: db}, projects)
	for _, kind := range []core.ProjectKind{core.ProjectAudiobook, core.ProjectStory} {
		d := LongformDoc{Kind: kind, Title: "Book"}
		const line = "One day, there was a cat named Kitty."
		if kind == core.ProjectStory {
			for range 1000 {
				d.Lines = append(d.Lines, StoryLine{Text: line})
			}
		} else {
			d.Script = strings.Repeat("[voice:Mara] "+line+"\n\n", 4000)
		}
		p, err := lib.SaveDoc(ctx, core.Project{}, d)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(string(kind), func(b *testing.B) {
			for b.Loop() {
				if _, err := lib.SaveDoc(ctx, p, d); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	wfs := NewWorkflows(WorkflowsConfig{Store: db.Workflows()})
	w, err := wfs.Save(ctx, &workflow.Workflow{Name: "Workflow"})
	if err != nil {
		b.Fatal(err)
	}
	doc := []byte(`{"text":"` + strings.Repeat("abcdefgh", 1<<16) + `"}`)
	if err := db.Workflows().PutRun(ctx, store.WorkflowRecord{ID: w.ID, Run: doc}); err != nil {
		b.Fatal(err)
	}
	b.Run("workflow", func(b *testing.B) {
		for b.Loop() {
			if _, err := wfs.Save(ctx, w); err != nil {
				b.Fatal(err)
			}
		}
	})
	if err := db.Documents().Put(ctx, "draft:book", doc); err != nil {
		b.Fatal(err)
	}
	b.Run("read", func(b *testing.B) {
		for b.Loop() {
			if _, ok, err := db.Documents().Get(ctx, "draft:book"); err != nil || !ok {
				b.Fatalf("%v %v", ok, err)
			}
		}
	})
	b.Run("write", func(b *testing.B) {
		for b.Loop() {
			if err := db.Documents().Put(ctx, "draft:book", doc); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// On startup a library of finished books needs no manifests for Sweep.
func BenchmarkSweepFinishedBooks(b *testing.B) {
	dir := b.TempDir()
	db, err := sqlitestore.Open(ctx, dir)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	s := &Longform{renders: db.Renders(), dataDir: dir, render: &renderer{dataDir: dir}}
	body := []byte(`{"text":"` + strings.Repeat("abcdefgh", 8192) + `"}`)
	for i := range 64 {
		if err := s.renders.Put(ctx, core.Render{ID: strconv.Itoa(i), Kind: core.ProjectAudiobook, State: core.RenderDone, Body: body}); err != nil {
			b.Fatal(err)
		}
	}
	for b.Loop() {
		if n, err := s.Sweep(ctx); n != 0 || err != nil {
			b.Fatalf("sweep %d: %v", n, err)
		}
	}
}
