package main

import "testing"

// An old section's path (/settings/appearance, now part of General) opens
// the section scrolled to that part, and it stays there as the dialog is
// built again (a bump): thread #205 (MyGo 1.0 builds the section before
// laying it out, where scrolling to the anchor did nothing).
func TestSettingsRevealAPart(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Resize(1100, 560)
	frames(tt)
	a.navigate("/settings/appearance")
	for range 3 {
		frames(tt)
	}
	check := func(when string) {
		t.Helper()
		st := a.settingsScroll["/general"]
		if st == nil || st.Y() < 40 {
			y := float32(-1)
			if st != nil {
				y = st.Y()
			}
			t.Errorf("%s: General is scrolled to %.0f: Appearance not revealed (reveal %q)", when, y, a.settingsReveal)
		}
	}
	check("opened")
	a.bump()
	frames(tt)
	check("after a bump")
}
