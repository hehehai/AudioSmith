package main

import (
	"testing"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/hub"
)

// TestRefreshModelsSinglePost verifies that refreshModels publishes the entire
// catalogue in a single UI post callback (eliminating the 30+ post storm) and
// discards stale scans superseded by a newer per-model read or setLocal call.
func TestRefreshModelsSinglePost(t *testing.T) {
	a, _, _ := newTestApp(t)
	useFakeHub(t, a)
	var posts []func()
	a.postQueue = func(fn func()) { posts = append(posts, fn) }
	defer func() { a.postQueue = nil }()

	entries := catalog.Builtin().Entries
	if len(entries) < 20 {
		t.Fatalf("expected >= 20 catalogue entries, got %d", len(entries))
	}
	for _, e := range entries {
		a.model(e).known = false
	}

	a.refreshModels()
	// One batch callback for all catalogue entries, plus one for removed leftovers.
	if len(posts) != 2 {
		t.Fatalf("got %d post callbacks for %d models; want 2 (1 batch + 1 removed)", len(posts), len(entries))
	}

	e := entries[0]
	a.refreshModel(e)
	if len(posts) != 3 {
		t.Fatalf("expected 1 single-model post callback, got %d total", len(posts))
	}

	// Older catalogue scan completes first: must NOT overwrite the model with a newer readID.
	posts[0]()
	if a.model(e).known {
		t.Error("superseded catalogue scan published stale result for newer single-model read")
	}
	for _, other := range entries[1:] {
		if !a.model(other).known {
			t.Fatalf("batch scan did not populate status for %s", other.ID)
		}
	}

	// Newer single-model read completes.
	posts[2]()
	if !a.model(e).known {
		t.Fatal("newer single-model read was not applied")
	}
	posts[1]() // removed scan

	// A direct setLocal update supersedes an in-flight catalogue scan.
	posts = nil
	a.refreshModels()
	a.setLocal(e, hub.Local{State: hub.Downloaded, Snapshot: "new-snapshot"}, nil)
	for _, fn := range posts {
		fn()
	}
	if a.model(e).local.Snapshot != "new-snapshot" {
		t.Error("stale catalogue scan replaced newer local state")
	}
}
