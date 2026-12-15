package main

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store"
)

// More than two pages; same timestamps at both page boundaries. Studio
// takes, the rare model and the starred recording are all off page one.
func seedTakePages(t *testing.T, a *app) {
	t.Helper()
	for i := 0; i < 105; i++ {
		id := fmt.Sprintf("page%03d", i)
		tk := core.Take{ID: id, File: id + ".wav", Text: "Recording " + id, Model: kokoro, CreatedAt: time.Unix(int64(i/10), 0)}
		if i >= 55 {
			tk.Origin = core.TakeAPI
		}
		if i == 0 {
			tk.Starred, tk.Model, tk.Text = true, "custom/ancient", "Oldest take 東京 / 你好世界"
			writeTestWAV(t, a.takeStore.AudioPath(tk), 24000, 0.2)
		}
		if err := a.lib.store.Takes().Put(context.Background(), tk); err != nil {
			t.Fatal(err)
		}
	}
	a.loadTakes()
	if len(a.takes) != 50 || a.takePages.total != 105 || a.takes[0].ID != "page104" || a.takes[49].ID != "page055" || a.findTake("page000") != nil {
		t.Fatal("startup page", len(a.takes), a.takePages.total)
	}
}

func TestTakePagesNavigation(t *testing.T) {
	a, _, tt := newTestApp(t)
	seedTakePages(t, a)
	if got := a.studioTakes(); len(got) != 50 || got[0].ID != "page054" || got[49].ID != "page005" {
		t.Fatal("studio history", len(got))
	}
	a.navigate("/assets")
	settle(tt)
	click := func(label, expected string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		settle(tt)
		if !tt.HasText(expected) {
			t.Fatalf("after %s: no %s: %q", label, expected, tt.Texts())
		}
	}
	if !tt.HasText("105 items") || !slices.Contains(a.historyModels(), modelName("custom/ancient")) {
		t.Fatal(tt.Texts(), a.historyModels())
	}
	click("Next", "Recording page054")
	click("Next", "Oldest take 東京 / 你好世界")
	click("Back", "Recording page054")
	click("Next", "Oldest take 東京 / 你好世界")
	click("Oldest take 東京 / 你好世界", "Take details")
	if a.history.selected != "page000" {
		t.Fatal(a.history.selected)
	}
	tk := a.findTake("page000")
	a.play(tk)
	if a.pl.Current() != tk.ID {
		t.Fatal("old recording didn't play")
	}
	a.pl.Stop()
	a.setStarred(tk, false)
	settle(tt)
	if a.findTake("page000").Starred || !tt.HasText("3 / 3") {
		t.Fatal("star changed page")
	}
	a.deleteClip(a.findTake("page000"))
	settle(tt)
	if a.findTake("page000") != nil || a.history.selected != "" || a.takePages.total != 104 || tt.HasText("Oldest take 東京 / 你好世界") {
		t.Fatal("stale deleted take")
	}
}

func TestTakePagesSearchAndReuse(t *testing.T) {
	a, _, tt := newTestApp(t)
	seedTakePages(t, a)
	a.navigate("/assets")
	settle(tt)
	a.history.model = modelName("custom/ancient")
	a.history.filter = 1
	for _, q := range []string{"", "东京", "東京", "你好世", "OLDEST"} {
		a.history.query = q
		a.bump()
		settle(tt)
		if tt.HasText("Oldest take 東京 / 你好世界") != (q != "东京") || tt.HasText("Recording page104") {
			t.Fatalf("query %q: %q", q, tt.Texts())
		}
	}
	a.history.query, a.history.filter, a.history.model = "", 0, ""
	a.bump()
	settle(tt)
	a.openPaletteWith("oldest")
	settle(tt)
	if err := tt.Click("Oldest take 東京 / 你好世界"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	settle(tt)
	if !tt.HasText("Take details") || a.history.selected != "page000" {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Reuse"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.text != "Oldest take 東京 / 你好世界" || a.router.Path() != "/studio" {
		t.Fatal(a.router.Path(), a.text)
	}
	a.openItem(store.LibraryItem{Source: "take", ID: "page003"})
	if a.text != "Recording page003" {
		t.Fatal(a.text)
	}
	ex, ok := a.exportAsset(core.Export{Kind: "take", SourceID: "page002"}, nil)
	if !ok || ex.studio == nil {
		t.Fatal("missing off-page export actions")
	}
	ex.open()
	if a.text != "Recording page002" {
		t.Fatal(a.text)
	}
}

func TestTakePagesMixedTimeline(t *testing.T) {
	a, _, _ := newTestApp(t)
	seedTakePages(t, a)
	a.history.exLoaded = true
	for i := range 12 {
		a.history.exports = append(a.history.exports, core.Export{ID: fmt.Sprint(i), Kind: "take", CreatedAt: time.Unix(int64(i), 0)})
	}
	var got []asset
	for i := range 3 {
		a.assetPage(i)
		all := a.assets()
		for _, j := range a.assetPageRows(all, a.assetsShown(all), a.assetTakeCount()) {
			got = append(got, all[j])
		}
	}
	seen := map[string]bool{}
	for i, x := range got {
		if seen[x.key] || i > 0 && (x.at.After(got[i-1].at) || x.at == got[i-1].at && x.take != nil && got[i-1].take == nil) {
			t.Fatalf("row %d %s", i, x.key)
		}
		seen[x.key] = true
	}
	if len(seen) != 117 {
		t.Fatal("lost rows", len(seen))
	}
}

func TestTakePagesLateRead(t *testing.T) {
	a, _, _ := newTestApp(t)
	seedTakePages(t, a)
	var late []func()
	a.postQueue = func(fn func()) { late = append(late, fn) }
	a.loadTakes()
	a.history.query = "Oldest"
	a.searchTakes()
	a.history.query = "page010"
	a.searchTakes()
	a.postQueue = nil
	if len(late) != 3 {
		t.Fatal(len(late))
	}
	late[2]()
	late[1]()
	if a.history.searchFor != "page010" || !a.history.results["page010"] {
		t.Fatal("older query won")
	}
	if err := a.lib.svc.Takes.Delete(context.Background(), "page104"); err != nil {
		t.Fatal(err)
	}
	late[0]()
	if len(a.takes) != 50 || a.takes[0].ID != "page103" || a.takes[49].ID != "page054" || a.takePages.total != 104 {
		t.Fatal("stale load resurrected deleted recording")
	}
}
