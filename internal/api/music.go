package api

import (
	"context"
	"net/http"
	"strings"
)

// Music is an optional Backend extension for music generation (M1-A, thread #190).
// A Backend that does not implement Music answers 501 unsupported.
type Music interface {
	GenerateMusic(ctx context.Context, req MusicRequest) (MusicResult, error)
	MusicModels(ctx context.Context) ([]MusicModelJSON, error)
}

// MusicRequest is the body of POST /v1/audio/music (and MCP generate_music).
type MusicRequest struct {
	Prompt        string  `json:"prompt"`
	Lyrics        string  `json:"lyrics,omitempty"`
	Instrumental  bool    `json:"instrumental,omitempty"`
	Duration      float64 `json:"duration,omitempty"`
	Language      string  `json:"language,omitempty"`
	Model         string  `json:"model,omitempty"`
	BPM           int     `json:"bpm,omitempty"`
	Key           string  `json:"key,omitempty"`
	TimeSignature string  `json:"time_signature,omitempty"`
	Seed          *int64  `json:"seed,omitempty"`
	Steps         int     `json:"steps,omitempty"`
	Guidance      float64 `json:"guidance,omitempty"`
	ScoreABC      string  `json:"score_abc,omitempty"`
	Normalize     bool    `json:"normalize,omitempty"`
	Client        string  `json:"-"`
}

// MusicResult is the JSON answer of POST /v1/audio/music.
type MusicResult struct {
	TakeID     string  `json:"take_id"`
	Model      string  `json:"model"`
	File       string  `json:"file"`
	AudioURL   string  `json:"audio_url"`
	Duration   float64 `json:"duration"`
	GenSeconds float64 `json:"generation_seconds"`
	SampleRate int     `json:"sample_rate"`
	Seed       int64   `json:"seed,omitempty"`
	BPM        int     `json:"bpm,omitempty"`
	Key        string  `json:"key,omitempty"`
	ScoreABC   string  `json:"score_abc,omitempty"`
	Credit     string  `json:"credit,omitempty"`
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
}

func (s *Server) music() (Music, error) {
	if m, ok := s.b.(Music); ok {
		return m, nil
	}
	return nil, &Error{Status: http.StatusNotImplemented, Code: CodeUnsupported, Message: "Music generation is not enabled."}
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
