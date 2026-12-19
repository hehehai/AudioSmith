package main

import (
	"strings"
	"unicode/utf8"
)

// scriptSearch shares lower-case scripts on demand for History and ⌘K.
// The raw text is the key so replacing a script under the same ID never
// reuses stale folded text. Short ASCII queries and uncased scripts
// (Chinese/Japanese) match without lowering or allocating.
type scriptSearch struct {
	words map[string]string
	bytes int
}

func (s *scriptSearch) forget(text string) {
	s.bytes -= len(s.words[text])
	delete(s.words, text)
}

func (s *scriptSearch) matcher(q string) func(string) bool {
	q = strings.ToLower(q)
	upper := strings.ToUpper(q)
	// Uncased queries (e.g. Chinese) can search the original bytes, except
	// that ToLower also maps ẞ to ß and malformed UTF-8 to the replacement rune.
	if upper == q && !strings.ContainsAny(q, "ß\uFFFD") {
		return func(text string) bool { return strings.Contains(text, q) }
	}
	if len(q) <= 64 && len(q) == utf8.RuneCountInString(q) {
		// Prefer a less frequent English letter as the anchor.
		at := strings.IndexAny(q, "bcdfgjklmpquvwxyz")
		if at < 0 {
			at = 0
		}
		lo, hi := q[at], upper[at]
		hasI, hasK := strings.Contains(q, "i"), strings.Contains(q, "k")
		return func(text string) bool {
			if scriptContains(text, q, at, lo) || hi != lo && scriptContains(text, q, at, hi) {
				return true
			}
			// These are the only non-ASCII runes that lower into ASCII.
			if hasI && strings.Contains(text, "İ") || hasK && strings.Contains(text, "K") {
				return s.containsLower(text, q)
			}
			return false
		}
	}
	return func(text string) bool { return s.containsLower(text, q) }
}

func scriptContains(text, q string, at int, anchor byte) bool {
	for len(text) >= len(q) {
		windows := len(text) - len(q) + 1
		i := strings.IndexByte(text[at:at+windows], anchor)
		if i < 0 {
			return false
		}
		// At equal byte lengths, only ASCII can fold to an ASCII query.
		if strings.EqualFold(text[i:i+len(q)], q) {
			return true
		}
		text = text[i+1:]
	}
	return false
}

func (s *scriptSearch) containsLower(text, q string) bool {
	v, ok := s.words[text]
	if !ok {
		v = strings.ToLower(text)
		if s.bytes+len(v) <= 16<<20 && len(s.words) < 65536 {
			if s.words == nil {
				s.words = make(map[string]string)
			}
			s.words[text] = v
			s.bytes += len(v)
		}
	}
	return strings.Contains(v, q)
}
