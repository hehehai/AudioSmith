package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/hehehai/AudioSmith/internal/core"
)

// Music is an optional Backend extension for music generation (M1-A, thread #190).
// A Backend that does not implement Music answers 501 unsupported.
type Music interface {
	GenerateMusic(ctx context.Context, req MusicRequest) (MusicResult, error)
	MusicModels(ctx context.Context) ([]MusicModelJSON, error)
}

// MusicTools is an optional Backend extension for music style library,
// offline DSP polishing/mastering, and local LLM music writing assistance.
type MusicTools interface {
	MusicStyles(ctx context.Context, q MusicStyleQuery) ([]MusicStyleJSON, error)
	PolishMusic(ctx context.Context, req MusicPolishRequest) (MusicPolishResult, error)
	AssistMusicWriting(ctx context.Context, req MusicWritingRequest) (MusicWritingResult, error)
}

// MusicStyleQuery filters the music style library (MCP list_music_styles).
type MusicStyleQuery struct {
	Search       string `json:"search,omitempty" jsonschema:"Words to match in style name, prompt, scene, genre or tags."`
	Instrumental *bool  `json:"instrumental,omitempty" jsonschema:"Filter by instrumental (true) or vocal (false); omit for all."`
}

// MusicStyleJSON is one entry from the built-in or saved music style library.
type MusicStyleJSON struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Prompt        string   `json:"prompt"`
	Lyrics        string   `json:"lyrics,omitempty"`
	Instrumental  bool     `json:"instrumental"`
	Duration      float64  `json:"duration,omitempty"`
	BPM           int      `json:"bpm,omitempty"`
	Key           string   `json:"key,omitempty"`
	TimeSignature string   `json:"time_signature,omitempty"`
	Scene         string   `json:"scene,omitempty"`
	Genre         string   `json:"genre,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	Custom        bool     `json:"custom,omitempty"`
	Starred       bool     `json:"starred,omitempty"`
}

// MusicPolishRequest configures offline DSP music polishing/mastering.
type MusicPolishRequest struct {
	TakeID    string `json:"take_id,omitempty"`
	Path      string `json:"path,omitempty"`
	Preset    string `json:"preset,omitempty"`
	Resonance *int   `json:"resonance,omitempty"`
	DeEss     *int   `json:"de_ess,omitempty"`
	Soften    *int   `json:"soften,omitempty"`
	Normalize bool   `json:"normalize,omitempty"`
	Save      *bool  `json:"save,omitempty"`
}

// MusicPolishResult is the output of offline DSP music polishing/mastering.
type MusicPolishResult struct {
	TakeID         string  `json:"take_id,omitempty"`
	SourceTakeID   string  `json:"source_take_id,omitempty"`
	Preset         string  `json:"preset"`
	Normalized     bool    `json:"normalized,omitempty"`
	File           string  `json:"file"`
	AudioURL       string  `json:"audio_url,omitempty"`
	BeforeLUFS     float64 `json:"before_lufs"`
	BeforeTruePeak float64 `json:"before_true_peak_dbtp"`
	AfterLUFS      float64 `json:"after_lufs"`
	AfterTruePeak  float64 `json:"after_true_peak_dbtp"`
	Duration       float64 `json:"audio_seconds"`
	Credit         string  `json:"credit,omitempty"`
	TempFile       bool    `json:"-"` // caller removes File after copying when not saved as a take
}

// MusicWritingRequest asks the local LLM songwriting assistant for a draft.
type MusicWritingRequest struct {
	Mode          string  `json:"mode"`
	Idea          string  `json:"idea,omitempty"`
	Prompt        string  `json:"prompt,omitempty"`
	Lyrics        string  `json:"lyrics,omitempty"`
	Language      string  `json:"language,omitempty"`
	Instrumental  bool    `json:"instrumental,omitempty"`
	Duration      float64 `json:"duration,omitempty"`
	BPM           int     `json:"bpm,omitempty"`
	Key           string  `json:"key,omitempty"`
	TimeSignature string  `json:"time_signature,omitempty"`
}

// MusicWritingResult is the local LLM's songwriting draft.
type MusicWritingResult struct {
	Mode  string `json:"mode"`
	Text  string `json:"text"`
	Model string `json:"model,omitempty"`
}

// MusicRequest is the body of POST /v1/audio/music (and MCP generate_music).
type MusicRequest struct {
	Prompt         string  `json:"prompt"`
	Lyrics         string  `json:"lyrics,omitempty"`
	Instrumental   bool    `json:"instrumental,omitempty"`
	Duration       float64 `json:"duration,omitempty"`
	Language       string  `json:"language,omitempty"`
	Model          string  `json:"model,omitempty"`
	BPM            int     `json:"bpm,omitempty"`
	Key            string  `json:"key,omitempty"`
	TimeSignature  string  `json:"time_signature,omitempty"`
	Seed           *int64  `json:"seed,omitempty"`
	Steps          int     `json:"steps,omitempty"`
	Guidance       float64 `json:"guidance,omitempty"`
	ScoreABC       string  `json:"score_abc,omitempty"`
	Normalize      bool    `json:"normalize,omitempty"`
	Align          bool    `json:"align,omitempty"`
	SubtitleFormat string  `json:"subtitle_format,omitempty"`
	Client         string  `json:"-"`
}

// MusicResult is the JSON answer of POST /v1/audio/music.
type MusicResult struct {
	TakeID       string      `json:"take_id"`
	Model        string      `json:"model"`
	File         string      `json:"file,omitempty"`
	AudioURL     string      `json:"audio_url"`
	Duration     float64     `json:"duration"`
	GenSeconds   float64     `json:"generation_seconds"`
	SampleRate   int         `json:"sample_rate"`
	Seed         int64       `json:"seed,omitempty"`
	BPM          int         `json:"bpm,omitempty"`
	Key          string      `json:"key,omitempty"`
	ScoreABC     string      `json:"score_abc,omitempty"`
	Credit       string      `json:"credit,omitempty"`
	Aligned      bool        `json:"aligned,omitempty"`
	WordCount    int         `json:"word_count,omitempty"`
	Words        []core.Word `json:"words,omitempty"`
	Subtitle     string      `json:"subtitle,omitempty"`
	SubtitleFile string      `json:"subtitle_file,omitempty"`
	AlignWarning string      `json:"align_warning,omitempty"`
}

// MusicModelJSON is one entry of GET /v1/music/models.
type MusicModelJSON struct {
	ID               string   `json:"id"`
	Label            string   `json:"label"`
	DisplayName      string   `json:"display_name"`
	Repo             string   `json:"repo"`
	External         bool     `json:"external,omitempty"`
	DefaultURL       string   `json:"default_url,omitempty"`
	Downloaded       bool     `json:"downloaded"`
	Reachable        bool     `json:"reachable,omitempty"`
	Ready            bool     `json:"ready,omitempty"`
	Licence          string   `json:"licence,omitempty"`
	AcceptanceNeeded bool     `json:"acceptance_needed,omitempty"`
	AttributionText  string   `json:"attribution_text,omitempty"`
	AttributionURL   string   `json:"attribution_url,omitempty"`
	Capabilities     []string `json:"capabilities,omitempty"`
	Recommended      bool     `json:"recommended,omitempty"`
	MaxDuration      float64  `json:"max_duration_seconds,omitempty"`
}

func (s *Server) music() (Music, error) {
	if m, ok := s.b.(Music); ok {
		return m, nil
	}
	return nil, &Error{Status: http.StatusNotImplemented, Code: CodeUnsupported, Message: "Music generation is not enabled."}
}

func (s *Server) musicTools() (MusicTools, error) {
	if m, ok := s.b.(MusicTools); ok {
		return m, nil
	}
	return nil, &Error{Status: http.StatusNotImplemented, Code: CodeUnsupported, Message: "Music tools are not enabled."}
}

// MusicStyles lists built-in and saved music styles.
func (s *Server) MusicStyles(ctx context.Context, q MusicStyleQuery) ([]MusicStyleJSON, error) {
	m, err := s.musicTools()
	if err != nil {
		return nil, err
	}
	return m.MusicStyles(ctx, q)
}

// PolishMusic runs offline DSP polishing/mastering on a music take or sandbox WAV.
func (s *Server) PolishMusic(ctx context.Context, req MusicPolishRequest) (MusicPolishResult, error) {
	m, err := s.musicTools()
	if err != nil {
		return MusicPolishResult{}, err
	}
	req.TakeID = strings.TrimSpace(req.TakeID)
	req.Path = strings.TrimSpace(req.Path)
	if (req.TakeID == "") == (req.Path == "") {
		return MusicPolishResult{}, errInvalid("take_id", "give either take_id or path (not both)")
	}
	req.Preset = strings.ToLower(strings.TrimSpace(req.Preset))
	if req.Preset == "" {
		req.Preset = "soft"
	}
	switch req.Preset {
	case "soft", "standard", "vocals":
	default:
		return MusicPolishResult{}, errInvalid("preset", "preset is one of soft, standard, vocals")
	}
	for _, p := range []struct {
		name string
		val  *int
	}{{"resonance", req.Resonance}, {"de_ess", req.DeEss}, {"soften", req.Soften}} {
		if p.val != nil && (*p.val < 0 || *p.val > 100) {
			return MusicPolishResult{}, errInvalid(p.name, "%s must be between 0 and 100", p.name)
		}
	}
	return m.PolishMusic(ctx, req)
}

// AssistMusicWriting runs the offline local LLM songwriting assistant.
func (s *Server) AssistMusicWriting(ctx context.Context, req MusicWritingRequest) (MusicWritingResult, error) {
	m, err := s.musicTools()
	if err != nil {
		return MusicWritingResult{}, err
	}
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	switch req.Mode {
	case "write_lyrics", "next_section", "find_rhymes":
		if req.Instrumental {
			return MusicWritingResult{}, errInvalid("mode", "lyric modes are not available when instrumental is true")
		}
	case "refine_prompt", "suggest_instruments":
	default:
		return MusicWritingResult{}, errInvalid("mode", "mode is one of write_lyrics, next_section, find_rhymes, refine_prompt, suggest_instruments")
	}
	return m.AssistMusicWriting(ctx, req)
}

// GenerateMusic runs music generation through the backend (for MCP and HTTP).
func (s *Server) GenerateMusic(ctx context.Context, req MusicRequest) (MusicResult, error) {
	m, err := s.music()
	if err != nil {
		return MusicResult{}, err
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return MusicResult{}, errInvalid("prompt", "prompt is required")
	}
	if subFmt := strings.TrimSpace(req.SubtitleFormat); subFmt != "" {
		norm, err := AlignFormat("subtitle_format", subFmt)
		if err != nil {
			return MusicResult{}, err
		}
		req.SubtitleFormat = norm
		req.Align = true
	}
	return m.GenerateMusic(ctx, req)
}

// MusicModels lists available music generation models (for MCP and HTTP).
func (s *Server) MusicModels(ctx context.Context) ([]MusicModelJSON, error) {
	m, err := s.music()
	if err != nil {
		return nil, err
	}
	return m.MusicModels(ctx)
}

// v1Music is POST /v1/audio/music.
func (s *Server) v1Music(w http.ResponseWriter, r *http.Request) {
	var req MusicRequest
	if err := readJSON(w, r, 1<<20, &req); err != nil {
		writeError(w, err)
		return
	}
	req.Client = strings.TrimSpace(r.Header.Get(HeaderClient))
	res, err := s.GenerateMusic(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	if r.Header.Get(HeaderVia) == ViaLAN {
		res.File = ""
		res.SubtitleFile = ""
	}
	writeJSON(w, http.StatusOK, res)
}

// v1MusicModels is GET /v1/music/models.
func (s *Server) v1MusicModels(w http.ResponseWriter, r *http.Request) {
	models, err := s.MusicModels(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	if models == nil {
		models = []MusicModelJSON{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": models})
}
