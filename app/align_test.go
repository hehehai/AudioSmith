package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/services"
)

func sampleAlignOutput(audio string) services.AlignOutput {
	words := []core.Word{
		{Text: "Hello", Start: 0.0, End: 0.5},
		{Text: "world.", Start: 0.5, End: 1.0},
		{Text: "你", Start: 1.0, End: 1.25},
		{Text: "好", Start: 1.25, End: 1.5},
		{Text: "世界。", Start: 1.5, End: 2.0},
	}
	return services.AlignOutput{
		Audio:    audio,
		Text:     "Hello world. 你好世界。",
		Language: "zh",
		Model:    services.DefaultAlignerRepo,
		Duration: 2.0,
		Words:    words,
		Segments: []core.Segment{
			{Start: 0.0, End: 1.0, Text: "Hello world.", Words: words[:2]},
			{Start: 1.0, End: 2.0, Text: "你好世界。", Words: words[2:]},
		},
	}
}

func alignedTake(t *testing.T, a *app, id string, withWords bool) *core.Take {
	t.Helper()
	render := &core.TakeRender{
		Bits:     16,
		Channels: 1,
		Bytes:    96044,
		Align:    withWords,
		Chunks: []core.TakeChunk{
			{Text: "Hello world.", Start: 0, End: 1},
			{Text: "你好世界。", Start: 1, End: 2},
		},
	}
	if withWords {
		render.Aligner = services.DefaultAlignerRepo
		render.Words = sampleAlignOutput("").Words
	}
	tk := core.Take{
		ID:           id,
		CreatedAt:    time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local),
		Origin:       core.TakeStudio,
		Text:         "Hello world. 你好世界。",
		Model:        kokoro,
		Voice:        "af_heart",
		Language:     "en",
		SampleRate:   24000,
		AudioSeconds: 2.0,
		Render:       render,
	}
	addTake(t, a, tk, 2.0)
	return a.findTake(id)
}

func writeToneWAV(t *testing.T, path string, secs float64) {
	t.Helper()
	n := int(secs * 16000)
	samples := make([]float32, n)
	for i := range samples {
		samples[i] = float32(0.1 * math.Sin(2*math.Pi*440*float64(i)/16000))
	}
	if err := wav.WriteFile(path, dsp.Buffer{Rate: 16000, Channels: 1, Samples: samples}, wav.PCM16, wav.Options{}); err != nil {
		t.Fatal(err)
	}
}

// TestAlignTabSwitchAndEntry checks the shared Transcribe | Time alignment
// header tabs, same-group route transition skipping, More sidebar entry,
// and ⌘K palette entry.
func TestAlignTabSwitchAndEntry(t *testing.T) {
	a, _, tt := newTestApp(t)
	a.navigate("/transcripts")
	tt.Frame()
	if !tt.HasText("Transcribe") || !tt.HasText("Time alignment") {
		t.Fatalf("transcripts header lacks tabs: %q", tt.Texts())
	}
	if !sameRouteTabGroup("/transcripts", "/align") {
		t.Fatal("expected /transcripts and /align to share a route tab group")
	}
	if err := tt.Click("Time alignment"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/align" {
		t.Fatalf("path = %q, want /align", a.router.Path())
	}
	if err := tt.Click("Transcribe"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/transcripts" {
		t.Fatalf("path = %q, want /transcripts", a.router.Path())
	}

	// Sidebar More fold lists Time alignment (collapse first if auto-expanded for /align).
	a.navigate("/home")
	a.moreExpanded = false
	a.bump()
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Time alignment") {
		t.Fatalf("More fold lacks Time alignment: %q", tt.Texts())
	}

	// ⌘K palette includes the quick action and page command.
	a.openPalette()
	a.bump()
	tt.Frame()
	if !tt.HasText("Align audio and text") {
		t.Fatalf("palette quick actions lack Align audio and text: %q", tt.Texts())
	}
	a.paletteQuery = "alignment"
	a.bump()
	tt.Frame()
	if !tt.HasText("Time alignment") {
		t.Fatalf("palette search lacks Time alignment: %q", tt.Texts())
	}
}

// TestAlignTakeFlowAndSaveToTake checks selecting a generated take
// (filtering out music takes), auto-filling its script, submitting an
// align.run job with SaveToTake, and persisting words back to the take.
func TestAlignTakeFlowAndSaveToTake(t *testing.T) {
	a, eng, tt := newTestApp(t)
	musicTk := core.Take{
		ID: "M1", CreatedAt: time.Now(), Origin: core.TakeMusic, Text: "Instrumental beat",
		Model: "ace", SampleRate: 24000, AudioSeconds: 5,
	}
	addTake(t, a, musicTk, 1.0)
	tk := alignedTake(t, a, "T-RAW", false)

	if takes := a.alignTakes(); len(takes) != 1 || takes[0].ID != tk.ID {
		t.Fatalf("alignTakes should filter out music takes: got %d", len(takes))
	}

	a.openAlignForTake(tk)
	tt.Frame()
	if a.router.Path() != "/align" || a.alSource != alignSourceTake || a.alTakeID != tk.ID {
		t.Fatalf("openAlignForTake state: path=%s src=%d id=%s", a.router.Path(), a.alSource, a.alTakeID)
	}
	if a.alText != tk.Text || a.alLang != "en" || a.alResult != nil {
		t.Fatalf("unexpected prefill: text=%q lang=%q res=%v", a.alText, a.alLang, a.alResult)
	}

	if err := tt.Click("Start alignment"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	reqSent := eng.lastOf(t, services.KindAlign)
	var req services.AlignRequest
	if err := json.Unmarshal(reqSent.Params, &req); err != nil {
		t.Fatal(err)
	}
	if req.TakeID != tk.ID || !req.SaveToTake || req.Text != tk.Text || req.Audio != a.takeStore.AudioPath(*tk) {
		t.Fatalf("submitted AlignRequest = %+v", req)
	}
	if a.alignBadge() != "…" {
		t.Errorf("running badge = %q", a.alignBadge())
	}

	// Simulate progress and completion, plus SaveAlignment persistence onto the take.
	eng.progress(reqSent.ID, "aligning", 0.5, 0)
	tt.Frame()
	if a.alignBadge() != "50%" {
		t.Errorf("progress badge = %q", a.alignBadge())
	}
	out := sampleAlignOutput(req.Audio)
	if _, err := a.lib.svc.Takes.(*services.Takes).SaveAlignment(context.Background(), tk.ID, out.Model, out.Words); err != nil {
		t.Fatal(err)
	}
	eng.succeed(reqSent.ID, out)
	tt.Frame()

	if a.alJob != nil || a.alResult == nil || len(a.alResult.Words) != 5 {
		t.Fatalf("after align: job=%v res=%+v", a.alJob, a.alResult)
	}
	updated := a.findTake(tk.ID)
	if updated == nil || !updated.HasWords() || len(updated.Render.Words) != 5 {
		t.Fatalf("take was not updated with words: %+v", updated)
	}
	if !tt.HasText("Alignment preview") || !tt.HasText("Re-align") {
		t.Fatalf("preview UI missing: %q", tt.Texts())
	}

	// Opening an already-aligned take immediately loads its preview.
	a.alResult = nil
	a.openAlignForTake(updated)
	tt.Frame()
	if a.alResult == nil || len(a.alResult.Words) != 5 || !tt.HasText("Alignment preview") {
		t.Fatalf("expected immediate preview for aligned take")
	}
}

// TestAlignImportFileCancelAndMissingModel checks imported audio + text
// file loading, missing aligner model notice & download trigger, and job
// cancellation.
func TestAlignImportFileCancelAndMissingModel(t *testing.T) {
	a, eng, tt := newTestApp(t)
	dir := t.TempDir()
	audioPath := filepath.Join(dir, "clip.wav")
	writeToneWAV(t, audioPath, 2.0)
	txtPath := filepath.Join(dir, "script.txt")
	if err := os.WriteFile(txtPath, []byte("Hello world. 你好世界。"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Mark DefaultAlign as not downloaded so the notice appears.
	alEntry, ok := catalog.Builtin().ByID(catalog.DefaultAlign)
	if !ok {
		t.Fatal("missing catalog.DefaultAlign")
	}
	a.setLocal(alEntry, hub.Local{State: hub.Partial}, nil)

	a.navigate("/align")
	tt.Frame()
	if !tt.HasText("Download model") {
		t.Fatalf("expected missing aligner notice: %q", tt.Texts())
	}

	// Drop audio and text files.
	a.alignDropped([]string{audioPath})
	a.alignDropped([]string{txtPath})
	a.bump()
	tt.Frame()
	if a.alSource != alignSourceFile || a.alFile != audioPath || a.alText != "Hello world. 你好世界。" {
		t.Fatalf("drop state: src=%d file=%q text=%q", a.alSource, a.alFile, a.alText)
	}

	// Clear and restore text.
	if err := tt.Click("Clear"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.alText != "" {
		t.Fatalf("Clear did not empty alText: %q", a.alText)
	}
	a.loadAlignTextFile(txtPath)
	tt.Frame()
	if a.alText != "Hello world. 你好世界。" {
		t.Fatalf("loadAlignTextFile: %q", a.alText)
	}

	// Mark aligner downloaded, submit and cancel, then complete.
	a.setLocal(alEntry, hub.Local{State: hub.Downloaded, Snapshot: t.TempDir()}, nil)
	a.bump()
	tt.Frame()
	if err := tt.Click("Start alignment"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	job1 := eng.lastOf(t, services.KindAlign)
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	eng.cancelled(job1.ID)
	tt.Frame()
	if a.alJob != nil {
		t.Fatal("job remained after cancel")
	}

	// Run again and succeed.
	if err := tt.Click("Start alignment"); err != nil {
		t.Fatal(err)
	}
	job2 := eng.lastOf(t, services.KindAlign)
	eng.succeed(job2.ID, sampleAlignOutput(audioPath))
	tt.Frame()
	if a.alResult == nil || a.alAudioPath != audioPath {
		t.Fatalf("imported align result: res=%v audio=%q", a.alResult, a.alAudioPath)
	}
}

// TestAlignPlaybackHighlightAndSeek checks activeWordIndex, clicking a word
// to seek/play in Follow along view, and switching to Timeline view.
func TestAlignPlaybackHighlightAndSeek(t *testing.T) {
	a, _, tt := newTestApp(t)
	tk := alignedTake(t, a, "T-PLAY", true)
	a.openAlignForTake(tk)
	tt.Frame()

	words := a.alResult.Words
	if got := activeWordIndex(words, -1); got != -1 {
		t.Errorf("pos -1 -> %d", got)
	}
	if got := activeWordIndex(words, 0.2); got != 0 {
		t.Errorf("pos 0.2 -> %d, want 0", got)
	}
	if got := activeWordIndex(words, 0.7); got != 1 {
		t.Errorf("pos 0.7 -> %d, want 1", got)
	}
	if got := activeWordIndex(words, 1.3); got != 3 {
		t.Errorf("pos 1.3 -> %d, want 3", got)
	}

	// Click word "world." (Start = 0.5s out of 2.0s -> 0.25 progress).
	if err := tt.Click("world."); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Current() != a.alignPlayID() {
		t.Fatalf("player current = %q, want %q", a.pl.Current(), a.alignPlayID())
	}
	pos := a.alignPosition()
	if pos < 0.35 || pos > 0.75 {
		t.Errorf("seeked position = %.3f, want ~0.50", pos)
	}
	a.pl.Stop()

	// Switch to Timeline view and click the second segment (Start = 1.0s).
	if err := tt.Click("Timeline"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("00:00.00 – 00:01.00") || !tt.HasText("00:01.00 – 00:02.00") {
		t.Fatalf("timeline ranges missing: %q", tt.Texts())
	}
	if err := tt.Click("00:01.00 – 00:02.00 你好世界。"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pos = a.alignPosition()
	if pos < 0.85 || pos > 1.25 {
		t.Errorf("timeline seek position = %.3f, want ~1.00", pos)
	}
	a.pl.Stop()
}

// TestAlignExportAllFormatsAndCopy checks exporting all 6 alignment formats
// to disk and copying to the clipboard.
func TestAlignExportAllFormatsAndCopy(t *testing.T) {
	a, _, tt := newTestApp(t)
	tk := alignedTake(t, a, "T-EXP", true)
	a.openAlignForTake(tk)
	tt.Frame()

	dir := t.TempDir()
	alignExportDir = dir
	t.Cleanup(func() { alignExportDir = "" })

	checks := []struct {
		format  string
		ext     string
		snippet string
	}{
		{services.AlignFormatJSON, "json", `"words"`},
		{services.AlignFormatSRT, "srt", "00:00:00,000 --> "},
		{services.AlignFormatVTT, "vtt", "WEBVTT"},
		{services.AlignFormatASS, "ass", "[Script Info]"},
		{services.AlignFormatLRC, "lrc", "[00:00.00]"},
		{services.AlignFormatMD, "md", "Hello world."},
	}
	for _, tc := range checks {
		a.setAlignExportFormat(tc.format)
		a.bump()
		tt.Frame()
		if err := tt.Click("Export file"); err != nil {
			t.Fatalf("export %s click: %v", tc.format, err)
		}
		dst := filepath.Join(dir, a.alignExportFileName(tc.format))
		data, err := os.ReadFile(dst)
		if err != nil {
			t.Fatalf("read exported %s: %v", dst, err)
		}
		if !strings.Contains(string(data), tc.snippet) {
			t.Errorf("%s content lacks %q:\n%s", tc.format, tc.snippet, data)
		}
	}

	// Copy to clipboard.
	a.setAlignExportFormat(services.AlignFormatLRC)
	a.bump()
	tt.Frame()
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	if copied := tt.Clipboard(); !strings.Contains(copied, "[00:00.00]") || !strings.Contains(copied, "你好世界。") {
		t.Errorf("clipboard = %q", copied)
	}
}

// TestStudioAlignWordsAndHandoffs checks Studio's Word-level timestamps
// switch, draft persistence, render recipe, NoticeAlignSkipped notice, and
// Time preview / Align timestamps entry buttons.
func TestStudioAlignWordsAndHandoffs(t *testing.T) {
	a, eng, tt := newTestApp(t)
	a.navigate("/studio")
	a.setAdvancedOpen("studio", true)
	a.bump()
	tt.Frame()
	if !tt.HasText("Word-level timestamps") {
		t.Fatalf("Studio Advanced lacks Word-level timestamps: %q", tt.Texts())
	}

	// Turn on alignWords and verify draft, studioChanges, recipe, and submitted RenderParams.
	a.alignWords = true
	a.text = "Hello world."
	a.bump()
	tt.Frame()
	if !slices.Contains(a.studioChanges(), "Word-level timestamps") {
		t.Errorf("studioChanges = %v", a.studioChanges())
	}
	draft := a.toDraft()
	if !draft.AlignWords {
		t.Fatal("draft.AlignWords not set")
	}
	restored := newStudioState(a.prefs)
	restored.applyDraft(draft)
	if !restored.alignWords {
		t.Fatal("applyDraft lost AlignWords")
	}

	r := a.recipe(time.Now())
	if r.Render == nil || !r.Render.Align {
		t.Fatalf("recipe Render.Align not set: %+v", r.Render)
	}

	a.generate()
	req := eng.lastOf(t, "synthesize")
	var rp services.RenderParams
	if err := json.Unmarshal(req.Params, &rp); err != nil {
		t.Fatal(err)
	}
	if rp.Take.Render == nil || !rp.Take.Render.Align || rp.Aligner == "" {
		t.Fatalf("RenderParams align missing: %+v", rp)
	}

	// restoreRecommended resets alignWords to false; reuse restores it.
	a.restoreRecommended()
	if a.alignWords {
		t.Fatal("restoreRecommended did not reset alignWords")
	}
	tkAligned := alignedTake(t, a, "T-STUDIO-AL", true)
	a.reuse(tkAligned)
	if !a.alignWords {
		t.Fatal("reuse did not restore alignWords")
	}

	// NoticeAlignSkipped warning renders cleanly in Studio output panel.
	tkWarn := alignedTake(t, a, "T-STUDIO-WARN", false)
	tkWarn.Render.Warnings = []core.TakeNotice{{
		Code:     services.NoticeAlignSkipped,
		Severity: "warning",
		Params:   map[string]string{"reason": "not downloaded"},
	}}
	a.lastClipID = tkWarn.ID
	a.navigate("/studio")
	tt.Frame()
	if !tt.HasText("Word-level timestamps were not generated; the audio was saved normally.") {
		t.Fatalf("missing NoticeAlignSkipped message: %q", tt.Texts())
	}
	if !tt.HasText("Align timestamps") {
		t.Fatalf("unaligned take should show Align timestamps: %q", tt.Texts())
	}
	if err := tt.Click("Align timestamps"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/align" || a.alTakeID != tkWarn.ID {
		t.Fatalf("Align timestamps click: path=%s id=%s", a.router.Path(), a.alTakeID)
	}

	// Aligned take shows Time preview and jumps straight into preview.
	a.lastClipID = tkAligned.ID
	a.navigate("/studio")
	tt.Frame()
	if !tt.HasText("Time preview") {
		t.Fatalf("aligned take should show Time preview: %q", tt.Texts())
	}
	if err := tt.Click("Time preview"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/align" || a.alResult == nil || len(a.alResult.Words) != 5 {
		t.Fatalf("Time preview click: path=%s res=%v", a.router.Path(), a.alResult)
	}
}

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
