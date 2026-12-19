package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

// TestExportDialogAlignmentFormatsAndOffset checks word-level timestamp
// extras (SRT, VTT, ASS, LRC, JSON), trim offset calibration, and
// "Export timestamps only" without transcoding audio.
func TestExportDialogAlignmentFormatsAndOffset(t *testing.T) {
	a, _, tt := newTestApp(t)
	tk := alignedTake(t, a, "T-EX-AL", true)
	dir := t.TempDir()
	exportSaveDir = dir
	t.Cleanup(func() { exportSaveDir = "" })

	a.openExport(tk)
	tt.Frame()
	for _, want := range []string{
		"Includes word-level timestamps",
		"Subtitles timed to the audio (.srt)",
		"Web subtitles (.vtt)",
		"SubStation Alpha subtitles (.ass)",
		"LRC timeline (.lrc)",
		"Word-level timestamps (.json)",
		"Export timestamps only",
	} {
		if !tt.HasText(want) {
			t.Errorf("export dialog lacks %q: %q", want, tt.Texts())
		}
	}

	// Export timestamps only (VTT + JSON) without writing WAV.
	*a.exp.extras["vtt"] = true
	*a.exp.extras["json"] = true
	a.bump()
	tt.Frame()
	if err := tt.Click("Export timestamps only"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	base := filepath.Join(dir, "Hello world")
	if _, err := os.Stat(base + ".wav"); !os.IsNotExist(err) {
		t.Fatalf("timestamps-only export should not create WAV: %v", err)
	}
	vttData, err := os.ReadFile(base + ".vtt")
	if err != nil || !strings.Contains(string(vttData), "WEBVTT") {
		t.Fatalf("vtt = %q err=%v", vttData, err)
	}
	jsonData, err := os.ReadFile(base + ".json")
	if err != nil || !strings.Contains(string(jsonData), `"words"`) {
		t.Fatalf("json = %q err=%v", jsonData, err)
	}

	// Export audio + all 5 timing formats + script.
	dir2 := t.TempDir()
	exportSaveDir = dir2
	a.openExport(tk)
	for _, k := range []string{"script", "subtitles", "vtt", "ass", "lrc", "json"} {
		*a.exp.extras[k] = true
	}
	a.bump()
	tt.Frame()
	if err := tt.Click("Export"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	base2 := filepath.Join(dir2, "Hello world")
	for _, ext := range []string{".wav", ".txt", ".srt", ".vtt", ".ass", ".lrc", ".json"} {
		if st, err := os.Stat(base2 + ext); err != nil || st.Size() == 0 {
			t.Errorf("expected non-empty %s: err=%v", ext, err)
		}
	}

	// Silence trim offset calibration: shift words by -0.5s and clamp to 1.2s.
	dir3 := t.TempDir()
	dst3 := filepath.Join(dir3, "trimmed.wav")
	err = writeExtras(*tk, dst3, services.ExportedAudio{Offset: 0.5, Seconds: 1.2}, map[string]bool{
		"subtitles": true,
		"json":      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawJSON, err := os.ReadFile(filepath.Join(dir3, "trimmed.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Duration float64     `json:"duration"`
		Words    []core.Word `json:"words"`
	}
	if err := json.Unmarshal(rawJSON, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Words) == 0 || parsed.Words[0].Text != "world." || parsed.Words[0].Start != 0 {
		t.Errorf("offset-shifted words = %+v (want first word 'world.' at 0.0)", parsed.Words)
	}
	if last := parsed.Words[len(parsed.Words)-1]; last.End > 1.201 {
		t.Errorf("expected end clamped to 1.2s, got %.3f", last.End)
	}
}
