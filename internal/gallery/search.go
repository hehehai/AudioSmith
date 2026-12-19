package gallery

import (
	"slices"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"

	vd "github.com/hehehai/AudioSmith/internal/voicedesign"
)

// Facet is a filter dimension of the gallery.
type Facet string

const (
	FacetCategory Facet = "category" // the use cases
	FacetGender   Facet = "gender"
	FacetAge      Facet = "age"
	FacetLanguage Facet = "language"
)

// Facets lists the facets in display order (thread #94: pitch, accent and
// style went with the earlier gallery).
var Facets = []Facet{FacetCategory, FacetGender, FacetAge, FacetLanguage}

// Page sizes.
const (
	DefaultLimit = 60
	MaxLimit     = 500
)

// Query filters and pages the gallery. Empty fields don't filter.
type Query struct {
	Text           string // every word must occur in the name, description, persona, tags or facets (en, zh or ja)
	Category       string // a use case (or an earlier gallery category, mapped by CategoryID)
	Gender         string
	Age            string
	Language       string // BCP-47 primary subtag among the recommended languages
	PreferLanguage string // BCP-47 primary subtag to place first without filtering (ignored when Language is set)
	Featured       bool   // featured archetypes only
	// Favorites restricts to favorites (FavoritesOnly) and is otherwise
	// unused; nil means no favorites.
	Favorites     FavoriteSet
	FavoritesOnly bool
	Offset        int
	Limit         int // 0 = DefaultLimit; capped at MaxLimit
}

// FavoriteSet answers whether an id is a favorite (*Favorites implements it).
type FavoriteSet interface{ Has(id string) bool }

// FacetCount is one value of a facet with the number of results it would
// give (counted with every other filter applied).
type FacetCount struct {
	Value string  `json:"value"`
	Label vd.Text `json:"label"`
	Count int     `json:"count"`
}

// Page is one page of results.
type Page struct {
	Items  []Archetype            `json:"items"`
	Total  int                    `json:"total"`  // matches across all pages
	Offset int                    `json:"offset"` // of Items[0]
	Next   int                    `json:"next"`   // offset of the next page, -1 = none
	Facets map[Facet][]FacetCount `json:"facets"` // values with Count > 0, in display order
}

// fold prepares text for matching: NFKC, lower case, accents kept.
func fold(s string) string {
	return strings.Map(unicode.ToLower, norm.NFKC.String(s))
}

// categoryKeywords keeps broader use-case search terms (audiobook,
// podcast, kids, ads, news and their localised equivalents) indexed
// after the category chips were shortened for compact UI labels.
var categoryKeywords = map[string]string{
	"narration":      "audiobook audiobooks 有声书 ナレーション オーディオブック audiolibros",
	"conversational": "podcast podcasts 播客 ポッドキャスト conversación pódcast",
	"characters":     "kids 童声 キャラクター 子ども infantil",
	"announcing":     "ads news 广告 広告 アナウンス locución",
}

func haystack(a Archetype) string {
	var b strings.Builder
	add := func(s string) { b.WriteString(fold(s)); b.WriteByte('\n') }
	add(a.Name.En)
	add(a.Name.Zh)
	add(a.Name.Ja)
	add(a.Name.Es)
	add(a.Description.En)
	add(a.Description.Zh)
	add(a.Description.Ja)
	add(a.Description.Es)
	add(a.Persona)
	add(a.Speaker)
	add(a.Role)
	for _, t := range a.Tags {
		add(t)
	}
	for _, u := range a.useCases() {
		if i := categoryIndex(u); i >= 0 {
			add(categories[i].Name.En)
			add(categories[i].Name.Zh)
			add(categories[i].Name.Ja)
			add(categories[i].Name.Es)
			if kw := categoryKeywords[u]; kw != "" {
				add(kw)
			}
		}
	}
	for _, c := range []vd.Category{vd.Gender, vd.Age} {
		v := a.Gender
		if c == vd.Age {
			v = a.Age
		}
		if op, ok := vd.Lookup(c, v); ok {
			add(op.Label.En)
			add(op.Label.Zh)
			add(op.Label.Ja)
			add(op.Label.Es)
		}
	}
	add(a.Attrs.Summary("en"))
	add(a.Attrs.Summary("zh"))
	add(a.Attrs.Summary("ja"))
	add(a.Attrs.Summary("es"))
	for _, l := range a.Languages {
		add(l)
		add(languageName(l).En)
		add(languageName(l).Zh)
		add(languageName(l).Ja)
		add(languageName(l).Es)
	}
	return b.String()
}

func terms(q string) []string {
	return strings.FieldsFunc(fold(q), func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == '，' || r == '、' || r == ';'
	})
}

// useCases are a's use cases: its own (curated), or its category's.
func (a *Archetype) useCases() []string {
	if len(a.Uses) > 0 {
		return a.Uses
	}
	if c := CategoryID(a.Category); c != "" {
		return []string{c}
	}
	return nil
}

// Search evaluates filters and facet counts in one pass over the gallery.
// A voice excluded by just one facet still contributes to that facet's
// alternatives. Results keep the gallery's order, with PreferLanguage
// voices placed first when Language is not set.
func (g *Gallery) Search(q Query) Page {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	p := Page{Offset: max(q.Offset, 0), Next: -1, Facets: make(map[Facet][]FacetCount, len(Facets))}

	var text []string
	words := terms(q.Text)
	if len(words) > 0 {
		text = g.hay()
	}
	category := CategoryID(q.Category)
	preferLang := q.PreferLanguage != "" && q.Language == ""

	var hits, pref, rest []int
	cats := make(map[string]int, len(categories))
	genders := make(map[string]int, 4)
	ages := make(map[string]int, 6)
	langs := make(map[string]int, len(Languages))

voices:
	for i := range g.items {
		a := &g.items[i]
		if q.Featured && !a.Featured || q.FavoritesOnly && (q.Favorites == nil || !q.Favorites.Has(a.ID)) {
			continue
		}
		for _, term := range words {
			if !strings.Contains(text[i], term) {
				continue voices
			}
		}
		uses := a.useCases()
		byCategory := q.Category == "" || slices.Contains(uses, category)
		byGender := q.Gender == "" || a.Gender == q.Gender
		byAge := q.Age == "" || a.Age == q.Age
		byLanguage := q.Language == "" || slices.Contains(a.Languages, q.Language)
		if byGender && byAge && byLanguage {
			for _, u := range uses {
				cats[u]++
			}
		}
		if byCategory && byAge && byLanguage && a.Gender != "" {
			genders[a.Gender]++
		}
		if byCategory && byGender && byLanguage && a.Age != "" {
			ages[a.Age]++
		}
		if byCategory && byGender && byAge {
			for _, l := range a.Languages {
				langs[l]++
			}
		}
		if byCategory && byGender && byAge && byLanguage {
			if preferLang {
				if slices.Contains(a.Languages, q.PreferLanguage) {
					pref = append(pref, i)
				} else {
					rest = append(rest, i)
				}
			} else if p.Total >= p.Offset && len(hits) < limit {
				hits = append(hits, i)
			}
			p.Total++
		}
	}
	if preferLang {
		all := append(pref, rest...)
		if p.Offset < len(all) {
			hits = all[p.Offset:min(p.Offset+limit, len(all))]
		}
	}
	p.Items = make([]Archetype, len(hits))
	for i, idx := range hits {
		p.Items[i] = g.items[idx]
	}
	if p.Offset+len(hits) < p.Total {
		p.Next = p.Offset + len(hits)
	}
	opts := facetOptions()
	fillFacet := func(f Facet, counts map[string]int) {
		var list []FacetCount
		for _, v := range opts[f] {
			if n := counts[v.Value]; n > 0 {
				v.Count = n
				list = append(list, v)
			}
		}
		p.Facets[f] = list
	}
	fillFacet(FacetCategory, cats)
	fillFacet(FacetGender, genders)
	fillFacet(FacetAge, ages)
	fillFacet(FacetLanguage, langs)
	return p
}

// Labels are populated by the locale tables' init functions.
var facetOptions = sync.OnceValue(func() map[Facet][]FacetCount {
	out := make(map[Facet][]FacetCount, len(Facets))
	for _, f := range Facets {
		out[f] = facetValues(f)
	}
	return out
})

// facetValues lists every value of a facet in display order, with labels.
func facetValues(f Facet) []FacetCount {
	var out []FacetCount
	fromCat := func(c vd.Category) {
		for _, op := range vd.ValuesOf(c) {
			out = append(out, FacetCount{Value: op.ID, Label: op.Label})
		}
	}
	switch f {
	case FacetCategory:
		for _, c := range categories {
			out = append(out, FacetCount{Value: c.ID, Label: c.Name})
		}
	case FacetGender:
		fromCat(vd.Gender)
	case FacetAge:
		fromCat(vd.Age)
	case FacetLanguage:
		for _, l := range Languages {
			out = append(out, FacetCount{Value: l, Label: languageName(l)})
		}
	}
	return out
}

// FacetValues lists every value of a facet in display order (Count = 0),
// for building the filter UI before any search.
func FacetValues(f Facet) []FacetCount { return slices.Clone(facetOptions()[f]) }

var languageNames = map[string]vd.Text{
	"en": {En: "English", Zh: "英语"}, "zh": {En: "Chinese", Zh: "中文"}, "es": {En: "Spanish", Zh: "西班牙语"},
	"fr": {En: "French", Zh: "法语"}, "de": {En: "German", Zh: "德语"}, "it": {En: "Italian", Zh: "意大利语"},
	"pt": {En: "Portuguese", Zh: "葡萄牙语"}, "ru": {En: "Russian", Zh: "俄语"}, "hi": {En: "Hindi", Zh: "印地语"},
	"ja": {En: "Japanese", Zh: "日语"}, "ko": {En: "Korean", Zh: "韩语"},
}

func languageName(code string) vd.Text {
	if t, ok := languageNames[code]; ok {
		return t
	}
	return vd.Text{En: code, Zh: code}
}
