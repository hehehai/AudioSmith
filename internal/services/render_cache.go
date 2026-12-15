package services

// The chunk cache's pruning (LRU under its cap).

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// pruneEvery is how often pruneCache walks the chunk cache at most: every
// render ends with it (a dub's every line), and walking 10,000 chunks
// takes 10 ms or more (review #102). The cache may pass its cap by what
// renders write meanwhile.
const pruneEvery = time.Minute

// pruneCache keeps the chunk cache under its cap, dropping the least
// recently used chunks; at most once every pruneEvery.
func (r *renderer) pruneCache() {
	r.pruneMu.Lock()
	if !r.pruneAt.IsZero() && time.Since(r.pruneAt) < pruneEvery {
		r.pruneMu.Unlock()
		return
	}
	r.pruneAt = time.Now()
	r.pruneMu.Unlock()
	limit := r.cacheMax
	if limit <= 0 {
		limit = 2 << 30
	}
	var files []cachedChunk
	filepath.WalkDir(r.chunkDir(), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".wav") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			files = append(files, cachedChunk{path, fi.Size(), fi.ModTime()})
		}
		return nil
	})
	trimChunks(files, limit, false)
}

type cachedChunk struct {
	path string
	size int64
	at   time.Time
}

// trimChunks leaves ten percent headroom after exceeding the cache cap.
func trimChunks(files []cachedChunk, limit int64, dialogue bool) {
	var total int64
	for _, f := range files {
		total += f.size
	}
	if total <= limit {
		return
	}
	slices.SortFunc(files, func(a, b cachedChunk) int { return a.at.Compare(b.at) })
	for _, f := range files {
		if total <= limit*9/10 {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
			if dialogue {
				os.Remove(f.path + ".codes")
			}
		}
	}
}
