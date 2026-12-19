package mcp

// The toolkit's tools (thread #135): the Voice isolator, Assets, the
// sample projects, voice management, the reference check and the story
// draft. Each calls an api.Server operation (internal/api/kit.go), as
// REST does; like studio.go's they touch files or the library on this
// Mac, so only clients on this Mac (or with the API key) may call them.
// kit_more.go has the small tools (design candidates, convert, models,
// watermark, probe, direction, rate fit, settings).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

// KitTools are the tools of kit.go and kit_more.go, in the order they are
// added.
var KitTools = []string{"isolate_voice", "get_isolation", "list_assets", "list_samples", "open_sample",
	"update_voice", "duplicate_voice", "export_voice", "import_voice", "preview_voice", "check_reference", "write_story",
	"design_voice_candidates", "convert_voice", "download_model", "detect_watermark", "probe_media",
	"direct_performance", "check_line_fit", "get_settings"}

// outputMode is a call's output argument, or the setting.
func (s *Server) outputMode(arg string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(arg))
	if mode == "" {
		mode = s.o.Backend.Settings().API.Output()
	}
	if mode != "inline" && mode != "file" && mode != "both" {
		return "", errors.New("invalid_request: output is inline, file or both")
	}
	return mode, nil
}

// outputModeFor resolves a call's output mode and enforces LAN PIN restrictions
// against writing files to the Mac's MCP folder.
func (s *Server) outputModeFor(c caller, arg, filename string) (string, error) {
	mode, err := s.outputMode(arg)
	if err != nil {
		return "", err
	}
	if !c.trusted() {
		if strings.TrimSpace(filename) != "" || mode == "file" {
			return "", errors.New(api.CodeUnauthorized + ": writing files to the Mac's MCP folder requires loopback or the API key; use output \"inline\" over LAN")
		}
		mode = "inline"
	}
	return mode, nil
}

// normalizeSubtitleFormat validates an optional subtitle_format argument.
func normalizeSubtitleFormat(raw string) (string, error) {
	subFmt := strings.ToLower(strings.TrimSpace(raw))
	if subFmt == "" {
		return "", nil
	}
	subFmt, err := api.AlignFormat("subtitle_format", subFmt)
	if err != nil {
		return "", toolError(err)
	}
	return subFmt, nil
}

// audioDelivery describes how to return audio inline and/or as a file.
type audioDelivery struct {
	Trusted  bool   // caller may read/write files in the Mac's agents' folder
	Mode     string // "inline", "file", or "both"
	Data     []byte // in-memory bytes, or nil to read/copy from Src
	Src      string // existing file on disk
	MIME     string // MIME type (defaults to "audio/wav")
	Name     string // requested filename in the agents' folder ("" keeps Src for trusted callers)
	Fallback string // fallback take/track id for safe .wav naming via writeFile
	Noun     string // "take" or "track" for oversized-inline note; "" uses kit default
}

// deliverAudio packages audio as inline AudioContent and/or a file according to
// d.Mode and d.Trusted. Oversized files (> maxInline) are never read into RAM:
// trusted callers fall back to a file, while untrusted LAN PIN callers get a
// download note and never receive host paths.
func (s *Server) deliverAudio(d audioDelivery) (extra []sdk.Content, file, note string, err error) {
	mode := d.Mode
	mime := firstNonEmpty(d.MIME, "audio/wav")
	if mode == "inline" || mode == "both" {
		var size int64
		if d.Data != nil {
			size = int64(len(d.Data))
		} else {
			fi, err := os.Stat(d.Src)
			if err != nil {
				return nil, "", "", err
			}
			size = fi.Size()
		}
		if (d.Data != nil && size == 0) || size > maxInline {
			switch {
			case !d.Trusted:
				note = "The " + firstNonEmpty(d.Noun, "audio") + " is too long to send inline: download it from audio_url."
			case d.Noun != "":
				note, mode = "The "+d.Noun+" is too long to send inline: it was written to a file.", "file"
			default:
				note, mode = "The audio is too long to send inline: its file is given instead.", "file"
			}
		} else {
			data := d.Data
			if data == nil {
				if data, err = os.ReadFile(d.Src); err != nil {
					return nil, "", "", err
				}
			}
			extra = append(extra, &sdk.AudioContent{Data: data, MIMEType: mime})
		}
	}
	if d.Trusted && (mode == "file" || mode == "both") {
		switch {
		case d.Fallback != "":
			file, err = s.writeFile(d.Src, d.Name, d.Fallback)
		case d.Name == "" && d.Src != "":
			file = d.Src
		case d.Data != nil:
			file, err = s.writeBytes(d.Name, d.Data)
		default:
			file, err = s.copyToSandbox(d.Src, api.SafeName(d.Name, "audio", ""))
		}
	}
	return extra, file, note, err
}

// audio is a shorthand for trusted local kit tools.
func (s *Server) audio(mode string, data []byte, src, mime, name string) (extra []sdk.Content, file, note string, err error) {
	return s.deliverAudio(audioDelivery{Trusted: true, Mode: mode, Data: data, Src: src, MIME: mime, Name: name})
}

// writeBytes writes data atomically to the agents' folder as name.
func (s *Server) writeBytes(name string, data []byte) (string, error) {
	dir := s.sandbox()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, api.SafeName(name, "audio", ""))
	if err := core.WriteFileAtomic(dst, data, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

// copyToSandbox copies src atomically into the agents' folder under safeName.
func (s *Server) copyToSandbox(src, safeName string) (string, error) {
	dir := s.sandbox()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	dst := filepath.Join(dir, safeName)
	if err := core.WriteAtomic(dst, 0o644, func(f *os.File) error {
		_, err := io.Copy(f, in)
		return err
	}); err != nil {
		return "", err
	}
	return dst, nil
}

// writeFile copies a WAV take into the sandbox under a safe .wav name.
func (s *Server) writeFile(src, name, id string) (string, error) {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == "/" || strings.HasPrefix(name, ".") {
		name = id + ".wav"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".wav") {
		name += ".wav"
	}
	return s.copyToSandbox(src, name)
}

// writeCompanionSubtitle writes a formatted subtitle file beside audioFile.
func writeCompanionSubtitle(audioFile, subFmt string, data []byte) (string, error) {
	subPath := strings.TrimSuffix(audioFile, filepath.Ext(audioFile)) + "." + services.AlignExportExt(subFmt)
	if err := core.WriteFileAtomic(subPath, data, 0o644); err != nil {
		return "", err
	}
	return subPath, nil
}

func (s *Server) isolateVoice(ctx context.Context, req *sdk.CallToolRequest, in api.IsolateRequest) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	x, err := s.o.API.StartIsolation(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	x.Next = "get_job with job_id " + x.JobID + " and wait_seconds, then get_isolation with isolation_id " + x.ID + " for the stems."
	return result(x)
}

func (s *Server) getIsolation(ctx context.Context, req *sdk.CallToolRequest, in api.IsolationQuery) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		if in.Stem != "" {
			return nil, nil, errors.New("invalid_request: stem needs isolation_id")
		}
		l, err := s.o.API.Isolations(ctx)
		if err != nil {
			return nil, nil, toolError(err)
		}
		return result(map[string]any{"count": len(l), "isolations": l})
	}
	x, err := s.o.API.Isolation(ctx, id)
	if err != nil {
		return nil, nil, toolError(err)
	}
	stem := strings.ToLower(strings.TrimSpace(in.Stem))
	if stem == "" {
		return result(x)
	}
	var file string
	for _, st := range x.Stems {
		if st.Name == stem {
			file = st.File
		}
	}
	if file == "" {
		return nil, nil, fmt.Errorf("not_found: isolation %s has no %s stem (yet): its state is %s; stems are vocals, background, clean", x.ID, stem, x.State)
	}
	mode, err := s.outputMode(in.Output)
	if err != nil {
		return nil, nil, err
	}
	extra, path, note, err := s.audio(mode, nil, file, "audio/wav", "")
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"isolation": x, "stem": stem, "file": path, "note": note}, extra...)
}

func (s *Server) listAssets(ctx context.Context, req *sdk.CallToolRequest, in api.AssetQuery) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	l, err := s.o.API.Assets(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(map[string]any{"count": len(l), "assets": l})
}

func (s *Server) listSamples(ctx context.Context, req *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	l, err := s.o.API.Samples(ctx)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(map[string]any{"count": len(l), "samples": l})
}

func (s *Server) openSample(ctx context.Context, req *sdk.CallToolRequest, in api.SampleOpen) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	o, err := s.o.API.OpenSample(ctx, in.ID)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(o)
}

func (s *Server) updateVoice(ctx context.Context, req *sdk.CallToolRequest, in api.VoiceUpdate) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	v, err := s.o.API.UpdateVoice(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(map[string]any{"voice": voiceOut(v)})
}

func (s *Server) duplicateVoice(ctx context.Context, req *sdk.CallToolRequest, in api.VoiceDuplicate) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	v, err := s.o.API.DuplicateVoice(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(map[string]any{"voice": voiceOut(v)})
}

func (s *Server) exportVoice(ctx context.Context, req *sdk.CallToolRequest, in api.VoiceExportRequest) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	out, err := s.o.API.ExportVoice(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(out)
}

func (s *Server) importVoice(ctx context.Context, req *sdk.CallToolRequest, in api.VoiceImportRequest) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	v, err := s.o.API.ImportVoice(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(v)
}

func (s *Server) previewVoice(ctx context.Context, req *sdk.CallToolRequest, in api.VoicePreviewQuery) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	mode, err := s.outputMode(in.Output)
	if err != nil {
		return nil, nil, err
	}
	p, err := s.o.API.VoicePreview(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	extra, file, note, err := s.audio(mode, p.Data, "", p.MIME, previewName(p.Name))
	if err != nil {
		return nil, nil, err
	}
	return result(map[string]any{"name": p.Name, "mime": p.MIME, "text": p.Text, "model": p.Model, "file": file, "note": note}, extra...)
}

func (s *Server) checkReference(ctx context.Context, req *sdk.CallToolRequest, in api.RefCheckRequest) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	out, err := s.o.API.CheckReference(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(out)
}

func (s *Server) writeStory(ctx context.Context, req *sdk.CallToolRequest, in api.StoryDraftRequest) (*sdk.CallToolResult, any, error) {
	if err := s.local(req); err != nil {
		return nil, nil, err
	}
	out, err := s.o.API.WriteStory(ctx, in)
	if err != nil {
		return nil, nil, toolError(err)
	}
	return result(out)
}

func (s *Server) addKitTools() {
	add := func(name, title, desc string) *sdk.Tool {
		return &sdk.Tool{Name: name, Title: title, Description: desc}
	}
	sdk.AddTool(s.srv, add("isolate_voice", "Isolate voices",
		"Voice isolator: separate the voices of an audio or video file from its music and effects, and denoise them. Returns isolation_id and job_id at once; get_job follows it, get_isolation gives the stems (vocals, background, clean)."), s.isolateVoice)
	sdk.AddTool(s.srv, add("get_isolation", "Read isolations",
		"The Voice isolator's isolations: without isolation_id all of them; with it one, its state and its stems' WAV paths; with stem, that stem's audio too."), s.getIsolation)
	sdk.AddTool(s.srv, add("list_assets", "List history files",
		"History page (legacy route /assets): every file AudioSmith made or took in, newest first (speech takes, music, story and audiobook renders, exports, dubs, isolated stems, imported recordings), with its path and the tool that opens its source."), s.listAssets)
	sdk.AddTool(s.srv, add("list_samples", "List sample projects",
		"The sample projects of Home (a story for two voices, an audiobook chapter, a narration, a dubbed clip, a meeting transcript) and whether this build has them."), s.listSamples)
	sdk.AddTool(s.srv, add("open_sample", "Open a sample project",
		"Copy a sample project into the library (a new, editable copy) and say which tool reads it (get_longform, get_dub, export_transcript, list_assets)."), s.openSample)
	sdk.AddTool(s.srv, add("update_voice", "Rename or edit a voice",
		"Change a saved voice's name, style, language, tags or reference text, as My voices' editor does."), s.updateVoice)
	sdk.AddTool(s.srv, add("duplicate_voice", "Duplicate a voice",
		"Save a copy of a saved voice (its reference, sample and portrait; not its lock or consent)."), s.duplicateVoice)
	sdk.AddTool(s.srv, add("export_voice", "Export a voice file",
		"Write a saved voice as an .asvoice file (to share it or move it to another Mac); with include_reference it can be cloned elsewhere."), s.exportVoice)
	sdk.AddTool(s.srv, add("import_voice", "Import a voice file",
		"Add a voice from an .asvoice (or VoiceStudio .ovsvoice) file to My voices; its reference is checked and cleaned afterwards."), s.importVoice)
	sdk.AddTool(s.srv, add("preview_voice", "Hear a voice",
		"A short preview clip of a saved voice, a Discover voice (gallery_id) or a model's built-in speaker (model + speaker), inline and/or as a file. Nothing is generated: use it whenever the user wants to hear or audition a voice (before choosing, saving or using it), rather than generate_speech."), s.previewVoice)
	sdk.AddTool(s.srv, add("check_reference", "Check a clone recording",
		"Grade a recording as a voice-clone reference before clone_voice (good, fine or needs_work, with what to fix: noise, length, clipping, a text mismatch). Nothing is saved."), s.checkReference)
	sdk.AddTool(s.srv, add("write_story", "Write a story draft",
		"Stories' Help me write: the writing help's language model writes a short script for two or three voices from a one-line idea; with create: true the story is made and cast. Takes up to a minute."), s.writeStory)
	s.addMoreTools() // kit_more.go
}

// previewName is a preview clip's file name: "preview-<name>.<ext>" with
// inner extensions dropped (a Discover clip is "c-x.asvoice.ogg": Mac
// test #136 got "preview-c-x.asvoice.ogg").
func previewName(name string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for e := filepath.Ext(base); e != "" && len(e) <= 8 && !strings.Contains(e, " "); e = filepath.Ext(base) {
		base = strings.TrimSuffix(base, e)
	}
	return "preview-" + base + ext
}
