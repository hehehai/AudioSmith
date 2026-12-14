package main

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The sidebar's icons are grey, the chosen page's in the text colour on
// the pressed grey, also while the sidebar has the focus (a click gives
// it) and under the pointer; and they follow the system's appearance as
// it changes (thread #205: MyGo 1.0 draws a SidebarItem's icon in the
// accent, the chosen one's white while the sidebar has the focus; and
// SetTheme stopped the window following the system).
func TestSidebarIconColours(t *testing.T) {
	a, _, tt := newTestApp(t)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark) // the system's appearance, changed while it runs
		a.navigate("/studio")
		frames(tt)
		chosen, ok := tt.Find(pageTitle("/studio"))
		if !ok {
			t.Fatal("no Text to speech in the sidebar")
		}
		tt.ClickAt(ui.Point{X: chosen.X + chosen.W/2, Y: chosen.Y + chosen.H/2}) // the focus, the pointer over it
		frames(tt)
		other, _ := tt.Find(pageTitle("/voices"))
		k := lightTokens
		if dark {
			k = darkTokens
		}
		img := tt.Image()
		for _, c := range []struct {
			name string
			r    ui.Rect
			want [3]uint8
		}{{"Text to speech (chosen)", chosen, [3]uint8{k.Text.R, k.Text.G, k.Text.B}}, {"Voices", other, [3]uint8{k.Text2.R, k.Text2.G, k.Text2.B}}} {
			if got, ok := inkNear(img, c.r, c.want); !ok {
				t.Errorf("dark %v: %s's icon is not in %v (its ink: %v)", dark, c.name, c.want, got)
			}
		}
		// The window's ground follows the appearance too.
		bg := rgbAt(img, 1, 1)
		if want := [3]uint8{k.Sidebar.R, k.Sidebar.G, k.Sidebar.B}; !nearRGB(bg, want) {
			t.Errorf("dark %v: the sidebar's ground is %v, want %v", dark, bg, want)
		}
	}
}

func rgbAt(img image.Image, x, y int) [3]uint8 {
	r, g, b, _ := img.At(x, y).RGBA()
	return [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
}

func nearRGB(a, b [3]uint8) bool {
	for i := range 3 {
		if d := int(a[i]) - int(b[i]); d > 12 || d < -12 {
			return false
		}
	}
	return true
}

// inkNear looks in the icon's place of a sidebar item at r (left of its
// label) for a pixel within a few levels of want.
func inkNear(img image.Image, r ui.Rect, want [3]uint8) ([3]uint8, bool) {
	sx := float32(img.Bounds().Dx()) / 1100
	var far [3]uint8
	for y := r.Y + r.H*0.25; y < r.Y+r.H*0.75; y++ {
		for x := r.X; x < r.X+32 && x < r.X+r.W; x++ {
			got := rgbAt(img, int(x*sx), int(y*sx))
			if nearRGB(got, want) {
				return got, true
			}
			far = got
		}
	}
	return far, false
}
