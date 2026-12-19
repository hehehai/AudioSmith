package main

// Multi-language layout regression tests (thread #278): verify that all four
// UI locales (en, zh-Hans, ja, es) keep Discover's filter bar on one row,
// show locale-appropriate search placeholders without stray Chinese text,
// fit Discover's table badges without truncation, and keep key page headers
// single-row without overlap or horizontal overflow at 1100×800.

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/gallery"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

var i18nLayoutLocales = []string{"en", "zh-Hans", "ja", "es"}

// TestI18nLayoutDiscoverFilters: in all four locales at 1100×800, Discover's
// facet menus (Language / Gender / Age), the five use chips (All + 4 uses),
// and the voice count stay on a single horizontal row (ΔY ≤ 6px), and the
// search placeholder contains no leaked Chinese in en/ja/es.
func TestI18nLayoutDiscoverFilters(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	for _, loc := range i18nLayoutLocales {
		t.Run(loc, func(t *testing.T) {
			a, _ := newVoiceTestApp(t)
			a.updateSettings(func(s *settings.Settings) { s.General.Language = loc })
			tt := ui.NewTester(a.view, 1100, 800)
			a.navigate("/voices/discover")
			tt.Frame()
			tt.Frame()

			// Search placeholder check: no Chinese leak in en/es, no "东北" in en/ja/es.
			placeholder := i18n.T("Search: narrator, warm, British…")
			if loc != "zh-Hans" && strings.Contains(placeholder, "东北") {
				t.Errorf("%s placeholder leaks Chinese: %q", loc, placeholder)
			}
			if (loc == "en" || loc == "es") && hasHan(placeholder) {
				t.Errorf("%s placeholder has CJK characters: %q", loc, placeholder)
			}
			for _, txt := range tt.Texts() {
				if loc != "zh-Hans" && strings.Contains(txt, "东北") {
					t.Errorf("%s Discover view contains leaked '东北': %q", loc, txt)
				}
			}

			// Every filter control (Language, Gender, Age, All, 4 category chips, count)
			// must sit on one single row.
			page := a.gallery.page
			counts := galleryCounts(page)
			labels := []string{
				facetTitle(gallery.FacetLanguage),
				facetTitle(gallery.FacetGender),
				facetTitle(gallery.FacetAge),
				i18n.X("voice use", "All"),
			}
			for _, cat := range gallery.Categories() {
				l := cat.Name.In(loc)
				if n := counts[cat.ID]; n > 0 {
					l += " " + itoa(n)
				}
				labels = append(labels, l)
			}
			labels = append(labels, i18n.N(page.Total, "%d voice", "%d voices", page.Total))

			var minY, maxY float32 = 1e9, -1e9
			for _, l := range labels {
				r, ok := tt.Find(l)
				if !ok {
					t.Fatalf("%s: filter item %q not found in %q", loc, l, tt.Texts())
				}
				if r.X < 0 || r.X+r.W > 1100.5 {
					t.Errorf("%s: filter item %q overflows window: %+v", loc, l, r)
				}
				midY := r.Y + r.H/2
				minY = min(minY, midY)
				maxY = max(maxY, midY)
				t.Logf("%s: %-18s x=%.1f w=%.1f midY=%.1f", loc, l, r.X, r.W, midY)
			}
			if maxY-minY > 6 {
				t.Errorf("%s: Discover filter bar wrapped onto multiple rows (ΔY=%.1f > 6)", loc, maxY-minY)
			}
		})
	}
}

// TestI18nLayoutDiscoverBadges: every curated voice's language, gender·age,
// and use badge (including "+1" when it has multiple uses) fits within its
// Discover table badgeCell width without truncation across all four locales.
func TestI18nLayoutDiscoverBadges(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	all := gallery.Default().All()
	for _, loc := range i18nLayoutLocales {
		t.Run(loc, func(t *testing.T) {
			i18n.SetLocale(loc)
			a, _ := newVoiceTestApp(t)
			a.updateSettings(func(s *settings.Settings) { s.General.Language = loc })

			// Collect unique representative archetypes for each badge dimension.
			var langArchs, genderArchs, useArchs []gallery.Archetype
			seenLang, seenGender, seenUse := map[string]bool{}, map[string]bool{}, map[string]bool{}
			for _, arch := range all {
				if len(arch.Languages) > 0 && !seenLang[arch.Languages[0]] {
					seenLang[arch.Languages[0]] = true
					langArchs = append(langArchs, arch)
				}
				gk := arch.Gender + "/" + arch.Age
				if !seenGender[gk] {
					seenGender[gk] = true
					genderArchs = append(genderArchs, arch)
				}
				uk := strings.Join(arch.Uses, ",")
				if !seenUse[uk] {
					seenUse[uk] = true
					useArchs = append(useArchs, arch)
				}
			}

			// Measure unconstrained natural width of each badge row by placing
			// the content-sized inner row inside a wide outer row.
			measure := func(build func()) float32 {
				var inner ui.Element
				tt := ui.NewTester(func() {
					ui.Row().Style(style.Align(style.Start)).Children(func() {
						inner = ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(build)
					})
				}, 600, 80)
				tt.Frame()
				return inner.Bounds().W
			}

			var maxLang, maxGender, maxUse float32
			for _, arch := range langArchs {
				w := measure(func() { a.archLangBadge(arch, false) })
				maxLang = max(maxLang, w)
				if w > galleryLangColW {
					t.Errorf("%s: lang badge %q natural width %.1f > cell %d", loc, archLanguage(arch), w, galleryLangColW)
				}
			}
			for _, arch := range genderArchs {
				w := measure(func() { a.archGenderBadge(arch) })
				maxGender = max(maxGender, w)
				if w > galleryGenderColW {
					t.Errorf("%s: gender·age badge %q natural width %.1f > cell %d", loc, archGenderAge(arch, loc), w, galleryGenderColW)
				}
			}
			for _, arch := range useArchs {
				w := measure(func() { a.archUseBadge(arch, false, true) })
				maxUse = max(maxUse, w)
				if w > galleryUseColW {
					t.Errorf("%s: use badge %q (uses=%d) natural width %.1f > cell %d", loc, archUse(arch, loc), len(arch.Uses), w, galleryUseColW)
				}
			}
			t.Logf("%s: max badge widths lang=%.1f/%d gender=%.1f/%d use=%.1f/%d",
				loc, maxLang, galleryLangColW, maxGender, galleryGenderColW, maxUse, galleryUseColW)

			// Recommended cards at 1100px show small language + use badges on one line;
			// verify their combined natural width fits inside the card's text column (~180 DIPs).
			var maxRecBadges float32
			for _, arch := range recommended() {
				w := measure(func() {
					a.archLangBadge(arch, true)
					a.archUseBadge(arch, true, false)
				})
				maxRecBadges = max(maxRecBadges, w)
				if w > 180 {
					t.Errorf("%s: recommended card %s badges width %.1f > 180", loc, arch.ID, w)
				}
			}
			// Other tables' meta badges fit their badgeCell widths across all four locales.
			var maxProj, maxAsset, maxKind float32
			for _, k := range projFilters[1:] {
				w := measure(func() { metaBadge(badgeSpec{key: "p", ic: projKindIcon(k), value: projKindLabel(k)}) })
				maxProj = max(maxProj, w)
				if w > 132 {
					t.Errorf("%s: project type badge %q width %.1f > 132", loc, projKindLabel(k), w)
				}
			}
			for _, src := range assetSources[1:] {
				w := measure(func() { metaBadge(badgeSpec{key: "s", ic: assetsIcon, value: pageTitle(src)}) })
				maxAsset = max(maxAsset, w)
				if w > 136 {
					t.Errorf("%s: history source badge %q width %.1f > 136", loc, pageTitle(src), w)
				}
			}
			for _, label := range []string{i18n.T("Cloned"), i18n.T("Designed"), i18n.X("voice type", "Saved"), i18n.T("Portable"), i18n.T("Built-in")} {
				w := measure(func() { metaBadge(badgeSpec{key: "k", ic: voicesIcon, value: label}) })
				maxKind = max(maxKind, w)
				if w > 104 {
					t.Errorf("%s: voice kind badge %q width %.1f > 104", loc, label, w)
				}
			}
			t.Logf("%s: recBadges=%.1f/180 projType=%.1f/132 assetSource=%.1f/136 voiceKind=%.1f/104",
				loc, maxRecBadges, maxProj, maxAsset, maxKind)
		})
	}
}

// TestI18nLayoutPageHeaders: key pages keep their header single-row with no
// left/right overlap and no horizontal overflow at 1100×800 in all four locales.
func TestI18nLayoutPageHeaders(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	routes := []string{
		"/studio",
		"/voices/discover",
		"/voices/mine",
		"/projects",
		"/assets",
		"/transcripts",
		"/music",
		"/developers",
	}
	for _, loc := range i18nLayoutLocales {
		t.Run(loc, func(t *testing.T) {
			clear(headSearchOpen)
			d := newDubTest(t, 2)
			a, tt := d.a, d.tt
			a.updateSettings(func(s *settings.Settings) { s.General.Language = loc })
			tt.Resize(1100, 800)

			// Seed realistic content so header search/filters render.
			addVoice(t, a, core.Voice{Name: "Narrator", Kind: core.VoiceCloned, RefText: "Once upon a time.", Language: "en"}, 6)
			now := time.Now()
			addTake(t, a, core.Take{ID: "T1", CreatedAt: now, Text: "Hello from AudioSmith.", Model: kokoro, Voice: "af_heart", AudioSeconds: 3}, 0.3)
			doc := services.NewLongformDoc(core.ProjectStory, kokoro)
			doc.Title = "Demo Story"
			doc.Lines = append(doc.Lines, services.StoryLine{ID: "l0", Text: "Line"})
			a.lib.svc.Library.SaveDoc(context.Background(), core.Project{Kind: core.ProjectStory, Title: doc.Title}, doc)
			src := filepath.Join(t.TempDir(), "interview.wav")
			copyTestFile(t, d.src, src)
			a.dubStartFile(src)
			putTranscript(t, a, sampleTranscript("t1", now))
			a.projects.dirty = true
			tt.Frame()

			var boxes []struct {
				kind string
				e    ui.Element
			}
			var controls []ui.Element
			gutterProbe = func(kind string, e ui.Element) {
				boxes = append(boxes, struct {
					kind string
					e    ui.Element
				}{kind, e})
			}
			headerProbe = func(e ui.Element) {
				controls = append(controls, e)
			}
			defer func() {
				gutterProbe = nil
				headerProbe = nil
			}()

			for _, route := range routes {
				clear(headSearchOpen)
				a.navigate(route)
				tt.Frame()
				tt.Frame()
				tt.Advance(time.Second)
				boxes = boxes[:0]
				controls = controls[:0]
				a.bump()
				tt.Frame()

				var head ui.Rect
				var titleR, toolsX, toolsR float32
				for _, b := range boxes {
					r := b.e.Bounds()
					switch b.kind {
					case "head":
						head = r
					case "head-t", "head-in":
						if r.W > 0 {
							titleR = max(titleR, r.X+r.W)
						}
					case "head-r":
						toolsX, toolsR = r.X, r.X+r.W
					}
				}
				if head.W <= 0 || head.H <= 0 {
					t.Errorf("%s %s: missing page header", loc, route)
					continue
				}
				if toolsX > 0 && titleR > toolsX+0.5 {
					t.Errorf("%s %s: header title/tabs (right=%.1f) overlaps tools (left=%.1f)", loc, route, titleR, toolsX)
				}
				if toolsR > head.X+head.W+0.5 || toolsR > 1100.5 {
					t.Errorf("%s %s: header tools overflow right edge (toolsR=%.1f, headR=%.1f)", loc, route, toolsR, head.X+head.W)
				}

				// Check fitted controls stay on one line and do not overlap each other.
				var rects []ui.Rect
				for _, el := range controls {
					r := el.Bounds()
					if r.W <= 0 || r.H <= 0 {
						continue
					}
					if r.Y < head.Y-0.5 || r.Y+r.H > head.Y+head.H+0.5 {
						t.Errorf("%s %s: header control outside header vertically: %+v (head %+v)", loc, route, r, head)
					}
					if r.X < head.X-0.5 || r.X+r.W > head.X+head.W+0.5 {
						t.Errorf("%s %s: header control overflows header horizontally: %+v (head %+v)", loc, route, r, head)
					}
					rects = append(rects, r)
				}
				slices.SortFunc(rects, func(a, b ui.Rect) int {
					if a.X < b.X {
						return -1
					}
					if a.X > b.X {
						return 1
					}
					return 0
				})
				for i := 1; i < len(rects); i++ {
					prev, cur := rects[i-1], rects[i]
					if prev.X+prev.W > cur.X+0.5 {
						t.Errorf("%s %s: header controls overlap: %+v and %+v", loc, route, prev, cur)
					}
					dMid := (prev.Y + prev.H/2) - (cur.Y + cur.H/2)
					if dMid > 3 || dMid < -3 {
						t.Errorf("%s %s: header controls not on one row: midY Δ=%.1f (%+v vs %+v)", loc, route, dMid, prev, cur)
					}
				}
				t.Logf("%s %-16s head=[%.0f..%.0f] titleR=%.1f tools=[%.1f..%.1f] controls=%d",
					loc, route, head.X, head.X+head.W, titleR, toolsX, toolsR, len(rects))
			}
		})
	}
}
