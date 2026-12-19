package mcp

// Forced audio-text alignment tools:
//   - align_audio: align an audio/video file or an existing take against text
//   - get_take_timestamps: read stored word/chunk timestamps of a take without
//     re-running inference

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

// maxInlineAlignWords caps inline word arrays returned in MCP JSON responses;
// larger alignments are written to disk and referenced via File.
const maxInlineAlignWords = 2000

// AlignTools are the alignment tools of this file, in the order added.
var AlignTools = []string{"align_audio", "get_take_timestamps"}

type alignAudioIn struct {
	File     string `json:"file,omitempty" jsonschema:"Absolute path of an audio or video file to align (requires text). Give either file or take_id."`
	TakeID   string `json:"take_id,omitempty" jsonschema:"Existing take id from generate_speech or list_takes (omitting text uses the take's text and persists timestamps onto the take)."`
	Text     string `json:"text,omitempty" jsonschema:"Transcript text to align (required with file; optional override with take_id)."`
	Language string `json:"language,omitempty" jsonschema:"BCP-47 language code (en, zh, ja…); empty infers from text."`
	Format   string `json:"format,omitempty" jsonschema:"Output format: json (default), srt, vtt, ass, lrc or md."`
	Save     bool   `json:"save,omitempty" jsonschema:"Write the formatted output (or timestamps JSON) to AudioSmith's agents' folder and return its path in file."`
	Force    bool   `json:"force,omitempty" jsonschema:"Force re-alignment even when take_id already has saved word timestamps."`
}

type takeTimestampsIn struct {
	TakeID string `json:"take_id" jsonschema:"The take id (from generate_speech or list_takes)."`
	Format string `json:"format,omitempty" jsonschema:"Output format: json (default), srt, vtt, ass, lrc or md."`
	Save   bool   `json:"save,omitempty" jsonschema:"Write the timestamps or subtitles file to AudioSmith's agents' folder and return its path in file."`
}

type alignOut struct {
	TakeID    string         `json:"take_id,omitempty"`
	Model     string         `json:"model,omitempty"`
	Language  string         `json:"language,omitempty"`
	Duration  float64        `json:"duration"`
	WordCount int            `json:"word_count"`
	Words     []core.Word    `json:"words,omitempty"`
	Segments  []core.Segment `json:"segments,omitempty"`
	Cached    bool           `json:"cached,omitempty"`
	Formatted string         `json:"formatted,omitempty"`
	File      string         `json:"file,omitempty"`
	Note      string         `json:"note,omitempty"`
}

func (s *Server) alignAudio(ctx context.Context, req *sdk.CallToolRequest, in alignAudioIn) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	format, err := api.AlignFormat("format", in.Format)
	if err != nil {
		return nil, nil, toolError(err)
	}
	file := strings.TrimSpace(in.File)
	takeID := strings.TrimSpace(in.TakeID)
	if (file == "") == (takeID == "") {
		return nil, nil, errors.New(api.CodeInvalid + ": give either file or take_id (not both)")
	}
	if file != "" {
		resolved, err := api.InputFile("file", file)
		if err != nil {
			return nil, nil, toolError(err)
		}
		file = resolved
	}
	res, err := s.o.API.Align(ctx, api.AlignParams{
		File:       file,
		TakeID:     takeID,
		Text:       in.Text,
		Language:   in.Language,
		SaveToTake: takeID != "",
		Force:      in.Force,
	})
	if err != nil {
		return nil, nil, toolError(err)
	}
	fallback := "align"
	if takeID != "" {
		fallback = "take-" + takeID
	} else if file != "" {
		fallback = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	}
	out, err := s.buildAlignOut(res.AlignOutput, res.TakeID, res.Cached, format, in.Save, fallback)
	if err != nil {
		return nil, nil, err
	}
	return result(out)
}

func (s *Server) getTakeTimestamps(ctx context.Context, req *sdk.CallToolRequest, in takeTimestampsIn) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	format, err := api.AlignFormat("format", in.Format)
	if err != nil {
		return nil, nil, toolError(err)
	}
	t, al, err := s.o.API.TakeTimestamps(ctx, strings.TrimSpace(in.TakeID))
	if err != nil {
		return nil, nil, toolError(err)
	}
	out, err := s.buildAlignOut(al, t.ID, true, format, in.Save, "take-"+t.ID)
	if err != nil {
		return nil, nil, err
	}
	return result(out)
}

func stripSegmentWords(segs []core.Segment) []core.Segment {
	if len(segs) == 0 {
		return []core.Segment{}
	}
	out := make([]core.Segment, len(segs))
	for i, sg := range segs {
		sg.Words = nil
		out[i] = sg
	}
	return out
}

func (s *Server) buildAlignOut(al services.AlignOutput, takeID string, cached bool, format string, save bool, fallback string) (alignOut, error) {
	words := al.Words
	if words == nil {
		words = []core.Word{}
	}
	out := alignOut{
		TakeID:    takeID,
		Model:     al.Model,
		Language:  al.Language,
		Duration:  round3(al.Duration),
		WordCount: len(words),
		Cached:    cached,
	}
	autoSave := format == services.AlignFormatJSON && !save && len(words) > maxInlineAlignWords
	needExport := format != services.AlignFormatJSON || save || autoSave
	if needExport {
		title := clip(al.Text, 60)
		data, err := services.ExportAlignment(al, format, title)
		if err != nil {
			return alignOut{}, err
		}
		if format != services.AlignFormatJSON {
			out.Formatted = string(data)
		}
		if save || autoSave {
			dst, err := s.o.API.OutputFile("", "", fallback, services.AlignExportExt(format))
			if err != nil {
				return alignOut{}, toolError(err)
			}
			if err := writeBytesAtomic(dst, data); err != nil {
				return alignOut{}, err
			}
			out.File = dst
			if autoSave {
				out.Note = fmt.Sprintf("Alignment has %d words (over %d inline limit): full timestamps JSON was written to file.", len(words), maxInlineAlignWords)
			}
		}
		// When returning a formatted subtitle or saving JSON to disk, omit the
		// redundant inline Words/Segments arrays to avoid multi-copy bloat.
		return out, nil
	}
	// JSON inline mode: keep Words and strip duplicate nested Words inside Segments.
	out.Words = words
	out.Segments = stripSegmentWords(al.Segments)
	return out, nil
}

func writeBytesAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".audiosmith-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

func alignWarningOf(t core.Take) string {
	if t.Render == nil {
		return ""
	}
	for _, n := range t.Render.Warnings {
		if n.Code != services.NoticeAlignSkipped {
			continue
		}
		if reason := strings.TrimSpace(n.Params["reason"]); reason != "" {
			if code := strings.TrimSpace(n.Params["code"]); code != "" {
				return code + ": " + reason
			}
			return reason
		}
		return "forced alignment was skipped"
	}
	return ""
}

func (s *Server) addAlignTools() {
	sdk.AddTool(s.srv, &sdk.Tool{
		Name:        "align_audio",
		Title:       "Align audio with text",
		Description: "Run forced audio-text alignment on a local audio/video file or an existing take to get word-level timestamps and subtitles (json, srt, vtt, ass, lrc, md).",
	}, s.alignAudio)
	sdk.AddTool(s.srv, &sdk.Tool{
		Name:        "get_take_timestamps",
		Title:       "Get take timestamps",
		Description: "Read saved word-level (or chunk) timestamps of a take in json, srt, vtt, ass, lrc or md without re-running alignment.",
	}, s.getTakeTimestamps)
}
