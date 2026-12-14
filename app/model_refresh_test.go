package main

import (
	"testing"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/hub"
)

// Simulate a slow directory scan completing after a newer per-model read.
func TestModelRefreshBatch(t *testing.T) {
	a, _, _ := newTestApp(t)
	useFakeHub(t, a)
	var posts []func()
	a.postQueue = func(fn func()) { posts = append(posts, fn) }
	defer func() { a.postQueue = nil }()
	entries := catalog.Builtin().Entries
	for _, e := range entries {
		a.model(e).known = false
	}
	a.refreshModels()
	// One complete catalogue, and one separately timed leftovers scan.
	if len(posts) != 2 {
		t.Fatalf("got %d callbacks for %d models", len(posts), len(entries))
	}
	e := entries[0]
	a.refreshModel(e)
	if len(posts) != 3 {
		t.Fatalf("expected one single-model update, got %d total callbacks", len(posts))
	}
	posts[0]()
	if a.model(e).known {
		t.Error("a superseded scan published a stale result")
	}
	for _, other := range entries[1:] {
		if !a.model(other).known {
			t.Fatalf("no status for %s", other.ID)
		}
	}
	posts[2]()
	if !a.model(e).known {
		t.Fatal("newer status was not applied")
	}
	posts[1]()
	posts = nil
	a.refreshModels()
	a.setLocal(e, hub.Local{State: hub.Downloaded, Snapshot: "new-snapshot"}, nil)
	for _, fn := range posts {
		fn()
	}
	if a.model(e).local.Snapshot != "new-snapshot" {
		t.Error("stale scan replaced newer local state")
	}
}
