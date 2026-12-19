package main

// 音色 · 发现 (/voices/discover, 0.5 F4; after ElevenLabs' Explore): the
// header (title, ‹ ›, count, search, ☆, 「+ 新建音色」), the Voices tabs,
// then the filters — a language menu, gender and age, and the use cases
// as chips — and the voices: 「推荐」, a three-column grid of the
// strongest voices for the interface's language (while nothing filters),
// and 「全部」, a table (name and description, language, gender and age,
// use, ▶, 「使用」, ⋯; the language, gender and age, and use are badges
// that filter, gallery_badges.go). A click on a row opens the voice's detail beside
// the table, or over it when the window is narrow (voice_detail.go).

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/gallery"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	vd "github.com/hehehai/AudioSmith/internal/voicedesign"
)

// galleryFacets are the facets offered as menus (the use cases are
// chips).
var galleryFacets = []gallery.Facet{gallery.FacetLanguage, gallery.FacetGender, gallery.FacetAge}

// facetTitle names a facet.
func facetTitle(f gallery.Facet) string {
	switch f {
	case gallery.FacetGender:
		return i18n.T("Gender")
	case gallery.FacetAge:
		return i18n.T("Age")
	case gallery.FacetLanguage:
		return i18n.T("Language")
	}
	return string(f)
}

// recommendedVoices are 「推荐」's voices for an interface language: the
// curated voices rated best, balanced across use cases and genders,
// matching the interface language first.
var recommendedVoices = map[string][]string{
	"zh": {"serena", "headline-desk", "paper-lantern", "warm-uncle", "grandma-osmanthus", "dylan"},
	"en": {"af_heart", "late-night-radio", "history-vault", "interviewer", "velvet-chapters", "trailer-thunder"},
	"ja": {"bunko-reader", "yugata-newsroom", "marunouchi-desk", "hoshizora-ehon", "natsu-senpai", "irori-granny"},
	"es": {"madrid-anchor", "cervantes-narrator", "latam-keynote", "luna-serena", "salamanca-prof", "sol-express"},
}

// uiVoiceLang maps the active UI locale (e.g. "zh-Hans", "en", "ja", "es")
// to the primary voice language code used for gallery recommendations and
// default list prioritization.
func uiVoiceLang() string {
	l := strings.ToLower(strings.TrimSpace(i18n.Locale()))
	if l == "" {
		return "en"
	}
	if base, _, ok := strings.Cut(l, "-"); ok {
		l = base
	}
	return l
}

// recommended are 「推荐」's voices for the interface's language.
func recommended() []gallery.Archetype {
	langCode := uiVoiceLang()
	ids, ok := recommendedVoices[langCode]
	if ok {
		var out []gallery.Archetype
		for _, id := range ids {
			if arch, found := gallery.Default().ByID(gallery.CuratedPrefix + id); found {
				out = append(out, arch)
			} else if arch, found := gallery.Default().ByID(id); found {
				out = append(out, arch)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	// Fallback for any future UI locale: pick up to 6 voices in that language first.
	p := gallery.Default().Search(gallery.Query{Language: langCode, Limit: 6})
	if len(p.Items) > 0 {
		return p.Items
	}
	var out []gallery.Archetype
	for _, id := range recommendedVoices["en"] {
		if arch, found := gallery.Default().ByID(gallery.CuratedPrefix + id); found {
			out = append(out, arch)
		} else if arch, found := gallery.Default().ByID(id); found {
			out = append(out, arch)
		}
	}
	return out
}

// galleryFiltered reports whether anything narrows the voices (then
// 「推荐」 steps aside).
func (g *galleryState) filtered() bool {
	return strings.TrimSpace(g.text) != "" || g.tab != 0 || len(g.filters) > 0 || g.favOnly
}

// galleryPage is /voices/discover.
func (a *app) galleryPage() {
	c := ui.Current()
	t := c.Theme()
	g := &a.gallery
	page := a.galleryResults()
	pageHeaderBar(pageHead{
		title: i18n.T("Discover voices"),
		// The count sits at the right of the filters' row (user, 10-31).
		search: &headSearch{key: "gallery-search", value: &g.text, placeholder: i18n.T("Search: narrator, warm, British…"),
			label:   i18n.T("Search Discover voices"),
			changed: func() { g.limit = galleryPageSize }},
		tools: func(bool) {
			iconToggle(icons.Star, g.favOnly, i18n.T("Favorites")).Tooltip(i18n.T("Show only your favorites")).OnClick(func() {
				defer a.bump()
				g.favOnly = !g.favOnly
				g.limit = galleryPageSize
			})
		},
		primary: a.newVoiceButton(),
	})
	arch, open := gallery.Default().ByID(g.detail)
	ui.Row().Key("gallery-body").Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), tabPanelMotion("voices-body", 0)).Children(func() {
		avail := a.pageWidth()
		narrow := avail < px(t, 700)
		scrollView(a, "gallery-scroll").Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), s.Gap(px(t, sp3))).Children(func() {
				a.galleryFilters(page)
				if len(page.Items) == 0 {
					ghostRows(3, icons.Widget, i18n.T("No voices match these filters."), "")
					return
				}
				if !g.filtered() {
					a.galleryRecommended(narrow, avail-2*px(t, sp6))
					sectionRow("all-title", i18n.T("All voices"), itoa(page.Total))
				}
				a.galleryTable(page.Items, narrow)
			})
		})
		var build func()
		if open {
			build = func() { a.archetypeDetail(arch) }
		}
		a.floating(floatPanel{key: "voice-detail", label: i18n.T("Voice details"), w: px(t, voiceDetailW), item: g.detail,
			close: func() { g.detail = "" }}, open, build)
	})
}

// galleryCounts are the voices of each use case (a voice may have
// several).
func galleryCounts(page gallery.Page) map[string]int {
	counts := map[string]int{}
	for _, fc := range page.Facets[gallery.FacetCategory] {
		counts[fc.Value] = fc.Count
	}
	return counts
}

// galleryFilters are the language, gender and age menus, a hairline, and
// the use cases as chips (All first); Reset while anything filters.
func (a *app) galleryFilters(page gallery.Page) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	g := &a.gallery
	loc := i18n.Locale()
	counts := galleryCounts(page)
	ui.Row().Key("gallery-facets").Style(s.Gap(px(t, sp1)), s.Wrap(true), s.Align(s.Center)).Children(func() {
		for _, f := range galleryFacets {
			a.facetMenu(f, page.Facets[f])
		}
		ui.Box().Style(s.Width(1), s.Height(px(t, 18)), s.Background(k.Line), s.Margin(0, px(t, sp1)), s.NoShrink(true))
		chip(i18n.X("voice use", "All"), "", g.tab == 0).OnClick(func() {
			defer a.bump()
			g.tab, g.limit = 0, galleryPageSize
		})
		for i, cat := range gallery.Categories() {
			on := g.tab == i+1
			n := ""
			if counts[cat.ID] > 0 || on {
				n = itoa(counts[cat.ID])
			}
			chip(cat.Name.In(loc), n, on).Tooltip(cat.Description.In(loc)).OnClick(func() {
				defer a.bump()
				if on {
					g.tab = 0
				} else {
					g.tab = i + 1
				}
				g.limit = galleryPageSize
			})
		}
		if g.filtered() {
			quietButton(icons.Restart, i18n.T("Reset")).OnClick(func() {
				defer a.bump()
				g.text, g.tab, g.favOnly, g.limit = "", 0, false, galleryPageSize
				clear(g.filters)
			})
		}
		ui.Box().Style(s.Grow(1), s.MinWidth(px(t, sp2)))
		n := i18n.N(page.Total, "%d voice", "%d voices", page.Total)
		ui.Text(n).Key("gallery-count").Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
	})
}

// facetMenu is one facet as a menu button of its values with counts.
func (a *app) facetMenu(f gallery.Facet, values []gallery.FacetCount) {
	g := &a.gallery
	loc := i18n.Locale()
	cur := g.filters[f]
	label := facetTitle(f)
	if cur != "" {
		for _, v := range gallery.FacetValues(f) {
			if v.Value == cur {
				label += ": " + v.Label.In(loc)
			}
		}
	}
	dropText(label, cur != "").Label(facetTitle(f)).Tooltip(label).Menu(func(m *ui.Menu) {
		m.Item(i18n.T("Any")).Checked(cur == "").OnClick(func() {
			defer a.bump()
			delete(g.filters, f)
			g.limit = galleryPageSize
		})
		for _, v := range values {
			m.Item(v.Label.In(loc) + "  " + itoa(v.Count)).Checked(cur == v.Value).OnClick(func() {
				defer a.bump()
				g.filters[f] = v.Value
				g.limit = galleryPageSize
			})
		}
	})
}

// galleryRecommended is 「推荐」: compact rows in three columns (two, then
// one, as the page narrows: then only three): avatar, name, a line of
// description, the language and the first use (badges that filter). A
// click opens the detail; ▶ previews.
func (a *app) galleryRecommended(narrow bool, avail float32) {
	c := ui.Current()
	t := curTheme(c)
	sectionRow("rec-title", i18n.T("Recommended"), "")
	recs := recommended()
	if narrow {
		recs = recs[:min(len(recs), 3)] // one column: the first three
	}
	// Fixed columns: every card has the same width, a short last row
	// included (user, 10-31: cards must not widen when fewer are left).
	cols := recColumns(avail, px(t, recCardMin), px(t, sp2))
	if narrow {
		cols = 1
	}
	ui.Column().Key("rec-grid").Style(s.Gap(px(t, sp2))).Children(func() {
		for r := 0; r < len(recs); r += cols {
			row := recs[r:min(r+cols, len(recs))]
			ui.Row().Key("rec-row-" + itoa(r)).Style(s.Gap(px(t, sp2))).Children(func() {
				for _, arch := range row {
					a.recCard(arch)
				}
				for range cols - len(row) {
					ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)) // keeps the columns' widths
				}
			})
		}
	})
}

// recCardMin is a recommended card's narrowest width, DIPs at 100 %.
const recCardMin = 240

// recColumns is how many recommended cards fit a row avail wide: cards
// at least min wide, gap apart; 1 to 4.
func recColumns(avail, least, gap float32) int {
	return max(1, min(4, int((avail+gap)/(least+gap))))
}

// recCard is one recommended voice: avatar, name, a line of description,
// the language and the first use; a click opens the detail, ▶ previews.
func (a *app) recCard(arch gallery.Archetype) {
	p := archetypePreview(arch)
	playing := p.ok() && a.pl.Playing(p.id)
	// The card sits in a column cell without padding: Basis(0) shares a
	// row's room by content boxes (CSS flex, MyGo 0.6 and later), so a
	// padded card beside the unpadded fillers would come out wider than
	// them, and a full row's columns and the last row's would not line up.
	ui.Row().Key("rec-"+arch.ID).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
		a.recCardBody(arch, p, playing)
	})
}

// recCardBody is recCard's card, in its column cell.
func (a *app) recCardBody(arch gallery.Archetype, p voicePreview, playing bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	g := &a.gallery
	loc := i18n.Locale()
	cell := ui.Row().Key("card").Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Padding(px(t, sp2)), s.Radius(px(t, radiusCard)), s.Grow(1), s.MinWidth(0))
	hover := ui.NewSignal(false)
	cell.OnHover(func(in bool) { hover.Set(in) })
	switch {
	case g.detail == arch.ID:
		cell.Style(s.Background(k.Selected))
	case playing:
		cell.Style(s.Background(k.AccentSoft))
	default:
		cell.Style(s.Hover(s.Background(k.Hover)))
	}
	cell.Children(func() {
		name := arch.Name.In(loc)
		b := ui.ButtonBase().Key("open").Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, sp2)), s.Align(s.Center)).Label(name).Tooltip(i18n.T("Open the voice's details"))
		b.Children(func() {
			a.voiceOrb(voiceOrbOpts{ID: arch.ID, Name: name, Size: 32, Playing: playing, Hover: hover})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
				ui.Text(name).Style(s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
				ui.Text(arch.Description.In(loc)).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
				ui.Row().Style(s.Gap(px(t, 4)), s.Align(s.Center), s.MinWidth(0), s.Padding(px(t, 2), 0, 0)).Children(func() {
					a.archLangBadge(arch, true)
					a.archUseBadge(arch, true, false)
				})
			})
		})
		b.OnClick(func() {
			defer a.bump()
			a.openArchetype(arch.ID)
		})
		rowActs(func() {
			previewToggleIf("play", playing, p.ok()).OnClick(func() {
				defer a.bump()
				a.previewArchetype(arch)
			})
		})
	})
}

// Discover table badge column widths (DIPs at 100 %): sized so every
// curated voice's language, compact gender·age, and use (+1) badges fit
// untruncated in all four UI locales (tested by TestI18nLayoutDiscoverBadges).
const (
	galleryLangColW   = 108
	galleryGenderColW = 136
	galleryUseColW    = 144
)

// galleryTable is 「全部」: the voices as a table.
func (a *app) galleryTable(items []gallery.Archetype, narrow bool) {
	c := ui.Current()
	g := &a.gallery
	loc := i18n.Locale()
	ui.Column().Key("gallery-table").Children(func() {
		// No column titles: the rows say what they are (user, 10-31).
		for _, arch := range items {
			p := archetypePreview(arch)
			playing := p.ok() && a.pl.Playing(p.id)
			name := arch.Name.In(loc)
			st := rowState{selected: g.detail == arch.ID, playing: playing}
			archID := arch.ID
			hover := ui.NewSignal(false)
			spec := listRowSpec{key: "arch-" + arch.ID, label: name, state: st, hover: hover, menu: func(m *ui.Menu) { a.archetypeMenuItems(m, arch) }, onClick: func() {
				a.openArchetype(archID)
				a.bump()
			}}
			voiceListRow(spec, func() {
				voiceNameCell(arch.ID, name, arch.Description.In(loc), nil, playing, hover, func() {
					if g.favs.Has(arch.ID) {
						iconMark(icons.Star, tok(c.Theme()).Text3, i18n.T("Favorite"))
					}
				})
				// Badges: a click filters the table by the value (thread #129).
				badgeCell("lang", galleryLangColW, func() { a.archLangBadge(arch, false) })
				if !narrow {
					badgeCell("gender", galleryGenderColW, func() { a.archGenderBadge(arch) })
					badgeCell("use", galleryUseColW, func() { a.archUseBadge(arch, false, true) })
				}
			}, func() {
				previewToggleIf("play", playing, p.ok()).OnClick(func() {
					defer a.bump()
					a.previewArchetype(arch)
				})
				useButton("use", i18n.T("Use it in Text to speech")).Disabled(g.using).OnClick(func() {
					defer a.bump()
					a.useArchetype(arch, true)
				})
			})
		}
	})
}

// archetypeMenu is a Discover voice's ⋯: save it, Stories, Audiobook,
// Design without saving, favorite; tip names it ("" More actions).
func (a *app) archetypeMenu(arch gallery.Archetype, tip string) {
	moreMenu(tip, func(m *ui.Menu) { a.archetypeMenuItems(m, arch) })
}

// archetypeMenuItems are a Discover voice's ⋯ items, its row's context
// menu too.
func (a *app) archetypeMenuItems(m *ui.Menu, arch gallery.Archetype) {
	g := &a.gallery
	saved := a.savedFrom(arch.ID) != nil
	m.Item(i18n.T("Save to My voices")).Disabled(saved || g.using).OnClick(func() {
		defer a.bump()
		a.saveArchetype(arch)
	})
	a.longformVoiceItems(m, func(then func(*core.Voice)) { a.useArchetypeThen(arch, then) }) // M3 (thread #18)
	if arch.Designed() {
		m.Item(i18n.T("Open in Design without saving")).OnClick(func() {
			a.designFromArchetype(arch)
			a.bump()
		})
	}
	m.Separator()
	fav := i18n.T("Add to favorites")
	if g.favs.Has(arch.ID) {
		fav = i18n.T("Remove from favorites")
	}
	m.Item(fav).OnClick(func() {
		defer a.bump()
		a.toggleFavorite(arch.ID)
	})
}

// openArchetype opens a Discover voice's detail (or closes it, a second
// click).
func (a *app) openArchetype(id string) {
	g := &a.gallery
	if g.detail == id {
		a.dismissPanel("voice-detail")()
		return
	}
	g.detail = id
	g.try = voiceTry{}
	a.bump()
}

// savedFrom is the saved voice made from Discover voice id, or nil.
func (a *app) savedFrom(id string) *core.Voice {
	origin := galleryOrigin(id)
	for i := range a.voices {
		if a.voices[i].Origin == origin {
			return &a.voices[i]
		}
	}
	return nil
}

// saveArchetype is 「保存到我的音色」: saves it (once) and says so.
func (a *app) saveArchetype(arch gallery.Archetype) {
	a.useArchetypeThen(arch, func(*core.Voice) {})
}

// archLanguage names a Discover voice's language.
func archLanguage(arch gallery.Archetype) string {
	if len(arch.Languages) == 0 {
		return ""
	}
	return dubLangName(arch.Languages[0])
}

// compactGenderLabels and compactAgeLabels give concise badge text for
// Discover table rows so gender·age pills fit without truncation at
// 1100px in all four UI locales, while Voice Design keeps full labels.
var compactGenderLabels = map[string]vd.Text{
	"male":   {En: "Male", Zh: "男", Ja: "男", Es: "Hombre"},
	"female": {En: "Female", Zh: "女", Ja: "女", Es: "Mujer"},
}

var compactAgeLabels = map[string]vd.Text{
	"child":       {En: "Child", Zh: "儿童", Ja: "子ども", Es: "Infantil"},
	"teen":        {En: "Teen", Zh: "少年", Ja: "10代", Es: "Juvenil"},
	"young_adult": {En: "Young", Zh: "青年", Ja: "若い", Es: "Joven"},
	"middle_aged": {En: "Adult", Zh: "中年", Ja: "中年", Es: "Adulto"},
	"elderly":     {En: "Senior", Zh: "老年", Ja: "年配", Es: "Mayor"},
}

// archGenderAge is a Discover voice's compact gender and age badge label.
func archGenderAge(arch gallery.Archetype, loc string) string {
	var out []string
	if t, ok := compactGenderLabels[arch.Gender]; ok {
		out = append(out, t.In(loc))
	} else if op, ok := vd.Lookup(vd.Gender, arch.Gender); ok {
		out = append(out, op.Label.In(loc))
	}
	if t, ok := compactAgeLabels[arch.Age]; ok {
		out = append(out, t.In(loc))
	} else if op, ok := vd.Lookup(vd.Age, arch.Age); ok {
		out = append(out, op.Label.In(loc))
	}
	return strings.Join(out, " · ")
}

// archUse names a Discover voice's first use case; archUses all of them.
func archUse(arch gallery.Archetype, loc string) string {
	if u := archUseNames(arch, loc); len(u) > 0 {
		return u[0]
	}
	return ""
}

func archUses(arch gallery.Archetype, loc string) string {
	return strings.Join(archUseNames(arch, loc), i18n.T(", "))
}

func archUseNames(arch gallery.Archetype, loc string) []string {
	var out []string
	for _, u := range arch.Uses {
		for _, cat := range gallery.Categories() {
			if cat.ID == u {
				out = append(out, cat.Name.In(loc))
			}
		}
	}
	return out
}

// designFromArchetype opens Design on a gallery voice's recipe, unsaved:
// a curated voice's persona as its description.
func (a *app) designFromArchetype(arch gallery.Archetype) {
	d := &a.design
	script := d.script
	d.reset()
	r := arch.Recipe()
	d.description, d.attrs, d.seed = r.Description, r.Attrs.Canonical(), float64(r.Seed)
	d.script, d.language = arch.PreviewLine()
	if d.script == "" {
		d.script = script
	}
	d.saveName = arch.Name.In(i18n.Locale())
	d.parsed, d.parsedFor = vd.Result{}, ""
	a.navigate("/voices/new/design")
}

// archetypeTags are a gallery voice's tags: its language, gender and age,
// use cases, and a built-in speaker's model.
func archetypeTags(arch gallery.Archetype, locale string) []string {
	var out []string
	if len(arch.Languages) > 0 {
		out = append(out, dubLangName(arch.Languages[0]))
	}
	for _, f := range []struct {
		cat vd.Category
		v   string
	}{{vd.Gender, arch.Gender}, {vd.Age, arch.Age}} {
		if op, ok := vd.Lookup(f.cat, f.v); ok {
			out = append(out, op.Label.In(locale))
		}
	}
	out = append(out, archUseNames(arch, locale)...)
	if e, ok := catalog.Builtin().ByID(arch.Model); ok && arch.Kind == gallery.KindBuiltin {
		out = append(out, e.DisplayName())
	}
	return out
}
