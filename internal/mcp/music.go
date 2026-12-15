package mcp

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/hehehai/AudioSmith/internal/api"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type musicIn struct {
	Prompt        string  `json:"prompt" jsonschema:"What the song or instrumental should sound like: style, instruments, mood, vocal timbre, tempo."`
	Lyrics        string  `json:"lyrics,omitempty" jsonschema:"Optional lyrics with section tags such as [Verse] and [Chorus]. Ignored when instrumental is true."`
	Instrumental  bool    `json:"instrumental,omitempty" jsonschema:"Generate an instrumental track with no vocals."`
	Duration      float64 `json:"duration,omitempty" jsonschema:"Target length in seconds; empty lets the model choose."`
	Language      string  `json:"language,omitempty" jsonschema:"Vocal language BCP-47 code (en, zh, ja, fr…)."`
	Model         string  `json:"model,omitempty" jsonschema:"Music model id (e.g. ace-step-1.5-turbo-gguf or ace-music-v1-flash-local). Empty uses the recommended default."`
	BPM           int     `json:"bpm,omitempty" jsonschema:"Target tempo in beats per minute."`
	Key           string  `json:"key,omitempty" jsonschema:"Musical key, e.g. C major or A minor."`
	TimeSignature string  `json:"time_signature,omitempty" jsonschema:"Time signature, e.g. 4/4 or 3/4."`
	Seed          *int64  `json:"seed,omitempty" jsonschema:"Optional seed for reproducible generation."`
	Normalize     bool    `json:"normalize,omitempty" jsonschema:"Normalize loudness to -16 LUFS."`
	Output        string  `json:"output,omitempty" jsonschema:"inline (base64 audio in the result), file (a WAV in AudioSmith's MCP folder), or both. Empty: AudioSmith's setting."`
	Filename      string  `json:"filename,omitempty" jsonschema:"Name of the WAV written in file mode (no folders)."`
}

type musicOut struct {
	TakeID       string  `json:"take_id"`
	Model        string  `json:"model"`
	AudioSeconds float64 `json:"audio_seconds"`
	GenSeconds   float64 `json:"generation_seconds"`
	SampleRate   int     `json:"sample_rate"`
	Seed         int64   `json:"seed,omitempty"`
	BPM          int     `json:"bpm,omitempty"`
	Key          string  `json:"key,omitempty"`
	ScoreABC     string  `json:"score_abc,omitempty"`
	File         string  `json:"file,omitempty"`
	AudioURL     string  `json:"audio_url"`
	Credit       string  `json:"credit,omitempty"`
	Note         string  `json:"note,omitempty"`
}

func (s *Server) generateMusic(ctx context.Context, req *sdk.CallToolRequest, in musicIn) (*sdk.CallToolResult, any, error) {
	c := s.caller(req)
	mode := strings.ToLower(strings.TrimSpace(in.Output))
	if mode == "" {
		mode = s.o.Backend.Settings().API.Output()
	}
	if mode != "inline" && mode != "file" && mode != "both" {
		return nil, nil, errors.New("invalid_request: output is inline, file or both")
	}
	res, err := s.o.API.GenerateMusic(ctx, api.MusicRequest{
		Prompt:        in.Prompt,
		Lyrics:        in.Lyrics,
		Instrumental:  in.Instrumental,
		Duration:      in.Duration,
		Language:      in.Language,
		Model:         in.Model,
		BPM:           in.BPM,
		Key:           in.Key,
		TimeSignature: in.TimeSignature,
		Seed:          in.Seed,
		Normalize:     in.Normalize,
		Client:        c.id,
	})
	if err != nil {
		return nil, nil, toolError(err)
	}
	out := musicOut{
		TakeID:       res.TakeID,
		Model:        res.Model,
		AudioSeconds: round2(res.Duration),
		GenSeconds:   round2(res.GenSeconds),
		SampleRate:   res.SampleRate,
		Seed:         res.Seed,
		BPM:          res.BPM,
		Key:          res.Key,
		ScoreABC:     res.ScoreABC,
		AudioURL:     res.AudioURL,
		Credit:       res.Credit,
	}
	if res.Credit != "" {
		out.Note = "Credit the audio as \"" + res.Credit + "\" wherever it is published."
	}
	var extra []sdk.Content
	if mode == "inline" || mode == "both" {
		data, err := os.ReadFile(res.File)
		if err != nil {
			return nil, nil, err
		}
		if len(data) > maxInline {
			out.Note = "The track is too long to send inline: it was written to a file."
			mode = "file"
		} else {
			extra = append(extra, &sdk.AudioContent{Data: data, MIMEType: "audio/wav"})
		}
	}
	if mode == "file" || mode == "both" {
		path, err := s.writeFile(res.File, in.Filename, res.TakeID)
		if err != nil {
			return nil, nil, err
		}
		out.File = path
	}
	return result(out, extra...)
}
