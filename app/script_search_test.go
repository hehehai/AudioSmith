package main

import (
	"strconv"
	"strings"
	"testing"
	"unicode"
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
