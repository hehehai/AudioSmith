package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

func TestTranscribeOutputFormatAndExport(t *testing.T) {
	dir := t.TempDir()
	a, _, tt := newTestAppIn(t, dir)
	a.navigate("/transcripts")
	tt.Frame()

	// Default output format is TXT.
	if a.trOutputFormat() != settings.TranscribeOutputTXT {
		t.Fatalf("default output format = %q, want txt", a.trOutputFormat())
	}

	// Switch preferred output format to md and verify persistence across restart.
	a.updateSettings(func(s *settings.Settings) { s.Transcribe.OutputFormat = settings.TranscribeOutputMD })
	tt.Frame()
	if a.trOutputFormat() != settings.TranscribeOutputMD {
		t.Fatalf("output format = %q, want md", a.trOutputFormat())
	}
	if order := a.trExportOrder(); len(order) != len(services.ExportFormats) || order[0] != services.ExportMD {
		t.Fatalf("export order = %v, want md first", order)
	}

	a.lib.close()
	b, _, tt2 := newTestAppIn(t, dir)
	if got := b.trOutputFormat(); got != settings.TranscribeOutputMD {
		t.Fatalf("reloaded output format = %q, want md", got)
	}

	tr := core.Transcript{
		ID:        "tr-issue27",
		Title:     "Design Review.m4a",
		CreatedAt: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC),
		Language:  "zh",
		Duration:  90,
		Model:     "mlx-community/Qwen3-ASR-1.7B-4bit",
		Speakers:  map[string]string{"S1": "张工"},
		Segments: []core.TranscriptSegment{
			{Start: 83, End: 88, Speaker: "S1", Text: "请确认输出格式。"},
		},
	}
	putTranscript(t, b, tr)
	b.selectTranscript(tr.ID)
	tt2.Frame()
	b.trDetail = &tr
	tt2.Frame()

	// Copy uses preferred format (md).
	if err := tt2.Click("Copy"); err != nil {
		t.Fatalf("click Copy: %v", err)
	}
	tt2.Frame()
	if clip := tt2.Clipboard(); !strings.Contains(clip, "# Design Review.m4a") || !strings.Contains(clip, "[00:01:23] 张工: 请确认输出格式。") {
		t.Fatalf("clipboard = %q", clip)
	}

	// Export md, md-plain (both .md) and ass (.ass).
	oldDir := trExportDir
	trExportDir = t.TempDir()
	defer func() { trExportDir = oldDir }()

	b.exportTranscript(services.ExportMD)
	mdPath := filepath.Join(trExportDir, "Design Review.md")
	mdData, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read exported md: %v", err)
	}
	if !strings.Contains(string(mdData), "[00:01:23] 张工: 请确认输出格式。") {
		t.Fatalf("md content = %q", string(mdData))
	}

	b.exportTranscript(services.ExportMDPlain)
	plainData, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read exported md-plain: %v", err)
	}
	if !strings.Contains(string(plainData), "**张工:** 请确认输出格式。") || strings.Contains(string(plainData), "[00:01:23]") {
		t.Fatalf("md-plain content = %q", string(plainData))
	}

	b.exportTranscript(services.ExportASS)
	assData, err := os.ReadFile(filepath.Join(trExportDir, "Design Review.ass"))
	if err != nil {
		t.Fatalf("read exported ass: %v", err)
	}
	if !strings.Contains(string(assData), "[Script Info]") || !strings.Contains(string(assData), "[Events]") {
		t.Fatalf("ass content = %q", string(assData))
	}
}

func TestTranscribeModelPickerAndStatusSummary(t *testing.T) {
	m := newM2Test(t)
	a, _, tt := m.a, m.eng, m.tt
	a.navigate("/transcripts")
	tt.Frame()

	// Default: Qwen3-ASR 0.6B, Auto-detect, With word timestamps (Accurate mode).
	if !tt.HasText("Qwen3-ASR 0.6B · Auto-detect · With word timestamps") {
		t.Fatalf("default status line missing: %q", tt.Texts())
	}

	// Switch to Qwen3-ASR 1.7B + Chinese.
	a.setTranscribeModel("qwen3-asr-1.7b-4bit")
	a.updateSettings(func(s *settings.Settings) { s.Transcribe.Language = "zh" })
	tt.Frame()
	if a.prefs.Transcribe.FastModel != "qwen3-asr-1.7b-4bit" || a.prefs.Transcribe.AccurateModel != "qwen3-asr-1.7b-4bit" {
		t.Fatalf("settings not synced: %+v", a.prefs.Transcribe)
	}
	if line := a.trModelLine(); !strings.Contains(line, "Qwen3-ASR 1.7B") || !strings.Contains(line, "Chinese") || !strings.Contains(line, "With word timestamps") {
		t.Fatalf("1.7B zh status line = %q", line)
	}

	// Switch to Fast mode: word timestamps become false.
	tt.Click("Fast")
	tt.Frame()
	if line := a.trModelLine(); !strings.Contains(line, "Qwen3-ASR 1.7B") || !strings.Contains(line, "No word timestamps") {
		t.Fatalf("fast status line = %q", line)
	}

	// Switch to Whisper large-v3 and Parakeet TDT 0.6B v3.
	a.setTranscribeModel("whisper-large-v3-4bit")
	tt.Frame()
	if !strings.Contains(a.trModelLine(), "Whisper large-v3") {
		t.Fatalf("whisper status line = %q", a.trModelLine())
	}
	a.setTranscribeModel("parakeet-tdt-0.6b-v3")
	tt.Frame()
	if !strings.Contains(a.trModelLine(), "Parakeet TDT 0.6B v3") {
		t.Fatalf("parakeet status line = %q", a.trModelLine())
	}

	// Turning Speakers on overrides to MOSS-Transcribe-Diarize.
	a.toggleTranscribeSpeakers()
	tt.Frame()
	if !strings.Contains(a.trModelLine(), "MOSS-Transcribe-Diarize 0.9B") {
		t.Fatalf("speakers status line = %q", a.trModelLine())
	}
}
