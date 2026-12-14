package main

import (
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/hehehai/AudioSmith/internal/core"
)

func TestScriptSearch(t *testing.T) {
	for _, q := range []string{
		"", "Hello", "hi", "K", "s", "sS", "i", "iKe", "?Tea", "MiXeD", "aab", "1 - a", "123", "!",
		"上班", "CAFÉ", "Hello世界", "Δ", "σ", "ς", "ß", "Straße", "\xff", "\uFFFD", "東京\uFFFD",
		strings.Repeat("a", 64), strings.Repeat("a", 65),
	} {
		var s scriptSearch
		match := s.matcher(q)
		for _, text := range []string{
			"", "a", "hello", "HellO", "aaaB", "ab aAb", "??TEA", "1 - A", "上班123!", "京MiXed", "Hello世界",
			"hİ", "K", "İKE", "ı", "ſſ", "ΔΣς", "Café", "CAFE\u0301", "STRAẞE", "東京\xfe", "\uFFFD",
			strings.Repeat("A", 64), strings.Repeat("A", 65),
		} {
			want := strings.Contains(strings.ToLower(text), strings.ToLower(q))
			if cold, warm := match(text), match(text); cold != want || warm != want {
				t.Errorf("query %q in %q: cold %v, warm %v, want %v", q, text, cold, warm, want)
			}
		}
	}
}

// Check the ASCII and uncased shortcuts against the toolchain's full set of
// case mappings, including ones that don't round-trip through ToUpper.
func TestScriptSearchUnicode(t *testing.T) {
	var s scriptSearch
	for _, cr := range unicode.CaseRanges {
		for r := rune(cr.Lo); r <= rune(cr.Hi); r++ {
			if lower := unicode.ToLower(r); lower != r && !s.matcher(string(lower))(string(r)) {
				t.Errorf("query %U missed %U", lower, r)
			}
		}
	}
}

func TestScriptSearchBudget(t *testing.T) {
	var s scriptSearch
	for _, q := range []string{"Absent", "城市", "Hello", "Missing"} {
		s.matcher(q)(perfText(500))
	}
	if s.words != nil {
		t.Fatal("common queries indexed the script")
	}
	const first, second = "İÉ", "BÉ"
	const full = 16 << 20
	s.bytes = full - len(strings.ToLower(first))
	match := s.matcher("é")
	if !match(first) || s.bytes != full || !match(second) || len(s.words) != 1 {
		t.Fatal("byte budget must limit caching, not matching")
	}
	s.forget(first)
	if !match(second) || s.bytes != full || s.words[second] != "bé" {
		t.Fatal("forget must restore the lower-case byte budget")
	}
	s = scriptSearch{}
	for i := range 65536 {
		match(strconv.Itoa(i))
	}
	if !match(second) || len(s.words) != 65536 {
		t.Fatal("entry budget must limit caching, not matching")
	}
	s.forget("0")
	if !match(second) || s.words[second] != "bé" {
		t.Fatal("forget must free an entry")
	}
}

// BenchmarkScriptSearch10K uses the same mixed scripts as BenchmarkLibrary10K.
// Build the rows once, but keep cold queries independent of all prior searches.
func BenchmarkScriptSearch10K(b *testing.B) {
	var a app
	a.takeStore = benchTakes{}
	base := perfText(500)
	for i := range 10000 {
		id := strconv.Itoa(i)
		a.takes = append(a.takes, core.Take{ID: id, Text: base + id, Model: kokoro})
	}
	rows := a.assets()
	for _, tc := range []struct {
		name, q1, q2 string
		hits         int
	}{
		{"EnglishMiss", "Missing", "Absent", 0},
		{"EnglishHit", "hEllO", "REVIEW", len(rows)},
		{"ChineseMiss", "不存在", "没有", 0},
		{"ChineseHit", "城市", "早点", len(rows)},
	} {
		for _, state := range []string{"Cold", "Warm"} {
			b.Run(tc.name+"/"+state, func(b *testing.B) {
				a.scripts = scriptSearch{}
				if state == "Warm" {
					a.history.query = tc.q2
					a.assetsShown(rows)
				}
				q1, q2 := tc.q1, tc.q2
				for b.Loop() {
					if state == "Cold" {
						a.scripts = scriptSearch{}
					}
					a.history.query = q1
					if n := len(a.assetsShown(rows)); n != tc.hits {
						b.Fatalf("%q matched %d rows, want %d", q1, n, tc.hits)
					}
					q1, q2 = q2, q1
				}
			})
		}
	}
}
