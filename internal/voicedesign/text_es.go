package voicedesign

// Spanish labels of the categories and their values (thread #185), kept
// apart from the tables so that attrs.go keeps its two-language layout.

var categoryEs = map[Category]string{
	Gender: "Género", Age: "Edad", Pitch: "Tono", Pace: "Ritmo", Style: "Estilo",
	Emotion: "Emoción", Accent: "Acento en inglés", Dialect: "Dialecto chino",
}

var optionEs = map[Category]map[string]string{
	Gender: {"male": "Masculino", "female": "Femenino"},
	Age:    {"child": "Infantil", "teen": "Adolescente", "young_adult": "Joven", "middle_aged": "Mediana edad", "elderly": "Mayor"},
	Pitch:  {"very_low": "Muy grave", "low": "Grave", "moderate": "Medio", "high": "Agudo", "very_high": "Muy agudo"},
	Pace:   {"very_slow": "Muy lento", "slow": "Lento", "moderate": "Normal", "fast": "Rápido", "very_fast": "Muy rápido"},
	Style: {
		"whisper": "Susurro", "breathy": "Aireada", "raspy": "Rasposa", "nasal": "Nasal", "smooth": "Suave",
		"warm": "Cálida", "bright": "Brillante", "crisp": "Nítida", "soft": "Delicada", "resonant": "Resonante",
		"magnetic": "Magnética", "sweet": "Dulce", "energetic": "Enérgica", "calm": "Serena", "authoritative": "Firme",
		"friendly": "Cercana", "playful": "Juguetona", "dramatic": "Dramática", "professional": "Profesional",
	},
	Emotion: {
		"neutral": "Neutra", "happy": "Alegre", "sad": "Triste", "angry": "Enojada", "excited": "Entusiasmada",
		"surprised": "Sorprendida", "fearful": "Temerosa", "tender": "Tierna", "serious": "Seria", "mysterious": "Misteriosa",
	},
	Accent: {
		"american": "Estadounidense", "british": "Británico", "australian": "Australiano", "canadian": "Canadiense",
		"indian": "Indio", "chinese": "Chino", "korean": "Coreano", "japanese": "Japonés", "portuguese": "Portugués",
		"russian": "Ruso", "irish": "Irlandés", "scottish": "Escocés", "new_zealand": "Neozelandés",
		"south_african": "Sudafricano", "southern_us": "Sur de EE. UU.", "french": "Francés", "german": "Alemán", "spanish": "Español",
	},
	Dialect: {
		"sichuan": "Sichuan", "northeastern": "Noreste", "henan": "Henan", "shaanxi": "Shaanxi", "guizhou": "Guizhou",
		"yunnan": "Yunnan", "guilin": "Guilin", "jinan": "Jinan", "qingdao": "Qingdao", "shijiazhuang": "Shijiazhuang",
		"gansu": "Gansu", "ningxia": "Ningxia", "beijing": "Pekín", "tianjin": "Tianjin", "cantonese": "Cantonés",
		"taiwanese": "Taiwán", "shanghai": "Shanghái",
	},
}

func init() {
	for i := range categoryTable {
		c := &categoryTable[i]
		c.Label.Es = categoryEs[c.ID]
		for j := range c.Options {
			c.Options[j].Label.Es = optionEs[c.ID][c.Options[j].ID]
		}
	}
}
