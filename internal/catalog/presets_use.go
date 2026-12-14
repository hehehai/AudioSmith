package catalog

// Recommendations by use (thread #167): models recommended on top of a
// language's list when the content calls for them — VoxCPM2 (Apache,
// commercial) before OmniVoice (non-commercial) for languages the
// language's models don't speak (Vietnamese, Thai, Arabic…), VoxCPM2 for
// a clone directed line by line (Stories) and for Chinese dialect design;
// Irodori-TTS for Japanese content (thread #170).
// They only mark models 推荐 / Recommended: defaults never come from them
// and no choice is switched by them.

import "slices"

// Use is a reason, beyond the content language, to recommend a model.
type Use string

const (
	// UseOtherLanguages: content in a language the recommended models
	// can't clone or design in.
	UseOtherLanguages Use = "otherLanguages"
	// UseDirectedClone: cloned voices that should follow a delivery
	// (Stories' scene, personas, directions and emotions).
	UseDirectedClone Use = "directedClone"
	// UseDialect: a designed voice in a Chinese dialect.
	UseDialect Use = "dialect"
	// UseJapanese: content in Japanese (thread #170, user 11-22):
	// Irodori-TTS reads kanji best in the Studio, Stories and audiobooks;
	// not in dubs (its clones from other languages are unheard). Implied
	// by a content language "ja" (RecommendedFor).
	UseJapanese Use = "japanese"
)

// ForUse are the models presets recommend for use u in workflow w, best
// first (hidden ones left out).
func (c *Catalog) ForUse(u Use, w Workflow) []Entry {
	return c.forUse(u, w).values()
}

func (c *Catalog) forUse(u Use, w Workflow) entries {
	return c.entries(BuiltinPresets().RecommendByUse[string(u)][string(w)])
}

// RecommendedFor are workflow w's recommended models for the interface's
// language ui when the content is in langs ("" or "auto": unknown) and
// calls for uses: the language's list, made to speak every content
// language (presets_use: other languages), with the uses' models first;
// at most three.
func (c *Catalog) RecommendedFor(w Workflow, ui string, langs []string, uses ...Use) []Entry {
	if slices.ContainsFunc(langs, func(l string) bool { return BaseLanguage(l) == "ja" }) && !slices.Contains(uses, UseJapanese) {
		uses = append(slices.Clone(uses), UseJapanese)
	}
	base := c.coverLanguages(w, c.recommended(w, ui), langs)
	if len(uses) == 0 {
		return base.values()
	}
	var first entries
	for _, u := range uses {
		first = first.addSpeaking(c.forUse(u, w), langs)
	}
	// A covered list need not have *each* model speak all languages.
	return first.addSpeaking(base, nil).values()
}

// coverLanguages keeps base if every language has a clone or design
// model. Otherwise keep only models speaking all languages and supplement
// them from the other-languages list.
func (c *Catalog) coverLanguages(w Workflow, base entries, langs []string) entries {
	for _, l := range langs {
		if !slices.ContainsFunc(base, func(e *Entry) bool { return (e.Has(CapClone) || e.Has(CapDesign)) && e.Knows(l) }) {
			return entries(nil).addSpeaking(base, langs).addSpeaking(c.forUse(UseOtherLanguages, w), langs)
		}
	}
	return base
}

func (es entries) addSpeaking(models entries, langs []string) entries {
	for _, e := range models {
		if len(es) == 3 {
			break
		}
		if !es.has(e.ID) && !slices.ContainsFunc(langs, func(l string) bool { return !e.Knows(l) }) {
			es = append(es, e)
		}
	}
	return es
}

func (es entries) has(id string) bool {
	return slices.ContainsFunc(es, func(e *Entry) bool { return e.ID == id })
}
