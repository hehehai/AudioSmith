package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

const takePageSize = 50

// Only the newest page is shared. Studio, Assets and ⌘K each keep at
// most one additional page while browsing older takes. Explicit choices
// (the Studio's latest take, the open details panel) survive paging.
type takePages struct {
	total, revision         int
	loading                 bool
	latest, detail          core.Take
	models                  []string
	modelsAsked             bool
	assets, studio, palette takePage
}

type takeFilter struct {
	query, model string
	starred      bool
}

type takePage struct {
	key             takeFilter
	index, count    int
	previous        time.Time // last take of previous page, for the mixed timeline
	rows            []core.Take
	cancel          context.CancelFunc // non-nil once requested
	loading, failed bool
}

func (p *takePage) clear() {
	if p.cancel != nil {
		p.cancel()
	}
	*p = takePage{}
}

func (a *app) paged() bool { return a.takePages.total > takePageSize && a.lib != nil }

// loadTakes reads only the newest page. If an event overtook that read,
// retry once for the whole burst, never resurrecting a deletion or undoing
// a star with the older snapshot.
func (a *app) loadTakes() {
	p := &a.takePages
	if p.loading {
		return
	}
	p.loading = true
	lib, rev := a.lib, p.revision
	a.background(func() {
		ctx := context.Background()
		recent, err := lib.svc.Takes.List(ctx, core.TakeQuery{Limit: takePageSize})
		total := len(recent)
		if err == nil && total == takePageSize {
			total, err = lib.store.TakeCount(ctx, core.TakeQuery{})
		}
		a.post(func() {
			p.loading = false
			if p.revision != rev {
				a.loadTakes()
				return
			}
			if err != nil {
				a.toastWarn(i18n.T("Could not read the history: %v", err))
				return
			}
			a.invalidateTakes()
			p.total, a.takes, a.scripts = total, recent, scriptSearch{}
			if a.lastClipID == "" && len(recent) > 0 {
				a.lastClipID = recent[0].ID
			}
		})
	})
}

// Page work is guarded by its request context, independent of the other
// two consumers. No view or widget value crosses to the worker.
func (a *app) fetchTakes(p *takePage, key takeFilter, index int, q core.TakeQuery) {
	if p.cancel != nil && key == p.key && index == p.index {
		return
	}
	p.clear()
	ctx, cancel := context.WithCancel(context.Background())
	*p = takePage{key: key, index: index, cancel: cancel, loading: true}
	assets := p == &a.takePages.assets
	lib := a.lib
	a.background(func() {
		var total int
		var err error
		if assets {
			total, err = lib.store.TakeCount(ctx, q)
			index = min(index, max(0, (total-1)/takePageSize))
			q.Offset = index * takePageSize
			if q.Offset > 0 {
				q.Offset--
				q.Limit++
			}
		}
		var rows []core.Take
		if err == nil && ctx.Err() == nil {
			rows, err = lib.svc.Takes.List(ctx, q)
		}
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			p.loading = false
			if err != nil {
				p.failed = true
				a.toastWarn(i18n.T("Could not search: %v", err))
				return
			}
			if index > 0 && len(rows) > 0 {
				p.previous = rows[0].CreatedAt
				rows = rows[1:]
			}
			p.index, p.count, p.rows = index, total, rows
			if assets {
				h := &a.history
				h.takeRows = nil
				h.searchFor, h.results = key.query, make(map[string]bool, len(rows))
				for i := range rows {
					h.results[rows[i].ID] = true
				}
			} else if p == &a.takePages.palette {
				a.paletteStale()
			}
		})
	})
}

func (a *app) invalidateTakes() {
	p := &a.takePages
	p.revision++
	p.models, p.modelsAsked = nil, false
	// Keep the current page number when a star changes or an item is
	// deleted. A changed filter, by contrast, starts at page one.
	key, index := p.assets.key, p.assets.index
	p.assets.clear()
	p.assets.key, p.assets.index = key, index
	p.studio.clear()
	p.palette.clear()
	a.history.takeRows, a.history.results, a.history.searchFor = nil, nil, ""
	a.paletteStale()
}

// Read the distinct model names only when visiting Assets, not at launch.
func (a *app) readTakeModels() {
	p := &a.takePages
	if !a.paged() || p.modelsAsked {
		return
	}
	p.modelsAsked = true
	db, rev := a.lib.store, p.revision
	a.background(func() {
		models, err := db.TakeModels(context.Background())
		a.post(func() {
			if rev != p.revision {
				return
			}
			if err != nil {
				a.toastWarn(i18n.T("Could not read the history: %v", err))
				return
			}
			p.models = models
		})
	})
}

func (a *app) searchTakes() { a.assetPage(0) }

func (a *app) assetPage(index int) {
	h, p := &a.history, &a.takePages.assets
	key := takeFilter{strings.TrimSpace(h.query), h.model, h.filter == 1}
	if key != p.key {
		index = 0
		h.results, h.searchFor = nil, ""
	}
	if a.lib == nil || !a.includesTakes() || key.query == "" && (!a.paged() || key == (takeFilter{}) && index == 0) {
		if p.cancel != nil {
			p.clear()
			h.takeRows, h.results, h.searchFor = nil, nil, ""
		}
		return
	}
	q := core.TakeQuery{Search: key.query, Starred: key.starred, Limit: takePageSize}
	if key.model != "" {
		if a.paged() && a.takePages.models == nil {
			return
		}
		q.Models = []string{}
		for _, repo := range a.takePages.models {
			if modelName(repo) == key.model {
				q.Models = append(q.Models, repo)
			}
		}
		for _, t := range a.takes {
			if modelName(t.Model) == key.model && !slices.Contains(q.Models, t.Model) {
				q.Models = append(q.Models, t.Model)
			}
		}
	}
	a.fetchTakes(p, key, index, q)
}

func (a *app) includesTakes() bool {
	h := &a.history
	return (h.kind == 0 || assetKinds[h.kind] == assetSpeech) && (h.source == 0 || assetSources[h.source] == "/studio")
}

func (a *app) assetTakes() []core.Take {
	if p := &a.takePages.assets; p.cancel != nil && !p.loading && !p.failed {
		return p.rows
	}
	return a.takes
}

func (a *app) assetTakeCount() int {
	if !a.includesTakes() {
		return 0
	}
	if p := &a.takePages.assets; p.cancel != nil {
		return p.count
	}
	return a.takePages.total
}

// Load an off-page take only on the action that needs its recipe. A
// concurrent change may have replaced or deleted it; resolve it again.
func (a *app) withTake(id string, fn func(*core.Take)) {
	if tk := a.findTake(id); tk != nil {
		fn(tk)
		return
	}
	svc, rev := a.lib.svc.Takes, a.takePages.revision
	a.background(func() {
		t, err := svc.Get(context.Background(), id)
		a.post(func() {
			if rev != a.takePages.revision {
				a.withTake(id, fn)
				return
			}
			if err != nil {
				a.toastWarn(i18n.T("Could not read the history: %v", err))
				return
			}
			fn(&t)
		})
	})
}
