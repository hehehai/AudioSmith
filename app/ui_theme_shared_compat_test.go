package main

import (
	"testing"

	s "github.com/egoist/mygo/style"
)

func TestSharedThemeKeepsAudioSmithTokenPolicy(t *testing.T) {
	// Exact roles at the points where the family defaults and f922a13 differ.
	for _, tc := range []struct {
		name, id, accent string
		dark             bool
		want             [6]string // Text2, Text3, Accent, AccentFill, OnAccent, AccentInk
	}{
		{"default light", "", "teal", false, [6]string{"#6e6e6e", "#a3a3a3", "#0d9384", "#0d9384", "#ffffff", "#0b796c"}},
		{"default dark", "", "teal", true, [6]string{"#a3a3a3", "#6b6b6b", "#2bb3a3", "#2bb3a3", "#06201c", "#2bb3a3"}},
		{"Snow Blue dark", "snow", "teal", true, [6]string{"#9ea3ae", "#676b74", "#5b8cff", "#5b8cff", "#101010", "#5b8cff"}},
		{"Soft Ivory light with inactive indigo override", "paper", "indigo", false, [6]string{"#6c6762", "#8d8984", "#b85d3b", "#b65c3a", "#ffffff", "#974c30"}},
		{"untinted indigo light", "", "indigo", false, [6]string{"#6e6e6e", "#a3a3a3", "#5752e0", "#5752e0", "#ffffff", "#4743b8"}},
		{"untinted indigo dark", "", "indigo", true, [6]string{"#a3a3a3", "#6b6b6b", "#7d79f2", "#7d79f2", "#ffffff", "#7d79f2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := makeTokensFor(tc.id, tc.accent, tc.dark)
			roles := [...]string{"Text2", "Text3", "Accent", "AccentFill", "OnAccent", "AccentInk"}
			actual := [...]s.Color{k.Text2, k.Text3, k.Accent, k.AccentFill, k.OnAccent, k.AccentInk}
			for i, role := range roles {
				if want := s.Hex(tc.want[i]); actual[i] != want {
					t.Errorf("%s = %v, want %v", role, actual[i], want)
				}
			}
		})
	}

	for _, id := range []string{"ocean", "unknown", " paper ", "Paper"} {
		if got := colorThemeNamed(id).ID; got != "" {
			t.Errorf("colorThemeNamed(%q).ID = %q, want untinted default", id, got)
		}
	}
}
