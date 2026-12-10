package gallery

// Spanish names of the use cases, the language facet and the Design
// page's presets (thread #185), kept apart from their tables so that
// those keep their two-language layout.

var categoryEs = map[string][2]string{
	"narration":      {"Narración y audiolibros", "Historias, novelas, documentales y lectura larga."},
	"conversational": {"Conversación y pódcast", "Presentación, charlas, diálogos y habla cotidiana."},
	"characters":     {"Personajes e infantil", "Personajes, niños, personas mayores y villanos."},
	"announcing":     {"Anuncios y locución", "Noticias, anuncios, tráilers, guías y explicaciones."},
}

var languageEs = map[string]string{
	"en": "Inglés", "zh": "Chino", "es": "Español", "fr": "Francés", "de": "Alemán", "it": "Italiano",
	"pt": "Portugués", "ru": "Ruso", "hi": "Hindi", "ja": "Japonés", "ko": "Coreano",
}

var presetEs = map[string]string{
	"narrator": "Narrador", "conversational": "Conversacional", "newsreader": "Presentador", "presenter": "Locutor",
	"storyteller": "Cuentacuentos", "elder": "Anciano", "villain": "Villano", "soft": "Suave", "upbeat": "Animado",
	"whisper": "Susurro", "kid": "Infantil", "northeast-buddy": "Amigo del noreste", "calm-guide": "Guía serena",
}

func init() {
	for i := range categories {
		if t, ok := categoryEs[categories[i].ID]; ok {
			categories[i].Name.Es, categories[i].Description.Es = t[0], t[1]
		}
	}
	for code, name := range languageEs {
		t := languageNames[code]
		t.Es = name
		languageNames[code] = t
	}
	for i := range presets {
		presets[i].Name.Es = presetEs[presets[i].ID]
	}
}
