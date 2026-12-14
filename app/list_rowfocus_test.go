package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// accentAround counts the pixels of the accent in the band of the window
// from 24 points above r to 24 below it: a focus ring drawn around r's
// row. w is the window's width in points.
func accentAround(tt *ui.Tester, r ui.Rect, w float32) int {
	img := tt.Image()
	sx := float32(img.Bounds().Dx()) / w
	acc := lightTokens.Accent
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	n := 0
	for y := int((r.Y - 24) * sx); y < int((r.Y+r.H+24)*sx); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			c := img.RGBAAt(x, y)
			if d(c.R, acc.R)+d(c.G, acc.G)+d(c.B, acc.B) < 40 {
				n++
			}
		}
	}
	return n
}

// TestListRowClickNoRing: a row clicked takes the keyboard (Delete acts
// on it) without a focus ring and stays where it is, as a click in a
// list does on the Mac without Full Keyboard Access. (A Focus on the
// press drew a ring and scrolled the row into view: VoxtMini,
// threads/204-user-1213.) Under Full Keyboard Access too.
func TestListRowClickNoRing(t *testing.T) {
	for _, fka := range []bool{false, true} {
		d := listFixture(t)
		a, tt := d.a, d.tt
		tt.SetPreferences(ui.Preferences{TextScale: 1, FullKeyboardAccess: fka})
		tt.Resize(1100, 760)
		a.navigate("/isolate")
		settle(tt)
		id := a.isoList[0].ID
		r, ok := tt.Find("Field recording")
		if !ok {
			t.Fatal("no row")
		}
		before := accentAround(tt, r, 1100)
		// Press, then move away before letting go: the row is focused,
		// not opened.
		tt.Press(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0)
		tt.Release(ui.Point{X: 1, Y: 1})
		settle(tt)
		if r2, _ := tt.Find("Field recording"); r2.Y != r.Y {
			t.Errorf("FKA %v: the row moved from y %.1f to %.1f", fka, r.Y, r2.Y)
		}
		if n := accentAround(tt, r, 1100) - before; n > 20 {
			t.Errorf("FKA %v: %d more accent pixels around the row clicked: a focus ring", fka, n)
		}
		tt.Key(0, ui.KeyDelete)
		settle(tt)
		if !a.isoConfirmOpen || a.isoConfirm != id {
			t.Errorf("FKA %v: Delete: confirm %v %q", fka, a.isoConfirmOpen, a.isoConfirm)
		}
	}
}
