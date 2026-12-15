package services

// Reclaiming the room longform renders take (code review 1102 H1): a
// project's unfinished renders go with it, a finished render replaces the
// project's older unfinished attempts, and a sweep (at startup, then
// daily) removes render folders without a record, unfinished renders of
// no project, and keeps the chunk cache within its limits.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store"
)

const (
	// orphanRenderAge is how long an unfinished render whose project was
	// deleted stays for Resume. A draft's render (a page never saved as
	// a project) is no orphan: the draft resumes it (code review 1103
	// M-2).
	orphanRenderAge = 7 * 24 * time.Hour
	// strayDirAge is how old a render folder without a record must be to
	// go (a render being started makes its folder before its record).
	strayDirAge = time.Hour
)

// unfinished are the states of renders that ended without a book.
var unfinished = []core.RenderState{core.RenderFailed, core.RenderStopped}

// DropProject deletes project id's unfinished renders (its finished books
// stay, as the delete confirmation says) and returns how many went; a
// running one is left (the app refuses to delete the project first).
// The chunk cache is trimmed to its limits unless another render runs:
// its plan may count on chunks not read yet (code review 1103 L-6).
func (s *Longform) DropProject(ctx context.Context, project string) (int, error) {
	if project == "" {
		return 0, nil
	}
	// A terminal Put may still be in flight (or have failed). Include
	// running records and check their live state under the writer lock.
	states := []core.RenderState{core.RenderRunning, core.RenderFailed, core.RenderStopped}
	l, err := s.renders.List(ctx, store.RenderQuery{Headers: true, ProjectID: project, States: states, Auditions: true})
	if err != nil {
		return 0, err
	}
	n, err := s.deleteAll(ctx, l)
	if n > 0 {
		s.pruneIdle(ctx, "")
	}
	return n, err
}

// deleteAll deletes renders, going on past the ones that fail.
func (s *Longform) deleteAll(ctx context.Context, l []core.Render) (int, error) {
	var errs []error
	n := 0
	for _, r := range l {
		if deleted, err := s.delete(ctx, r.ID, true); deleted {
			n++
		} else if err != nil && !errors.Is(err, core.ErrNotFound) {
			errs = append(errs, err)
		}
	}
	return n, errors.Join(errs...)
}

// dropSuperseded deletes the unfinished renders of done's project made
// before it: a finished book replaces the attempts that came before.
func (s *Longform) dropSuperseded(ctx context.Context, done core.Render) {
	if done.ProjectID == "" || done.Audition {
		return
	}
	l, err := s.renders.List(ctx, store.RenderQuery{Headers: true, ProjectID: done.ProjectID, States: unfinished})
	if err != nil {
		return
	}
	var old []core.Render
	for _, r := range l {
		if r.ID != done.ID && r.CreatedAt.Before(done.CreatedAt) {
			old = append(old, r)
		}
	}
	if n, _ := s.deleteAll(ctx, old); n > 0 {
		s.logf("longform: %q is done: removed %d earlier unfinished renders", done.Title, n)
	}
}

// Sweep removes what renders left behind: folders in renders/ no record
// names (older than strayDirAge), unfinished renders whose project was
// deleted older than orphanRenderAge (not a draft's: orphanOf), and
// chunks beyond the cache's limits. It returns
// how many renders and folders went. Call it once the renders are
// reconciled (after Reconcile), at startup and daily.
func (s *Longform) Sweep(ctx context.Context) (int, error) {
	all, err := s.renders.List(ctx, store.RenderQuery{Headers: true, Auditions: true})
	if err != nil {
		return 0, err
	}
	known := map[string]bool{}
	var orphans []core.Render
	for _, r := range all {
		known[r.ID] = true
		state := r.State
		s.mu.Lock()
		if lr := s.live[r.ID]; lr != nil {
			state = lr.rec.State
		}
		s.mu.Unlock()
		if r.ProjectID == "" && !r.Audition && (state == core.RenderFailed || state == core.RenderStopped) &&
			s.now().Sub(r.UpdatedAt) > orphanRenderAge {
			// Only these candidates need their manifests. Leave a changed
			// record for the next sweep.
			cur, err := s.renders.Get(ctx, r.ID)
			if err == nil && cur.ProjectID == "" && !cur.Audition && cur.State == r.State && cur.UpdatedAt.Equal(r.UpdatedAt) && orphanOf(cur) {
				orphans = append(orphans, r)
			}
		}
	}
	n, err := s.deleteAll(ctx, orphans)
	root := filepath.Join(s.dataDir, "renders")
	ents, _ := os.ReadDir(root)
	for _, e := range ents {
		if !e.IsDir() || known[e.Name()] {
			continue
		}
		if fi, ierr := e.Info(); ierr == nil && time.Since(fi.ModTime()) > strayDirAge {
			if os.RemoveAll(filepath.Join(root, e.Name())) == nil {
				n++
			}
		}
	}
	s.pruneIdle(ctx, "")
	if n > 0 {
		s.logf("longform: swept %d unfinished renders and stray folders", n)
	}
	return n, err
}

// ChunkDir is the longform chunk cache's folder (Settings → Storage).
func (s *Longform) ChunkDir() string { return s.render.longformChunkDir() }

// orphanOf reports whether r, a render with no project, had one, since
// deleted (the store sets project_id NULL; the manifest keeps it), not a
// draft's (its manifest names none).
func orphanOf(r core.Render) bool {
	var body struct {
		Spec struct {
			Project string `json:"project"`
		} `json:"spec"`
	}
	return json.Unmarshal(r.Body, &body) == nil && body.Spec.Project != ""
}

// rendering checks both jobs already running after restart (only in
// storage) and ones starting now (only in memory). Live state wins.
func (s *Longform) rendering(ctx context.Context, except string, auditions bool) (string, bool, error) {
	running, err := s.renders.List(ctx, store.RenderQuery{Headers: true, Auditions: auditions, States: []core.RenderState{core.RenderRunning}})
	if err != nil {
		return "", false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range running {
		if r.ID != except && s.live[r.ID] == nil {
			return r.Title, true, nil
		}
	}
	for id, lr := range s.live {
		if id != except && (auditions || !lr.rec.Audition) && lr.rec.State == core.RenderRunning {
			return lr.rec.Title, true, nil
		}
	}
	return "", false, nil
}

// pruneIdle checks again at deletion time, not when the sweep listed the
// records. Assembly no longer reads its own chunks but must still leave
// other renders (including auditions) alone. New runs reserve their slot
// under the same lock; never hold the live-state mutex during file I/O.
func (s *Longform) pruneIdle(ctx context.Context, assembled string) {
	s.render.pruneChunksMu.Lock()
	defer s.render.pruneChunksMu.Unlock()
	if _, busy, err := s.rendering(ctx, assembled, true); err == nil && !busy && ctx.Err() == nil {
		s.render.pruneLongformChunks()
	}
}

// ClearChunks empties the longform chunk cache and returns the bytes it
// freed; it refuses (core.ErrBusy) while a render runs: its chapters
// read and write chunks.
func (s *Longform) ClearChunks(ctx context.Context) (int64, error) {
	s.render.pruneChunksMu.Lock()
	defer s.render.pruneChunksMu.Unlock()
	title, busy, err := s.rendering(ctx, "", true)
	if err != nil {
		return 0, err
	}
	if busy {
		return 0, fmt.Errorf("longform: %q is rendering: %w", title, core.ErrBusy)
	}
	dir := s.render.longformChunkDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	var freed int64
	for _, e := range ents {
		path := filepath.Join(dir, e.Name())
		var size int64
		if fi, err := e.Info(); err == nil {
			size = fi.Size()
		}
		if os.RemoveAll(path) == nil {
			freed += size
		}
	}
	return freed, nil
}
