package main

import "container/list"

const (
	// coverCacheMax bounds decoded cover thumbnails kept in memory.
	coverCacheMax = 32
	// coverMaxSide caps decoded cover dimensions (in pixels) to thumbnail size
	// so multi-megapixel PNG/JPEG covers never sit in RAM as huge RGBA buffers.
	coverMaxSide = 512
	// peaksCacheMax bounds take waveform peaks cached in memory.
	peaksCacheMax = 256
)

type lruEntry[K comparable, V any] struct {
	key K
	val V
}

// lruCache is a bounded least-recently-used cache (main thread only).
type lruCache[K comparable, V any] struct {
	cap   int
	order *list.List
	items map[K]*list.Element
}

func newLRUCache[K comparable, V any](capacity int) *lruCache[K, V] {
	return &lruCache[K, V]{
		cap:   max(capacity, 1),
		order: list.New(),
		items: make(map[K]*list.Element),
	}
}

func (c *lruCache[K, V]) get(key K) (V, bool) {
	if c == nil {
		var zero V
		return zero, false
	}
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		return el.Value.(*lruEntry[K, V]).val, true
	}
	var zero V
	return zero, false
}

func (c *lruCache[K, V]) put(key K, val V) {
	if c == nil {
		return
	}
	if el, ok := c.items[key]; ok {
		el.Value.(*lruEntry[K, V]).val = val
		c.order.MoveToFront(el)
		return
	}
	el := c.order.PushFront(&lruEntry[K, V]{key: key, val: val})
	c.items[key] = el
	for c.order.Len() > c.cap {
		back := c.order.Back()
		if back == nil {
			break
		}
		c.order.Remove(back)
		delete(c.items, back.Value.(*lruEntry[K, V]).key)
	}
}

func (c *lruCache[K, V]) delete(key K) {
	if c == nil {
		return
	}
	if el, ok := c.items[key]; ok {
		c.order.Remove(el)
		delete(c.items, key)
	}
}

func (c *lruCache[K, V]) len() int {
	if c == nil {
		return 0
	}
	return c.order.Len()
}

// lruIndex tracks recency for an external map[K]V so callers (and tests) can
// continue inspecting the map directly while keeping its size bounded.
type lruIndex[K comparable] struct {
	order *list.List
	elems map[K]*list.Element
}

func (l *lruIndex[K]) touch(key K) {
	if l.order == nil {
		l.order = list.New()
		l.elems = make(map[K]*list.Element)
	}
	if el, ok := l.elems[key]; ok {
		l.order.MoveToFront(el)
		return
	}
	l.elems[key] = l.order.PushFront(key)
}

func (l *lruIndex[K]) evict(limit int) (victims []K) {
	if l.order == nil {
		return nil
	}
	for l.order.Len() > limit {
		back := l.order.Back()
		if back == nil {
			break
		}
		k := back.Value.(K)
		l.order.Remove(back)
		delete(l.elems, k)
		victims = append(victims, k)
	}
	return victims
}

func (l *lruIndex[K]) remove(key K) {
	if l.elems == nil {
		return
	}
	if el, ok := l.elems[key]; ok {
		l.order.Remove(el)
		delete(l.elems, key)
	}
}

// getPeaks looks up a take's cached waveform peaks and marks it recently used.
func (a *app) getPeaks(id string) ([]float32, bool) {
	p, ok := a.peaks[id]
	if ok {
		a.peaksLRU.touch(id)
	}
	return p, ok
}

// putPeaks stores a take's waveform peaks and evicts least-recently-used
// entries once a.peaks exceeds peaksCacheMax.
func (a *app) putPeaks(id string, p []float32) {
	if a.peaks == nil {
		a.peaks = map[string][]float32{}
	}
	a.peaks[id] = p
	a.peaksLRU.touch(id)
	for _, victim := range a.peaksLRU.evict(peaksCacheMax) {
		delete(a.peaks, victim)
	}
}

// deletePeaks removes a take's cached waveform peaks from both map and LRU.
func (a *app) deletePeaks(id string) {
	delete(a.peaks, id)
	a.peaksLRU.remove(id)
}
