package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
)

// BenchmarkAssetsForward scrolls into new rows (not back and forth over the
// same rows). Vary the first words and give every row playable audio.
func BenchmarkAssetsForward(b *testing.B) {
	var a app
	a.takeStore = benchTakes{}
	a.initUI()
	for i := range 10000 {
		id := strconv.Itoa(i)
		a.takes = append(a.takes, core.Take{ID: id, Text: id + " " + perfText(500), Model: kokoro,
			CreatedAt: time.Unix(int64(10000-i), 0), File: "take.wav", AudioSeconds: 3, Starred: i%10 == 0})
	}
	tt := ui.NewTester(func() { ui.Dynamic(a.historyPage) }, 1100, 720)
	tt.Frame()
	dy := float32(180)
	n := 0
	s := tt.Stats()
	for b.Loop() {
		tt.Scroll(ui.Point{X: 600, Y: 400}, 0, dy)
		tt.Frame()
		n++
		if n%2000 == 0 {
			dy = -dy
		}
	}
	b.ReportMetric(float64(tt.Stats().Made-s.Made)/float64(b.N), "nodes/op")
}

// TestAssetsScrollBack checks that scrolling really moves the rows,
// reuses the ones just seen, and still releases those left well behind.
func TestAssetsScrollBack(t *testing.T) {
	var a app
	a.takeStore = benchTakes{}
	a.initUI()
	for i := range 200 {
		id := strconv.Itoa(i)
		a.takes = append(a.takes, core.Take{ID: id, Text: "Take " + id, Model: kokoro, File: "take.wav", Starred: i%10 == 0})
	}
	tt := ui.NewTester(func() { ui.Dynamic(func() { a.rev.Get(); a.historyPage() }) }, 1100, 720)
	settle(tt)
	scroll := func(dy float32) { tt.Scroll(ui.Point{X: 600, Y: 400}, 0, dy); tt.Frame() }
	y := func() float32 {
		r, ok := tt.Find("Take 6")
		if !ok {
			t.Fatal("missing Take 6")
		}
		return r.Y
	}
	top := y()
	scroll(240)
	if y() >= top {
		t.Fatal("list didn't scroll down")
	}
	made := tt.Stats().Made
	scroll(-240)
	if y() != top {
		t.Fatal("list didn't scroll back")
	}
	if tt.Stats().Made > made {
		t.Fatalf("rebuilt %d nodes scrolling back", tt.Stats().Made-made)
	}
	made = tt.Stats().Made
	tt.SetDark(true)
	settle(tt)
	if tt.Stats().Made == made || y() != top {
		t.Fatal("the theme change did not refresh the list in place")
	}
	for range 8 {
		scroll(240)
	}
	if _, ok := tt.Find("Take 0"); ok {
		t.Error("retained a distant row")
	}
	scroll(-2400)
	if y() != top {
		t.Fatal("list didn't return to top")
	}
	if err := tt.RightClick("Take 6"); err != nil {
		t.Fatal(err)
	}
	tt.CloseMenu()
	settle(tt)
	tt.Key(0, ui.KeyDelete)
	settle(tt)
	if !a.history.askOpen || a.history.ask.key != "take:6" {
		t.Fatalf("Delete: ask %v %q", a.history.askOpen, a.history.ask.key)
	}
	a.history.askOpen = false
	a.history.filter = 1
	a.bump()
	settle(tt)
	if _, ok := tt.Find("Take 6"); ok {
		t.Error("kept an unstarred row after filtering")
	}
	if _, ok := tt.Find("Take 10"); !ok {
		t.Error("missing starred row")
	}
}
