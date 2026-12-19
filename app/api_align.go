package main

// Forced-alignment backend wiring (api.Aligner) and take subtitle/timestamp
// export helpers (standalone and companion files via also_save).

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

var _ api.Aligner = (*apiBackend)(nil)

// Align queues a forced-alignment job through the app's Align service.
func (b *apiBackend) Align(ctx context.Context, req services.AlignRequest) (string, error) {
	if b.lib == nil || b.lib.svc == nil || b.lib.svc.Align == nil {
		return "", fmt.Errorf("align: %w", core.ErrUnsupported)
	}
	_, id, err := b.lib.svc.Align.Submit(ctx, req)
	return id, err
}

// exportTakeAlignment writes a standalone subtitle or timestamp file
// (srt, vtt, ass, lrc, timestamps_json, md) for take t without re-encoding audio.
func (b *apiBackend) exportTakeAlignment(ctx context.Context, t core.Take, req api.TakeExport, alignFmt string) (api.ExportJSON, error) {
	hasChunks := t.Render != nil && len(t.Render.Chunks) > 0
	if !t.HasWords() && !hasChunks {
		return api.ExportJSON{}, &api.Error{
			Status:  http.StatusConflict,
			Code:    api.CodeNotAligned,
			Message: fmt.Sprintf("Take %s has no timestamps yet: call POST /v1/takes/%s/align or align_audio first.", t.ID, t.ID),
		}
	}
	al := services.TakeAlignment(t, 0, 0)
	title := firstOf(strings.TrimSpace(req.Title), exportTitle(t.Text))
	data, err := services.ExportAlignment(al, alignFmt, title)
	if err != nil {
		return api.ExportJSON{}, err
	}
	ext := services.AlignExportExt(alignFmt)
	fallback := strings.TrimSuffix(exportName(&t), ".wav")
	dst := filepath.Join(req.Dir, api.SafeName(req.Filename, fallback, ext))
	if err := writeExportFileAtomic(dst, data); err != nil {
		return api.ExportJSON{}, err
	}
	recTitle := strings.Join(strings.Fields(t.Text), " ")
	if r := []rune(recTitle); len(r) > 80 {
		recTitle = string(r[:80]) + "…"
	}
	b.lib.svc.Library.RecordExport(ctx, core.Export{Kind: "take", SourceID: t.ID, Title: recTitle, Path: dst, Format: ext})
	return api.ExportJSON{
		Files:   []string{dst},
		Format:  strings.ToLower(strings.TrimSpace(req.Format)),
		Bytes:   int64(len(data)),
		Seconds: round2(al.Duration),
	}, nil
}

// checkTakeCompanions validates before any audio export that explicit also_save
// timing formats are backed by stored timestamps on take t.
func checkTakeCompanions(t core.Take, req api.TakeExport) error {
	if len(req.AlsoSave) == 0 {
		return nil
	}
	hasChunks := t.Render != nil && len(t.Render.Chunks) > 0
	if t.HasWords() || hasChunks {
		return nil
	}
	for _, f := range req.AlsoSave {
		if f == "txt" {
			continue
		}
		return &api.Error{
			Status:  http.StatusConflict,
			Code:    api.CodeNotAligned,
			Message: fmt.Sprintf("Take %s has no timestamps yet for %s: call POST /v1/takes/%s/align or align_audio first.", t.ID, f, t.ID),
		}
	}
	return nil
}

// writeTakeCompanions writes the requested companion files beside dst
// (from req.AlsoSave plus legacy req.Script and req.Subtitles), calibrating
// timestamps to the exported audio's trimmed offset and duration.
func writeTakeCompanions(t core.Take, dst string, res services.ExportedAudio, req api.TakeExport) ([]string, error) {
	list := slices.Clone(req.AlsoSave)
	add := func(f string) {
		if !slices.Contains(list, f) {
			list = append(list, f)
		}
	}
	if req.Script {
		add("txt")
	}
	if req.Subtitles {
		add(services.AlignFormatSRT)
	}
	if len(list) == 0 {
		return nil, nil
	}

	hasChunks := t.Render != nil && len(t.Render.Chunks) > 0
	hasTiming := t.HasWords() || hasChunks
	base := strings.TrimSuffix(dst, filepath.Ext(dst))
	title := firstOf(strings.TrimSpace(req.Title), exportTitle(t.Text))
	var al services.AlignOutput
	if hasTiming {
		al = services.TakeAlignment(t, res.Offset, res.Seconds)
	}

	var extras []string
	for _, f := range list {
		if f == "txt" {
			p := base + ".txt"
			if err := writeExportFileAtomic(p, []byte(strings.TrimSpace(t.Text)+"\n")); err != nil {
				return extras, err
			}
			extras = append(extras, p)
			continue
		}
		if !hasTiming {
			// Legacy subtitles: true silently skips untimed takes; explicit
			// also_save entries report not_aligned clearly.
			if slices.Contains(req.AlsoSave, f) {
				return extras, &api.Error{
					Status:  http.StatusConflict,
					Code:    api.CodeNotAligned,
					Message: fmt.Sprintf("Take %s has no timestamps yet for %s: call POST /v1/takes/%s/align or align_audio first.", t.ID, f, t.ID),
				}
			}
			continue
		}
		data, err := services.ExportAlignment(al, f, title)
		if err != nil {
			return extras, err
		}
		p := base + "." + services.AlignExportExt(f)
		if err := writeExportFileAtomic(p, data); err != nil {
			return extras, err
		}
		extras = append(extras, p)
	}
	return extras, nil
}

func writeExportFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".audiosmith-export-*")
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
