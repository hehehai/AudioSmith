package neutts

import (
	"encoding/json"
	"strings"
)

// Helper JSON-lines protocol methods (aligned with neutts-helper).
const (
	methodHello      = "hello"
	methodSynthesize = "synthesize"
	methodUnload     = "unload"
	methodShutdown   = "shutdown"
)

// request is one JSON-line request sent on stdin to audiosmith-neutts.
type request struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

// synthesizeParams is the params payload of a "synthesize" request.
type synthesizeParams struct {
	ModelDir string `json:"modelDir"`
	DataDir  string `json:"dataDir,omitempty"`
	Voice    string `json:"voice,omitempty"`
	RefAudio string `json:"refAudio,omitempty"`
	RefText  string `json:"refText,omitempty"`
	Language string `json:"language,omitempty"`
	Text     string `json:"text"`
	Seed     int64  `json:"seed"`
	Output   string `json:"output"`
	Stream   bool   `json:"stream"`
	Words    bool   `json:"words"`
	CacheDir string `json:"cacheDir,omitempty"`
}

// HelloResult is returned by the "hello" handshake.
type HelloResult struct {
	Version          string `json:"version"`
	SampleRate       int    `json:"sampleRate"`
	TelemetryEnabled bool   `json:"telemetryEnabled"`
	TelemetryURL     string `json:"telemetryUrl"`
}

// wireWord is one native word-level timing emitted by audiosmith-neutts.
type wireWord struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// wireSynthesizeResult is the final result payload of a "synthesize" request.
type wireSynthesizeResult struct {
	Output       string     `json:"output"`
	SampleRate   int        `json:"sampleRate"`
	Channels     int        `json:"channels"`
	Frames       int64      `json:"frames"`
	AudioSeconds float64    `json:"audioSeconds"`
	Seconds      float64    `json:"seconds"`
	RTF          float64    `json:"rtf"`
	Compute      string     `json:"compute,omitempty"`
	CutShort     bool       `json:"cutShort,omitempty"`
	Words        []wireWord `json:"words,omitempty"`
}

// wireError is an error payload returned by audiosmith-neutts.
type wireError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// wireMessage decodes either a streaming event or a final response line from
// audiosmith-neutts stdout.
type wireMessage struct {
	ID         string          `json:"id,omitempty"`
	Event      string          `json:"event,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      *wireError      `json:"error,omitempty"`
	PCM16LE    string          `json:"pcm16le,omitempty"`
	SampleRate int             `json:"sampleRate,omitempty"`
	Channels   int             `json:"channels,omitempty"`
}

// supportedLanguages are the 9 ISO 639-1 language codes NeuTTS Mini 1 speaks.
var supportedLanguages = map[string]bool{
	"en": true,
	"zh": true,
	"ja": true,
	"ko": true,
	"fr": true,
	"de": true,
	"es": true,
	"pt": true,
	"it": true,
}

// languageAliases map common English names and regional variants onto the
// 9 ISO 639-1 codes accepted by audiosmith-neutts.
var languageAliases = map[string]string{
	"english":    "en",
	"chinese":    "zh",
	"mandarin":   "zh",
	"cmn":        "zh",
	"zho":        "zh",
	"chi":        "zh",
	"中文":         "zh",
	"japanese":   "ja",
	"jpn":        "ja",
	"korean":     "ko",
	"kor":        "ko",
	"french":     "fr",
	"fra":        "fr",
	"fre":        "fr",
	"german":     "de",
	"deu":        "de",
	"ger":        "de",
	"spanish":    "es",
	"spa":        "es",
	"portuguese": "pt",
	"por":        "pt",
	"italian":    "it",
	"ita":        "it",
	"eng":        "en",
}

// NormalizeLanguage maps a catalogue language value, English name, or BCP-47
// tag ("Chinese", "zh-Hans", "en-US", "pt-BR"...) to one of the 9 ISO 639-1
// codes supported by NeuTTS Mini 1 ("en", "zh", "ja", "ko", "fr", "de", "es",
// "pt", "it"). Returns "" for empty, "auto", or unsupported inputs.
func NormalizeLanguage(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if lower == "auto" {
		return ""
	}
	if supportedLanguages[lower] {
		return lower
	}
	if mapped, ok := languageAliases[lower]; ok {
		return mapped
	}
	// Strip BCP-47 subtags (e.g. zh-Hans, zh_CN, en-US, pt-BR).
	norm := strings.ReplaceAll(lower, "_", "-")
	if base, _, ok := strings.Cut(norm, "-"); ok {
		if supportedLanguages[base] {
			return base
		}
		if mapped, ok := languageAliases[base]; ok {
			return mapped
		}
	}
	return ""
}
