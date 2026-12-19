package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
)

const takePageSize = 50

// takePages keeps only the newest takePageSize takes in RAM. History, Studio,
// Music and ⌘K each keep at most one independent cancelable query page for
// older or filtered takes, while explicit selections (Studio latest, Music
// latest, History details, Align take) survive paging.
type takePages struct {
	total, revision                int
	loading                        bool
	latest, detail                 core.Take
	musicLatest, align             core.Take
	detailLoading                  string
	detailCancel                   context.CancelFunc
	models                         []string
	musicModels                    []sqlitestore.TakeMusicModel
	modelsAsked                    bool
	studioLimit                    int // 0 means studioHistoryMax
	assets, studio, palette, music takePage
}

type takeFilter struct {
	query, model string
	starred      bool
	origin       string // "", core.TakeMusic, or "speech"
	limit        int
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

func (p *takePages) stopDetailLoad() {
	if p.detailCancel != nil {
		p.detailCancel()
		p.detailCancel = nil
	}
	p.detailLoading = ""
}

func (a *app) paged() bool { return a.takePages.total > takePageSize && a.lib != nil }

func (a *app) studioHistoryLimit() int {
	if a.takePages.studioLimit > studioHistoryMax {
		return a.takePages.studioLimit
	}
	return studioHistoryMax
}

// loadTakes reads only the newest page. If an event overtook that read,
// retry once for the whole burst, never resurrecting a deletion or undoing
// a star with an older snapshot.
func (a *app) loadTakes() {
	p := &a.takePages
	if p.loading || a.lib == nil {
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
			if a.lastClipID == "" {
				for _, tk := range recent {
					if tk.Origin != core.TakeMusic && tk.Music == nil {
						a.lastClipID, p.latest = tk.ID, tk
						break
					}
				}
			}
		})
	})
}

// fetchTakes runs a cancelable page query for one consumer without blocking
// or interfering with the others. Stale replies after cancellation are dropped.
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
			if assets && index > 0 && len(rows) > 0 {
				p.previous = rows[0].CreatedAt
				rows = rows[1:]
			}
			p.index, p.count, p.rows = index, total, rows
			if assets {
				h := &a.history
				h.takeRows = nil
				h.takeRev++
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
	p.models, p.musicModels, p.modelsAsked = nil, nil, false
	p.stopDetailLoad()
	// Keep the current page number when a star changes or an item is
	// deleted. A changed filter, by contrast, starts at page one.
	key, index := p.assets.key, p.assets.index
	p.assets.clear()
	p.assets.key, p.assets.index = key, index
	p.studio.clear()
	p.palette.clear()
	p.music.clear()
	a.history.takeRows, a.history.results, a.history.searchFor = nil, nil, ""
	a.history.takeRev++
	a.paletteStale()
}

// stopTakeQueries cancels transient page fetches on navigation or quit.
func (a *app) stopTakeQueries() {
	p := &a.takePages
	p.stopDetailLoad()
	p.palette.clear()
	if p.studio.loading {
		p.studio.clear()
	}
	p.studioLimit = 0
	if p.music.loading {
		p.music.clear()
	}
	if p.assets.loading {
		key, index := p.assets.key, p.assets.index
		p.assets.clear()
		p.assets.key, p.assets.index = key, index
	}
}

// readTakeModels reads distinct take models only when visiting History, not at launch.
func (a *app) readTakeModels() {
	p := &a.takePages
	if !a.paged() || p.modelsAsked {
		return
	}
	p.modelsAsked = true
	db, rev := a.lib.store, p.revision
	a.background(func() {
		ctx := context.Background()
		models, err := db.TakeModels(ctx)
		var musicModels []sqlitestore.TakeMusicModel
		if err == nil {
			musicModels, err = db.TakeMusicModels(ctx)
		}
		a.post(func() {
			if rev != p.revision {
				return
			}
			if err != nil {
				a.toastWarn(i18n.T("Could not read the history: %v", err))
				return
			}
			if models == nil {
				models = []string{}
			}
			p.models, p.musicModels = models, musicModels
		})
	})
}

func (a *app) searchTakes() { a.assetPage(0) }

// assetTakeOrigin returns the take origin constraint for the current History
// type/source filters, and whether takes can match at all.
func (a *app) assetTakeOrigin() (string, bool) {
	h := &a.history
	kind := assetKinds[min(max(h.kind, 0), len(assetKinds)-1)]
	src := assetSources[min(max(h.source, 0), len(assetSources)-1)]
	if kind == "" && src == "" {
		return "", true
	}
	if (kind == "" || kind == assetSpeech) && (src == "" || src == "/studio") {
		return "speech", true
	}
	if (kind == "" || kind == assetMusic) && (src == "" || src == "/music") {
		return core.TakeMusic, true
	}
	return "", false
}

func (a *app) assetModelFilter(name string) (models, musicModels []string, musicOnly bool) {
	models = []string{}
	addRepo := func(repo string) {
		if !slices.Contains(models, repo) {
			models = append(models, repo)
		}
	}
	addMusicID := func(id string) {
		if !slices.Contains(musicModels, id) {
			musicModels = append(musicModels, id)
		}
	}
	speechMatched := false
	for _, repo := range a.takePages.models {
		if modelName(repo) == name {
			addRepo(repo)
			speechMatched = true
		}
	}
	for _, mm := range a.takePages.musicModels {
		tk := core.Take{Model: mm.Model, Origin: core.TakeMusic, Music: &core.TakeMusicMeta{ModelID: mm.ModelID}}
		if takeModelName(&tk) == name {
			addRepo(mm.Model)
			addMusicID(mm.ModelID)
		}
	}
	for i := range a.takes {
		tk := &a.takes[i]
		if takeModelName(tk) != name {
			continue
		}
		addRepo(tk.Model)
		if tk.Origin == core.TakeMusic || tk.Music != nil {
			var mid string
			if tk.Music != nil {
				mid = tk.Music.ModelID
			}
			addMusicID(mid)
		} else {
			speechMatched = true
		}
	}
	return models, musicModels, len(musicModels) > 0 && !speechMatched
}

func (a *app) assetPage(index int) {
	h, p := &a.history, &a.takePages.assets
	origin, ok := a.assetTakeOrigin()
	key := takeFilter{query: strings.TrimSpace(h.query), model: h.model, starred: h.filter == 1, origin: origin}
	if key != p.key {
		index = 0
		h.results, h.searchFor = nil, ""
	}
	if a.lib == nil || !ok || key.query == "" && (!a.paged() || key == (takeFilter{}) && index == 0) {
		if p.cancel != nil {
			p.clear()
			h.takeRows, h.results, h.searchFor = nil, nil, ""
			h.takeRev++
		}
		return
	}
	q := core.TakeQuery{Search: key.query, Starred: key.starred, Limit: takePageSize}
	switch origin {
	case core.TakeMusic:
		q.Origin = core.TakeMusic
	case "speech":
		q.ExcludeOrigin = core.TakeMusic
	}
	if key.model != "" {
		if a.paged() && a.takePages.models == nil {
			return
		}
		models, musicModels, musicOnly := a.assetModelFilter(key.model)
		q.Models = models
		if musicOnly {
			q.MusicModels = musicModels
		}
	}
	a.fetchTakes(p, key, index, q)
}

func (a *app) assetTakes() []core.Take {
	if p := &a.takePages.assets; p.cancel != nil && !p.loading && !p.failed {
		return p.rows
	}
	return a.takes
}

func (a *app) assetTakeCount() int {
	if _, ok := a.assetTakeOrigin(); !ok {
		return 0
	}
	if p := &a.takePages.assets; p.cancel != nil {
		return p.count
	}
	return a.takePages.total
}

// loadSelectedTake fetches an off-page take selected by ID (e.g. from an old
// link or external reference) so the History details pane and audio playback
// work even when the take is outside the newest 50 hot takes.
func (a *app) loadSelectedTake(id string) {
	p := &a.takePages
	if id == "" || a.lib == nil || a.findTake(id) != nil || p.detailLoading == id {
		return
	}
	p.stopDetailLoad()
	ctx, cancel := context.WithCancel(context.Background())
	p.detailLoading, p.detailCancel = id, cancel
	svc, rev := a.lib.svc.Takes, p.revision
	a.background(func() {
		defer cancel()
		t, err := svc.Get(ctx, id)
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			p.detailLoading, p.detailCancel = "", nil
			if a.history.selected != id {
				return
			}
			if rev != p.revision {
				a.loadSelectedTake(id)
				return
			}
			if err != nil {
				if errors.Is(err, core.ErrNotFound) {
					a.history.selected = ""
				} else {
					a.toastWarn(i18n.T("Could not read the history: %v", err))
				}
				return
			}
			p.detail = t
		})
	})
}

// withTake loads an off-page take only on the action that needs its recipe.
// A concurrent change may have replaced or deleted it; resolve it again.
func (a *app) withTake(id string, fn func(*core.Take)) {
	if tk := a.findTake(id); tk != nil {
		fn(tk)
		return
	}
	if a.lib == nil {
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
