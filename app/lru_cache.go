package main

import "container/list"

const (
	// coverCacheMax bounds decoded cover thumbnails kept in memory.
	coverCacheMax = 32
	// coverMaxSide caps decoded cover dimensions (in pixels) to thumbnail size
	// so multi-megapixel PNG/JPEG covers never sit in RAM as huge RGBA buffers.
	coverMaxSide = 512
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
