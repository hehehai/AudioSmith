package text

import "strings"

// nonVerbalAliases is the single source of truth mapping common English,
// Chinese, Japanese and Spanish paralinguistic expressions (lower-case,
// single-spaced) to their canonical English tag name.
var nonVerbalAliases = map[string]string{
	// laughter
	"laughter": "laughter",
	"laugh":    "laughter",
	"laughs":   "laughter",
	"laughing": "laughter",
	"giggle":   "laughter",
	"笑":        "laughter",
	"大笑":       "laughter",
	"笑声":       "laughter",
	"哈哈":       "laughter",
	"笑い":       "laughter",
	"笑う":       "laughter",
	"risa":     "laughter",
	"risas":    "laughter",
	"reír":     "laughter",
	"reir":     "laughter",

	// chuckle
	"chuckle":   "chuckle",
	"chuckling": "chuckle",
	"chuckles":  "chuckle",
	"轻笑":        "chuckle",
	"偷笑":        "chuckle",
	"干笑":        "chuckle",
	"苦笑":        "chuckle",
	"くすくす":      "chuckle",
	"苦笑い":       "chuckle",
	"risita":    "chuckle",

	// sigh
	"sigh":     "sigh",
	"sighs":    "sigh",
	"sighing":  "sigh",
	"叹气":       "sigh",
	"叹息":       "sigh",
	"长叹":       "sigh",
	"ため息":      "sigh",
	"溜息":       "sigh",
	"suspiro":  "sigh",
	"suspirar": "sigh",

	// breath
	"breath":      "breath",
	"breathing":   "breath",
	"inhale":      "breath",
	"exhale":      "breath",
	"gasp":        "breath",
	"呼吸":          "breath",
	"呼吸声":         "breath",
	"吸气":          "breath",
	"呼气":          "breath",
	"喘气":          "breath",
	"深呼吸":         "breath",
	"息":           "breath",
	"息を吸う":        "breath",
	"respiración": "breath",
	"respiracion": "breath",
	"respirar":    "breath",
	"jadeo":       "breath",

	// cough
	"cough":    "cough",
	"coughing": "cough",
	"coughs":   "cough",
	"咳嗽":       "cough",
	"咳":        "cough",
	"轻咳":       "cough",
	"tos":      "cough",
	"toser":    "cough",

	// throat_clearing
	"throat_clearing":     "throat_clearing",
	"clear_throat":        "throat_clearing",
	"clear throat":        "throat_clearing",
	"ahem":                "throat_clearing",
	"清嗓":                  "throat_clearing",
	"清嗓子":                 "throat_clearing",
	"咳一声":                 "throat_clearing",
	"咳払い":                 "throat_clearing",
	"carraspeo":           "throat_clearing",
	"aclarar la garganta": "throat_clearing",
}

// CanonicalNonVerbal normalises raw (case-insensitive, whitespace-trimmed)
// into its canonical English non-verbal tag name ("laughter", "chuckle",
// "sigh", "breath", "cough", "throat_clearing").
func CanonicalNonVerbal(raw string) (string, bool) {
	key := strings.TrimSpace(strings.ToLower(raw))
	if key == "" {
		return "", false
	}
	if canon, ok := nonVerbalAliases[key]; ok {
		return canon, true
	}
	// Collapse internal whitespace for multi-word aliases ("clear  throat").
	if strings.ContainsAny(key, " \t\u3000") {
		key = strings.Join(strings.Fields(key), " ")
		if canon, ok := nonVerbalAliases[key]; ok {
			return canon, true
		}
	}
	return "", false
}
