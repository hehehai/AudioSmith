package api

// Forced audio-text alignment endpoints:
//   - POST /v1/audio/align (multipart audio upload or JSON take_id / audio_path)
//   - GET  /v1/takes/{id}/timestamps & GET /api/takes/{id}/timestamps
//   - POST /v1/takes/{id}/align & POST /api/takes/{id}/align
//
// All operations share the same Align/TakeTimestamps methods as MCP tools.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

// CodeNotAligned is returned when timestamps are requested for a take that
// has neither forced-alignment words nor chunk timings.
const CodeNotAligned = "not_aligned"

// Aligner is an optional Backend extension for forced audio-text alignment.
// A Backend that does not implement Aligner answers 501 unsupported.
type Aligner interface {
	// Align queues a forced alignment job (owner "align:<req.ID>",
	// req.ID set by the caller) and returns its job id.
	Align(ctx context.Context, req services.AlignRequest) (string, error)
}

// AlignParams is a forced-alignment request as HTTP and MCP handlers build it.
type AlignParams struct {
	// File is a readable audio/video path (validated by the caller).
	File string
	// TakeID aligns an existing take; when set, File and Text may be empty.
	TakeID     string
	Text       string
	Language   string
	SaveToTake bool
	Force      bool
}

// AlignResult is a finished alignment run (or a cached hit on a take).
type AlignResult struct {
	services.AlignOutput
	TakeID string
	Cached bool
}

// AlignWordJSON is one timed word in alignment JSON responses.
type AlignWordJSON struct {
	Text  string   `json:"text"`
	Start float64  `json:"start"`
	End   float64  `json:"end"`
	Prob  *float64 `json:"prob,omitempty"`
}

// AlignSegmentJSON is one timed segment in alignment JSON responses.
type AlignSegmentJSON struct {
	Start float64         `json:"start"`
	End   float64         `json:"end"`
	Text  string          `json:"text"`
	Words []AlignWordJSON `json:"words,omitempty"`
}

// AlignJSON is the JSON answer of POST /v1/audio/align,
// POST /v1/takes/{id}/align and GET /v1/takes/{id}/timestamps.
type AlignJSON struct {
	Model    string             `json:"model,omitempty"`
	Language string             `json:"language,omitempty"`
	Duration float64            `json:"duration"`
	Seconds  float64            `json:"seconds,omitempty"`
	Text     string             `json:"text"`
	TakeID   string             `json:"take_id,omitempty"`
	Cached   bool               `json:"cached,omitempty"`
	Words    []AlignWordJSON    `json:"words"`
	Segments []AlignSegmentJSON `json:"segments"`
}

func (s *Server) aligner() (Aligner, error) {
	if al, ok := s.b.(Aligner); ok {
		return al, nil
	}
	return nil, &Error{Status: http.StatusNotImplemented, Code: CodeUnsupported, Message: "Forced alignment is not enabled."}
}

// AlignFormat validates an alignment response/export format ("" → "json").
func AlignFormat(param, format string) (string, error) {
	f := strings.ToLower(strings.TrimSpace(format))
	if f == "" {
		return services.AlignFormatJSON, nil
	}
	switch f {
	case services.AlignFormatJSON, services.AlignFormatSRT, services.AlignFormatVTT,
		services.AlignFormatASS, services.AlignFormatLRC, services.AlignFormatMD:
		return f, nil
	}
	return "", &Error{
		Status:  http.StatusBadRequest,
		Code:    CodeUnsupportedFormat,
		Param:   param,
		Message: fmt.Sprintf("%s is json, srt, vtt, ass, lrc or md.", param),
	}
}

// IsAlignExportFormat reports whether a TakeExport format requests a
// standalone subtitle/timestamp file instead of audio, returning the
// corresponding services.AlignFormat* identifier.
func IsAlignExportFormat(format string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case services.AlignFormatSRT:
		return services.AlignFormatSRT, true
	case services.AlignFormatVTT:
		return services.AlignFormatVTT, true
	case services.AlignFormatASS:
		return services.AlignFormatASS, true
	case services.AlignFormatLRC:
		return services.AlignFormatLRC, true
	case "timestamps_json":
		return services.AlignFormatJSON, true
	case services.AlignFormatMD:
		return services.AlignFormatMD, true
	default:
		return "", false
	}
}

// NormalizeAlsoSave validates and deduplicates TakeExport.AlsoSave entries.
func NormalizeAlsoSave(list []string) ([]string, error) {
	if len(list) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, raw := range list {
		f := strings.ToLower(strings.TrimSpace(raw))
		if f == "timestamps_json" {
			f = services.AlignFormatJSON
		}
		switch f {
		case services.AlignFormatSRT, services.AlignFormatVTT, services.AlignFormatASS,
			services.AlignFormatLRC, services.AlignFormatJSON, services.AlignFormatMD, "txt":
		default:
			return nil, errInvalid("also_save", "also_save entries must be srt, vtt, ass, lrc, json, md or txt (got %q).", raw)
		}
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out, nil
}

// AlignContentType returns the HTTP Content-Type for an alignment format.
func AlignContentType(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case services.AlignFormatSRT:
		return "application/x-subrip; charset=utf-8"
	case services.AlignFormatVTT:
		return "text/vtt; charset=utf-8"
	case services.AlignFormatMD:
		return "text/markdown; charset=utf-8"
	case services.AlignFormatASS, services.AlignFormatLRC:
		return "text/plain; charset=utf-8"
	default:
		return "application/json; charset=utf-8"
	}
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

// AlignJSONOf converts an AlignOutput into the API's JSON shape.
func AlignJSONOf(out services.AlignOutput, takeID string, cached bool) AlignJSON {
	j := AlignJSON{
		Model:    out.Model,
		Language: out.Language,
		Duration: round3(out.Duration),
		Seconds:  round3(out.Seconds),
		Text:     out.Text,
		TakeID:   takeID,
		Cached:   cached,
		Words:    make([]AlignWordJSON, 0, len(out.Words)),
		Segments: make([]AlignSegmentJSON, 0, len(out.Segments)),
	}
	for _, w := range out.Words {
		j.Words = append(j.Words, AlignWordJSON{Text: w.Text, Start: round3(w.Start), End: round3(w.End), Prob: w.Prob})
	}
	for _, seg := range out.Segments {
		js := AlignSegmentJSON{Start: round3(seg.Start), End: round3(seg.End), Text: seg.Text}
		if len(seg.Words) > 0 {
			js.Words = make([]AlignWordJSON, 0, len(seg.Words))
			for _, w := range seg.Words {
				js.Words = append(js.Words, AlignWordJSON{Text: w.Text, Start: round3(w.Start), End: round3(w.End), Prob: w.Prob})
			}
		}
		j.Segments = append(j.Segments, js)
	}
	return j
}

// Align aligns audio against text (or reuses cached timestamps on a take).
func (s *Server) Align(ctx context.Context, p AlignParams) (AlignResult, error) {
	takeID := strings.TrimSpace(p.TakeID)
	file := strings.TrimSpace(p.File)
	text := strings.TrimSpace(p.Text)
	if takeID == "" && file == "" {
		return AlignResult{}, errInvalid("file", "Give an audio file or a take_id.")
	}
	var req services.AlignRequest
	if takeID != "" {
		t, err := s.b.Take(ctx, takeID)
		if err != nil {
			return AlignResult{}, err
		}
		sameText := text == "" || text == strings.TrimSpace(t.Text)
		if !p.Force && t.HasWords() && sameText {
			return AlignResult{AlignOutput: services.TakeAlignment(t, 0, 0), TakeID: t.ID, Cached: true}, nil
		}
		reqText := firstNonEmpty(text, t.Text)
		if strings.TrimSpace(reqText) == "" {
			return AlignResult{}, errInvalid("text", "There is no text to align.")
		}
		req = services.AlignRequest{
			ID:         core.NewID(time.Now()),
			Audio:      s.b.TakeAudio(t),
			Text:       reqText,
			Language:   firstNonEmpty(strings.TrimSpace(p.Language), t.Language),
			TakeID:     t.ID,
			SaveToTake: p.SaveToTake,
		}
		if t.Render != nil && len(t.Render.Chunks) > 0 {
			req.Chunks = t.Render.Chunks
		}
	} else {
		if text == "" {
			return AlignResult{}, errInvalid("text", "text is required when aligning an audio file.")
		}
		req = services.AlignRequest{
			ID:       core.NewID(time.Now()),
			Audio:    file,
			Text:     text,
			Language: strings.TrimSpace(p.Language),
		}
	}

	if err := s.engineGate(); err != nil {
		return AlignResult{}, err
	}
	al, err := s.aligner()
	if err != nil {
		return AlignResult{}, err
	}
	x := s.w.owner(services.AlignOwner + req.ID)
	defer x.stop()
	jobID, err := al.Align(ctx, req)
	if err != nil {
		return AlignResult{}, err
	}
	job, err := waitJob(ctx, s.sched, x, jobID, s.queueTimeout(), nil)
	if err != nil {
		return AlignResult{}, err
	}
	var out services.AlignOutput
	if err := jobOutcome(job, &out); err != nil {
		return AlignResult{}, err
	}
	return AlignResult{AlignOutput: out, TakeID: takeID}, nil
}

// TakeTimestamps returns the stored timestamps (word-level or fallback chunks)
// of a saved take without running model inference.
func (s *Server) TakeTimestamps(ctx context.Context, takeID string) (core.Take, services.AlignOutput, error) {
	id := strings.TrimSpace(takeID)
	if id == "" {
		return core.Take{}, services.AlignOutput{}, errInvalid("take_id", "take_id is empty.")
	}
	t, err := s.b.Take(ctx, id)
	if err != nil {
		return core.Take{}, services.AlignOutput{}, err
	}
	hasChunks := t.Render != nil && len(t.Render.Chunks) > 0
	if !t.HasWords() && !hasChunks {
		return core.Take{}, services.AlignOutput{}, &Error{
			Status:  http.StatusConflict,
			Code:    CodeNotAligned,
			Message: fmt.Sprintf("Take %s has no timestamps yet: call POST /v1/takes/%s/align first.", t.ID, t.ID),
		}
	}
	return t, services.TakeAlignment(t, 0, 0), nil
}

// --- HTTP handlers ---------------------------------------------------------

type alignBody struct {
	TakeID         string `json:"take_id"`
	AudioPath      string `json:"audio_path"`
	Text           string `json:"text"`
	Language       string `json:"language"`
	ResponseFormat string `json:"response_format"`
	SaveToTake     *bool  `json:"save_to_take"`
	Force          bool   `json:"force"`
}

type takeAlignBody struct {
	Text           string `json:"text"`
	Language       string `json:"language"`
	Force          bool   `json:"force"`
	ResponseFormat string `json:"response_format"`
}

// v1Align is POST /v1/audio/align: accepts multipart/form-data (file + text)
// or application/json (take_id or local audio_path).
func (s *Server) v1Align(w http.ResponseWriter, r *http.Request) {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/") {
		path, name, cleanup, err := s.formFile(w, r, "file")
		if err != nil {
			writeError(w, err)
			return
		}
		defer cleanup()
		format, err := AlignFormat("response_format", r.FormValue("response_format"))
		if err != nil {
			writeError(w, err)
			return
		}
		res, err := s.Align(r.Context(), AlignParams{
			File:     path,
			Text:     r.FormValue("text"),
			Language: r.FormValue("language"),
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeAlignResponse(w, res, format, baseTitle(name))
		return
	}

	var b alignBody
	if err := readJSON(w, r, 2<<20, &b); err != nil {
		writeError(w, err)
		return
	}
	format, err := AlignFormat("response_format", b.ResponseFormat)
	if err != nil {
		writeError(w, err)
		return
	}
	takeID := strings.TrimSpace(b.TakeID)
	audioPath := strings.TrimSpace(b.AudioPath)
	if (takeID == "") == (audioPath == "") {
		writeError(w, errInvalid("take_id", "Give either take_id or audio_path (not both)."))
		return
	}
	var resolved string
	if takeID != "" && r.Header.Get(HeaderVia) == ViaLAN {
		writeError(w, &Error{
			Status:  http.StatusForbidden,
			Code:    CodeUnauthorized,
			Message: "take_id requires loopback or the API key: upload the file with multipart/form-data over LAN.",
		})
		return
	}
	if audioPath != "" {
		// Reading arbitrary local paths is not allowed for LAN PIN-only clients.
		if r.Header.Get(HeaderVia) == ViaLAN {
			writeError(w, &Error{
				Status:  http.StatusForbidden,
				Code:    CodeUnauthorized,
				Message: "audio_path requires loopback or the API key: upload the file with multipart/form-data over LAN.",
			})
			return
		}
		resolved, err = InputFile("audio_path", audioPath)
		if err != nil {
			writeError(w, err)
			return
		}
	}
	saveToTake := takeID != "" && (b.SaveToTake == nil || *b.SaveToTake)
	res, err := s.Align(r.Context(), AlignParams{
		File:       resolved,
		TakeID:     takeID,
		Text:       b.Text,
		Language:   b.Language,
		SaveToTake: saveToTake,
		Force:      b.Force,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeAlignResponse(w, res, format, "")
}

// takeTimestamps is GET /v1/takes/{id}/timestamps and GET /api/takes/{id}/timestamps.
func (s *Server) takeTimestamps(w http.ResponseWriter, r *http.Request) {
	format, err := AlignFormat("format", r.URL.Query().Get("format"))
	if err != nil {
		writeError(w, err)
		return
	}
	t, out, err := s.TakeTimestamps(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeAlignResponse(w, AlignResult{AlignOutput: out, TakeID: t.ID, Cached: true}, format, alignTitle(t.Text))
}

// alignTake is POST /v1/takes/{id}/align and POST /api/takes/{id}/align.
func (s *Server) alignTake(w http.ResponseWriter, r *http.Request) {
	var b takeAlignBody
	if err := body(w, r, &b); err != nil {
		writeError(w, err)
		return
	}
	format, err := AlignFormat("response_format", b.ResponseFormat)
	if err != nil {
		writeError(w, err)
		return
	}
	res, err := s.Align(r.Context(), AlignParams{
		TakeID:     r.PathValue("id"),
		Text:       b.Text,
		Language:   b.Language,
		SaveToTake: true,
		Force:      b.Force,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeAlignResponse(w, res, format, alignTitle(res.Text))
}

func writeAlignResponse(w http.ResponseWriter, res AlignResult, format, title string) {
	if format == services.AlignFormatJSON {
		writeJSON(w, http.StatusOK, AlignJSONOf(res.AlignOutput, res.TakeID, res.Cached))
		return
	}
	data, err := services.ExportAlignment(res.AlignOutput, format, title)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", AlignContentType(format))
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

func alignTitle(text string) string {
	s := strings.Join(strings.Fields(text), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:60])
	}
	return s
}
