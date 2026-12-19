package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/ffmpeg"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

func TestFFmpegEngineRejectsPlaylistInputs(t *testing.T) {
	dir := t.TempDir()
	m3u8 := filepath.Join(dir, "evil.m3u8")
	if err := os.WriteFile(m3u8, []byte("#EXTM3U\nfile:///etc/passwd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	disguised := filepath.Join(dir, "fake.mp3")
	if err := os.WriteFile(disguised, []byte("#EXTM3U\n#EXTINF:10,\nfile:///etc/passwd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := &ffmpeg.Tool{FFmpeg: "/nonexistent", FFprobe: "/nonexistent"}
	for _, p := range []string{m3u8, disguised} {
		if _, err := ffProbe(context.Background(), tool, p); !errors.Is(err, ffmpeg.ErrUnsafeInput) {
			t.Errorf("ffProbe(%s) = %v, want ErrUnsafeInput", filepath.Base(p), err)
		}
		if _, err := ffDecode(context.Background(), tool, "j1", proto.DecodeParams{Input: p}, nil); !errors.Is(err, ffmpeg.ErrUnsafeInput) {
			t.Errorf("ffDecode(%s) = %v, want ErrUnsafeInput", filepath.Base(p), err)
		}
		mapped := ffError(ffmpeg.ErrUnsafeInput, nil)
		var pe *proto.Error
		if !errors.As(mapped, &pe) || pe.Code != proto.CodeUnsupportedMedia {
			t.Errorf("ffError(ErrUnsafeInput) = %v, want CodeUnsupportedMedia", mapped)
		}
	}
}

func TestExportTakePreChecksAlsoSaveAlignment(t *testing.T) {
	e := newStudioEnv(t)

	// Store a take with audio but no alignment words or chunk timings.
	take := core.Take{
		ID:           "01JUNALIGNEDTAKE",
		CreatedAt:    time.Now(),
		Text:         "Unaligned take text.",
		Model:        "kokoro",
		File:         "01JUNALIGNEDTAKE.wav",
		SampleRate:   24000,
		AudioSeconds: 1.0,
	}
	writeTestWAV(t, e.lib.svc.Takes.AudioPath(take), 24000, 1.0)
	if _, err := e.lib.svc.Takes.Add(context.Background(), take); err != nil {
		t.Fatal(err)
	}

	// Attempt export into a brand-new folder with also_save: ["txt", "srt"].
	// Must fail with 409 not_aligned BEFORE creating the folder or writing any .wav/.txt.
	outDir := filepath.Join(t.TempDir(), "should-not-be-created")
	status, raw := e.rest(t, "POST", "/v1/takes/"+take.ID+"/export", map[string]any{
		"format":    "wav",
		"directory": outDir,
		"filename":  "dirty",
		"also_save": []string{"txt", "srt"},
	})
	var ae struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	json.Unmarshal(raw, &ae)
	if status != http.StatusConflict || ae.Error.Code != api.CodeNotAligned {
		t.Fatalf("export unaligned with also_save: status=%d body=%s", status, raw)
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		ents, _ := os.ReadDir(outDir)
		t.Fatalf("output dir should not exist or contain dirty files, stat err=%v entries=%v", err, ents)
	}

	// Also verify direct apiBackend.ExportTake pre-check leaves no dirty files in an existing dir.
	existingDir := t.TempDir()
	_, err := e.b.ExportTake(context.Background(), api.TakeExport{
		ID:       take.ID,
		Format:   "wav",
		Dir:      existingDir,
		Filename: "dirty2",
		AlsoSave: []string{"txt", "vtt"},
	})
	var apiErr *api.Error
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict || apiErr.Code != api.CodeNotAligned {
		t.Fatalf("backend ExportTake unaligned = %v, want 409 not_aligned", err)
	}
	if ents, _ := os.ReadDir(existingDir); len(ents) != 0 {
		t.Fatalf("direct ExportTake left dirty files: %v", ents)
	}
}

func TestAPIBackendCloseDetachesSubscription(t *testing.T) {
	e := newStudioEnv(t)

	var fired atomic.Int32
	e.b.whenDone("job-after-close", func(jobs.Job) {
		fired.Add(1)
	})

	// Close detaches bus subscription and is idempotent.
	e.b.Close()
	e.b.Close()

	e.b.jobMu.Lock()
	unsubNil := e.b.unsub == nil
	hooks := len(e.b.onEnd)
	e.b.jobMu.Unlock()
	if !unsubNil || hooks != 0 {
		t.Fatalf("after Close: unsubNil=%v hooks=%d", unsubNil, hooks)
	}

	e.lib.bus.Publish(jobs.Updated{Job: jobs.Job{ID: "job-after-close", State: jobs.StateSucceeded}})
	time.Sleep(30 * time.Millisecond)
	if fired.Load() != 0 {
		t.Fatalf("hook fired %d times after Close()", fired.Load())
	}
}
