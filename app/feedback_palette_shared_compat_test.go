package main

import (
	"testing"

	s "github.com/egoist/mygo/style"
)

func TestFeedbackPaletteKeepsAudioSmithRoles(t *testing.T) {
	before := currentTokenPair()
	t.Cleanup(func() {
		setColorTheme(before.colorTheme)
		setAccent(before.accent)
	})
	setAccent("teal")

	for _, preset := range colorThemePresets {
		setColorTheme(preset.ID)
		for _, dark := range []bool{false, true} {
			k := makeTokensFor(preset.ID, "teal", dark)
			g := k.G
			p := feedbackPalette(dark)
			segmentOn, shadow := g[0], s.RGBA(0, 0, 0, .12)
			if dark {
				segmentOn, shadow = g[4], s.RGBA(0, 0, 0, .4)
			}
			for _, role := range []struct {
				name      string
				got, want s.Color
			}{
				{"Background", p.Background, g[0]},
				{"Raised", p.Raised, g[1]},
				{"Track", p.Track, g[2]},
				{"Separator", p.Separator, g[3]},
				{"Border", p.Border, g[4]},
				{"BorderStrong", p.BorderStrong, g[5]},
				{"Placeholder", p.Placeholder, g[6]},
				{"TextMuted", p.TextMuted, g[7]},
				{"TextSecondary", p.TextSecondary, g[8]},
				{"Text", p.Text, g[9]},
				{"SegmentOn", p.SegmentOn, segmentOn},
				{"Accent", p.Accent, k.Accent},
				{"AccentText", p.AccentText, k.OnAccent},
				{"Danger", p.Danger, k.Danger},
				{"DangerBG", p.DangerBG, g[0].Mix(k.Danger, 0.10)},
				{"PrimaryFill", p.PrimaryFill, k.Ink},
				{"PrimaryText", p.PrimaryText, k.OnInk},
				{"Shadow", p.Shadow, shadow},
			} {
				if role.got != role.want {
					t.Errorf("%q dark=%v %s = %v, want %v", preset.ID, dark, role.name, role.got, role.want)
				}
			}
		}
	}
}
