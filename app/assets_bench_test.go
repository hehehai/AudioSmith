package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store"
)

type benchTakes struct{ store.Takes }

func (benchTakes) AudioPath(t core.Take) string { return t.File }

// BenchmarkLibrary10K measures list preparation and Tester scrolling, without I/O.
func BenchmarkLibrary10K(b *testing.B) {
	var a app
	a.takeStore = benchTakes{}
	perfLibrary{voices: 10000}.fill(&a)
	for i := range 10000 {
		id := strconv.Itoa(i)
		at := time.Unix(int64(10000-i), 0)
		a.takes = append(a.takes, core.Take{ID: id, Text: perfText(500) + id, Model: kokoro, CreatedAt: at, Starred: i%10 == 0})
	}
	a.assets()
	bench := func(name string, run func()) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				run()
			}
		})
	}
	bench("Assets", func() { a.assetsShown(a.assets()) })
	b.Run("Scroll", func(b *testing.B) {
		a.initUI()
		tt := ui.NewTester(func() { ui.Dynamic(a.historyPage) }, 1100, 720)
		tt.Frame()
		dy := float32(180)
		for b.Loop() {
			tt.Scroll(ui.Point{X: 600, Y: 400}, 0, dy)
			tt.Frame()
			dy = -dy
		}
	})
	a.history.filter, a.history.model = 1, modelName(kokoro)
	bench("StarModel", func() { a.assetsShown(a.assets()) })
	a.history.filter, a.history.model = 0, ""
	query := func() string {
		if a.history.query == "Missing" {
			a.history.query = "Absent"
		} else {
			a.history.query = "Missing"
		}
		return a.history.query
	}
	bench("Search", func() {
		query()
		a.assetsShown(a.assets())
	})
	bench("PaletteTakes", func() { a.paletteTakes(query()) })
	bench("Voices", func() { a.shownVoices() })
	a.voiceQuery = "voice 1"
	bench("VoiceSearch", func() { a.shownVoices() })
	for _, tk := range a.takes {
		a.trList = append(a.trList, core.Transcript{ID: tk.ID, Title: "Meeting " + tk.ID, CreatedAt: tk.CreatedAt, UpdatedAt: tk.CreatedAt,
			Segments: []core.TranscriptSegment{{Text: perfLines[0]}}})
	}
	bench("Projects", func() { a.projItems("", "meeting") })
	bench("Recent", func() { a.homeItems(8) })
}
