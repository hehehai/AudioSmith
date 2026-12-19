package hub

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hehehai/AudioSmith/internal/catalog"
)

// Exercise the built-in catalogue, including shared tokenizer repos,
// without touching the real model library or downloading any weights.
func BenchmarkCatalogueStatus(b *testing.B) {
	entries := catalog.Builtin().Entries
	for _, kind := range []string{"Empty", "Moved"} {
		b.Run(kind, func(b *testing.B) {
			dirs := []string{b.TempDir()}
			if kind == "Moved" {
				dirs = append(dirs, b.TempDir())
				for _, e := range entries {
					if len(e.Aux) == 0 {
						continue
					}
					putSnapshot(b, dirs[1], e.Repo, e.Revision, e.Files)
					for _, a := range e.Aux {
						putSnapshot(b, dirs[0], a.Repo, a.Revision, a.Files)
					}
				}
			}
			b.Run("StatusesIn", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					StatusesIn(dirs, entries)
				}
			})
			b.Run("PerEntryStatusIn", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					for _, e := range entries {
						_, _ = StatusIn(dirs, e)
					}
				}
			})
		})
	}
}

func putSnapshot(t testing.TB, dir, repo, revision string, files []catalog.File) {
	t.Helper()
	if len(files) == 0 {
		files = []catalog.File{{Path: "model.bin"}}
	}
	for _, f := range files {
		p := filepath.Join(RepoDir(dir, repo), "snapshots", revision, f.Path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func BenchmarkRemovedRepos(b *testing.B) {
	var repos []string
	for _, r := range catalog.Builtin().Removed {
		repos = append(repos, r.Repos()...)
	}
	dir := b.TempDir()
	b.ReportAllocs()
	for b.Loop() {
		_, _ = Leftovers(dir, repos, Family{})
	}
}

func BenchmarkPlanProbe(b *testing.B) {
	c := New(Options{CacheDir: b.TempDir()})
	f := remoteFile{File: catalog.File{Size: 1234}, blob: "0123456789abcdef0123456789abcdef01234567"}
	b.ReportAllocs()
	for b.Loop() {
		c.have("a/repo", f)
	}
}
