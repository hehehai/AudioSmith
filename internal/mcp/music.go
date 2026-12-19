package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type musicIn struct {
	Prompt         string  `json:"prompt" jsonschema:"What the song or instrumental should sound like: style, instruments, mood, vocal timbre, tempo."`
	Lyrics         string  `json:"lyrics,omitempty" jsonschema:"Optional lyrics with section tags such as [Verse] and [Chorus]. Ignored when instrumental is true."`
	Instrumental   bool    `json:"instrumental,omitempty" jsonschema:"Generate an instrumental track with no vocals."`
	Duration       float64 `json:"duration,omitempty" jsonschema:"Target length in seconds; empty lets the model choose."`
	Language       string  `json:"language,omitempty" jsonschema:"Vocal language BCP-47 code (en, zh, ja, fr…)."`
	Model          string  `json:"model,omitempty" jsonschema:"Music model id from list_music_models (e.g. ace-step-1.5-turbo-gguf, ace-step-1.5-sft-gguf, or ace-music-v1-flash-mlx). Empty uses the recommended default."`
	BPM            int     `json:"bpm,omitempty" jsonschema:"Target tempo in beats per minute."`
	Key            string  `json:"key,omitempty" jsonschema:"Musical key, e.g. C major or A minor."`
	TimeSignature  string  `json:"time_signature,omitempty" jsonschema:"Time signature, e.g. 4/4 or 3/4."`
	Seed           *int64  `json:"seed,omitempty" jsonschema:"Optional seed for reproducible generation."`
	Normalize      bool    `json:"normalize,omitempty" jsonschema:"Normalize loudness to -16 LUFS."`
	Align          bool    `json:"align,omitempty" jsonschema:"Run forced alignment on vocal lyrics after generation to attach word-level timestamps to the take (default false)."`
	SubtitleFormat string  `json:"subtitle_format,omitempty" jsonschema:"Also return formatted lyric timestamps (srt, vtt, ass, lrc, json or md); implies align: true and writes a companion file beside the WAV in file/both mode."`
	Output         string  `json:"output,omitempty" jsonschema:"inline (base64 audio in the result), file (a WAV in AudioSmith's MCP folder), or both. Empty: AudioSmith's setting."`
	Filename       string  `json:"filename,omitempty" jsonschema:"Name of the WAV written in file mode (no folders)."`
}

type musicOut struct {
	TakeID       string      `json:"take_id"`
	Model        string      `json:"model"`
	AudioSeconds float64     `json:"audio_seconds"`
	GenSeconds   float64     `json:"generation_seconds"`
	SampleRate   int         `json:"sample_rate"`
	Seed         int64       `json:"seed,omitempty"`
	BPM          int         `json:"bpm,omitempty"`
	Key          string      `json:"key,omitempty"`
	ScoreABC     string      `json:"score_abc,omitempty"`
	File         string      `json:"file,omitempty"`
	AudioURL     string      `json:"audio_url"`
	Aligned      bool        `json:"aligned,omitempty"`
	WordCount    int         `json:"word_count,omitempty"`
	Words        []core.Word `json:"words,omitempty"`
	Subtitle     string      `json:"subtitle,omitempty"`
	SubtitleFile string      `json:"subtitle_file,omitempty"`
	AlignWarning string      `json:"align_warning,omitempty"`
	Credit       string      `json:"credit,omitempty"`
	Note         string      `json:"note,omitempty"`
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
	if !c.trusted() {
		if strings.TrimSpace(in.Filename) != "" || mode == "file" {
			return nil, nil, errors.New(api.CodeUnauthorized + ": writing files to the Mac's MCP folder requires loopback or the API key; use output \"inline\" over LAN")
		}
		mode = "inline"
	}
	subFmt := strings.ToLower(strings.TrimSpace(in.SubtitleFormat))
	if subFmt != "" {
		var err error
		if subFmt, err = api.AlignFormat("subtitle_format", subFmt); err != nil {
			return nil, nil, toolError(err)
		}
	}
	wantAlign := in.Align || subFmt != ""
	res, err := s.o.API.GenerateMusic(ctx, api.MusicRequest{
		Prompt:         in.Prompt,
		Lyrics:         in.Lyrics,
		Instrumental:   in.Instrumental,
		Duration:       in.Duration,
		Language:       in.Language,
		Model:          in.Model,
		BPM:            in.BPM,
		Key:            in.Key,
		TimeSignature:  in.TimeSignature,
		Seed:           in.Seed,
		Normalize:      in.Normalize,
		Align:          wantAlign,
		SubtitleFormat: subFmt,
		Client:         c.id,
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
		Aligned:      res.Aligned,
		WordCount:    res.WordCount,
		Subtitle:     res.Subtitle,
		AlignWarning: res.AlignWarning,
		Credit:       res.Credit,
	}
	if wantAlign && len(res.Words) > 0 {
		out.Words = res.Words
	}
	if res.Credit != "" {
		out.Note = "Credit the audio as \"" + res.Credit + "\" wherever it is published."
	}
	var extra []sdk.Content
	if mode == "inline" || mode == "both" {
		fi, err := os.Stat(res.File)
		if err != nil {
			return nil, nil, err
		}
		if fi.Size() > maxInline {
			if c.trusted() {
				out.Note = "The track is too long to send inline: it was written to a file."
				mode = "file"
			} else {
				out.Note = "The track is too long to send inline: download it from audio_url."
			}
		} else {
			data, err := os.ReadFile(res.File)
			if err != nil {
				return nil, nil, err
			}
			extra = append(extra, &sdk.AudioContent{Data: data, MIMEType: "audio/wav"})
		}
	}
	if c.trusted() && (mode == "file" || mode == "both") {
		path, err := s.writeFile(res.File, in.Filename, res.TakeID)
		if err != nil {
			return nil, nil, err
		}
		out.File = path
	}
	if subFmt != "" && out.Subtitle == "" && len(res.Words) > 0 {
		al := services.AlignOutput{
			Audio:    res.File,
			Duration: res.Duration,
			Words:    res.Words,
		}
		if data, err := services.ExportAlignment(al, subFmt, clip(in.Prompt, 60)); err == nil {
			out.Subtitle = string(data)
		}
	}
	if c.trusted() && subFmt != "" && out.Subtitle != "" && out.File != "" {
		subPath := strings.TrimSuffix(out.File, filepath.Ext(out.File)) + "." + services.AlignExportExt(subFmt)
		if err := writeBytesAtomic(subPath, []byte(out.Subtitle)); err != nil {
			return nil, nil, err
		}
		out.SubtitleFile = subPath
	}
	return result(out, extra...)
}

func (s *Server) listMusicModels(ctx context.Context, req *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, any, error) {
	s.caller(req)
	models, err := s.o.API.MusicModels(ctx)
	if err != nil {
		return nil, nil, toolError(err)
	}
	if models == nil {
		models = []api.MusicModelJSON{}
	}
	return result(map[string]any{"count": len(models), "models": models})
}

func (s *Server) listMusicStyles(ctx context.Context, req *sdk.CallToolRequest, in api.MusicStyleQuery) (*sdk.CallToolResult, any, error) {
	s.caller(req)
	styles, err := s.o.API.MusicStyles(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	if styles == nil {
		styles = []api.MusicStyleJSON{}
	}
	return result(map[string]any{"count": len(styles), "styles": styles})
}

type polishMusicIn struct {
	TakeID    string `json:"take_id,omitempty" jsonschema:"Music take id to polish (from generate_music or list_takes). Give either take_id or path."`
	Path      string `json:"path,omitempty" jsonschema:"WAV path inside AudioSmith's MCP folder (absolute path or filename). Give either take_id or path."`
	Preset    string `json:"preset,omitempty" jsonschema:"DSP preset: soft (default), standard, or vocals."`
	Resonance *int   `json:"resonance,omitempty" jsonschema:"Optional resonance control override (0–100); empty uses the preset default."`
	DeEss     *int   `json:"de_ess,omitempty" jsonschema:"Optional de-essing override (0–100); empty uses the preset default."`
	Soften    *int   `json:"soften,omitempty" jsonschema:"Optional treble softening override (0–100); empty uses the preset default."`
	Normalize bool   `json:"normalize,omitempty" jsonschema:"Normalize processed loudness to -16 LUFS."`
	Save      *bool  `json:"save,omitempty" jsonschema:"When take_id is given, save the polished track as a new take in History (default true)."`
	Filename  string `json:"filename,omitempty" jsonschema:"Output WAV filename written in AudioSmith's MCP folder (no folders)."`
}

type polishMusicOut struct {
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
	AudioSeconds   float64 `json:"audio_seconds"`
	Credit         string  `json:"credit,omitempty"`
}

// sandboxPath resolves path strictly inside AudioSmith's MCP folder.
func (s *Server) sandboxPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("invalid_request: path is required")
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	boxRaw := s.sandbox()
	if !filepath.IsAbs(path) {
		if strings.ContainsAny(path, `/\`) || path == "." || path == ".." {
			return "", fmt.Errorf("%s: path must be a filename or absolute path inside AudioSmith's MCP folder", api.CodePathNotAllowed)
		}
		path = filepath.Join(boxRaw, path)
	}
	notAllowed := fmt.Errorf("%s: polish_music path must stay inside AudioSmith's MCP folder", api.CodePathNotAllowed)
	box, err := filepath.EvalSymlinks(boxRaw)
	if err != nil {
		return "", notAllowed
	}
	if !inside(box, filepath.Clean(path)) && !inside(boxRaw, filepath.Clean(path)) {
		return "", notAllowed
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || !inside(box, real) {
		return "", notAllowed
	}
	return real, nil
}

func (s *Server) polishMusic(ctx context.Context, req *sdk.CallToolRequest, in polishMusicIn) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	takeID := strings.TrimSpace(in.TakeID)
	rawPath := strings.TrimSpace(in.Path)
	if (takeID == "") == (rawPath == "") {
		return nil, nil, errors.New("invalid_request: give either take_id or path (not both)")
	}
	var resolvedPath string
	if takeID == "" {
		var err error
		if resolvedPath, err = s.sandboxPath(rawPath); err != nil {
			return nil, nil, err
		}
	}

	res, err := s.o.API.PolishMusic(ctx, api.MusicPolishRequest{
		TakeID:    takeID,
		Path:      resolvedPath,
		Preset:    in.Preset,
		Resonance: in.Resonance,
		DeEss:     in.DeEss,
		Soften:    in.Soften,
		Normalize: in.Normalize,
		Save:      in.Save,
	})
	if err != nil {
		return nil, nil, toolError(err)
	}
	if res.TempFile {
		defer os.Remove(res.File)
	}

	base := res.TakeID
	if base == "" {
		if takeID != "" {
			base = takeID + "-" + res.Preset
		} else {
			stem := strings.TrimSuffix(filepath.Base(resolvedPath), filepath.Ext(resolvedPath))
			base = stem + "-" + res.Preset
		}
	}
	outPath, err := s.writeFile(res.File, in.Filename, base)
	if err != nil {
		return nil, nil, err
	}
	return result(polishMusicOut{
		TakeID:         res.TakeID,
		SourceTakeID:   res.SourceTakeID,
		Preset:         res.Preset,
		Normalized:     res.Normalized,
		File:           outPath,
		AudioURL:       res.AudioURL,
		BeforeLUFS:     round2(res.BeforeLUFS),
		BeforeTruePeak: round2(res.BeforeTruePeak),
		AfterLUFS:      round2(res.AfterLUFS),
		AfterTruePeak:  round2(res.AfterTruePeak),
		AudioSeconds:   round2(res.Duration),
		Credit:         res.Credit,
	})
}

type assistMusicWritingIn struct {
	Mode          string  `json:"mode" jsonschema:"Writing mode: write_lyrics, next_section, find_rhymes, refine_prompt, or suggest_instruments."`
	Idea          string  `json:"idea,omitempty" jsonschema:"Theme, section request, rhyme word, or creative direction."`
	Prompt        string  `json:"prompt,omitempty" jsonschema:"Existing musical style prompt."`
	Lyrics        string  `json:"lyrics,omitempty" jsonschema:"Existing lyrics (for next_section or find_rhymes)."`
	Language      string  `json:"language,omitempty" jsonschema:"Language code or name (en, zh, ja, es…); empty uses AudioSmith's locale."`
	Instrumental  bool    `json:"instrumental,omitempty" jsonschema:"true for an instrumental track (only refine_prompt and suggest_instruments apply)."`
	Duration      float64 `json:"duration,omitempty" jsonschema:"Target track duration in seconds."`
	BPM           int     `json:"bpm,omitempty" jsonschema:"Target tempo in beats per minute."`
	Key           string  `json:"key,omitempty" jsonschema:"Musical key, e.g. C major or A minor."`
	TimeSignature string  `json:"time_signature,omitempty" jsonschema:"Time signature, e.g. 4/4 or 3/4."`
}

func (s *Server) assistMusicWriting(ctx context.Context, req *sdk.CallToolRequest, in assistMusicWritingIn) (*sdk.CallToolResult, any, error) {
	s.caller(req)
	res, err := s.o.API.AssistMusicWriting(ctx, api.MusicWritingRequest{
		Mode:          in.Mode,
		Idea:          in.Idea,
		Prompt:        in.Prompt,
		Lyrics:        in.Lyrics,
		Language:      in.Language,
		Instrumental:  in.Instrumental,
		Duration:      in.Duration,
		BPM:           in.BPM,
		Key:           in.Key,
		TimeSignature: in.TimeSignature,
	})
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(res)
}
