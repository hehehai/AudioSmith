package main

import (
	"strings"
	"testing"
)

func TestAssetTitleWords(t *testing.T) {
	for _, text := range []string{"", "\t  \n", "Hello", "简体\u3000中文\nEspañol   音声", "\n\ta b\r c  d \t"} {
		for n := range 5 {
			fields := strings.Fields(text)
			want := strings.Join(fields[:min(n, len(fields))], " ")
			if len(fields) > n {
				want += "…"
			}
			if got := firstWords(text, n); got != want {
				t.Errorf("%q limit %d: got %q, want %q", text, n, got, want)
			}
		}
	}
}

func BenchmarkAssetTitle(b *testing.B) {
	text := strings.Repeat("日落时分，街边的人在等雨停。\nIt was sunset, and we waited.\t", 128)
	for b.Loop() {
		firstWords(text, 12)
	}
}
