package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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

// TestAlignHeaderAndEntry checks that /transcripts and /align both use a
// clean standard page header (no redundant center switcher), while the
// sidebar More fold and ⌘K palette navigate cleanly to /align.
func TestAlignHeaderAndEntry(t *testing.T) {
	a, _, tt := newTestApp(t)
	if sameRouteTabGroup("/transcripts", "/align") {
		t.Fatal("expected /transcripts and /align not to share a header tab group")
	}

	a.navigate("/transcripts")
	tt.Frame()
	if _, ok := tt.Find("Speech and alignment"); ok {
		t.Fatalf("transcripts header should not render Speech and alignment tabs")
	}

	a.navigate("/align")
	tt.Frame()
	if _, ok := tt.Find("Speech and alignment"); ok {
		t.Fatalf("align header should not render Speech and alignment tabs")
	}
	if !tt.HasText("Time alignment") || !tt.HasText("Audio") || !tt.HasText("Import audio") {
		t.Fatalf("align page missing expected controls: %q", tt.Texts())
	}

	// Sidebar More fold lists Time alignment and navigates to /align.
	a.navigate("/home")
	a.moreExpanded = false
	a.bump()
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Time alignment"); err != nil {
		t.Fatalf("More fold lacks Time alignment: %v", err)
	}
	tt.Frame()
	if a.router.Path() != "/align" {
		t.Fatalf("path = %q, want /align", a.router.Path())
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

// TestAlignAudioSelectorAndFileClear checks the single-row Audio control:
// no redundant source toggle or floating Aligned badge, clean switching to an
// imported file with Change audio + Remove, and clean fallback on clear.
func TestAlignAudioSelectorAndFileClear(t *testing.T) {
	a, _, tt := newTestApp(t)
	dir := t.TempDir()
	audioPath := filepath.Join(dir, "sample.wav")
	writeToneWAV(t, audioPath, 2.0)

	// Empty takes state shows placeholder + Import audio button.
	a.navigate("/align")
	tt.Frame()
	if tt.HasText("Audio source") || tt.HasText("Generated takes") {
		t.Fatalf("unexpected legacy source switcher texts: %q", tt.Texts())
	}
	if !tt.HasText("No generated takes yet — import an audio file or drop one here") || !tt.HasText("Import audio") {
		t.Fatalf("missing empty-take placeholder or Import audio: %q", tt.Texts())
	}

	// Importing a file switches to file mode (filename + Remove + Change audio).
	a.alText = "Keep my script."
	a.selectAlignFile(audioPath)
	a.bump()
	tt.Frame()
	if !tt.HasText("sample.wav") || !tt.HasText("Change audio") {
		t.Fatalf("imported file UI missing: %q", tt.Texts())
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatalf("click Remove: %v", err)
	}
	tt.Frame()
	if a.alSource != alignSourceTake || a.alFile != "" || a.alAudioPath != "" {
		t.Fatalf("after clear: src=%d file=%q audio=%q", a.alSource, a.alFile, a.alAudioPath)
	}
	if a.alText != "Keep my script." {
		t.Fatalf("clearing imported file with no take should keep transcript: %q", a.alText)
	}
	if !tt.HasText("Import audio") || tt.HasText("Change audio") {
		t.Fatalf("UI did not return to take selector mode: %q", tt.Texts())
	}

	// With an aligned take selected, summary renders without a floating Aligned chip,
	// and importing then clearing a file restores the previously selected take.
	tk := alignedTake(t, a, "T-SEL", true)
	a.openAlignForTake(tk)
	tt.Frame()
	if !tt.HasText("Hello world. 你好世界。 · 0:02") {
		t.Fatalf("expected take summary with dot separator: %q", tt.Texts())
	}
	if tt.HasText("Aligned") {
		t.Fatalf("input area should not show floating Aligned chip: %q", tt.Texts())
	}
	a.selectAlignFile(audioPath)
	a.bump()
	tt.Frame()
	if !tt.HasText("sample.wav") || !tt.HasText("Change audio") {
		t.Fatalf("expected file mode after import: %q", tt.Texts())
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatalf("click Remove to restore take: %v", err)
	}
	tt.Frame()
	if a.alSource != alignSourceTake || a.alTakeID != tk.ID || a.alResult == nil {
		t.Fatalf("clearing file should restore selected take: src=%d id=%q res=%v", a.alSource, a.alTakeID, a.alResult)
	}
}

// TestAlignWaveformClickDragAndPeaks checks real waveform peak loading (shared
// take cache and bounded imported-file cache), click-to-seek, and drag-to-scrub
// updating position, time display, and live word highlight.
func TestAlignWaveformClickDragAndPeaks(t *testing.T) {
	a, eng, tt := newTestApp(t)
	tk := alignedTake(t, a, "T-WAVE", true)
	a.openAlignForTake(tk)
	tt.Frame()
	tt.Frame()

	// Take preview shares a.peaks[tk.ID].
	if len(a.peaks[tk.ID]) != peakCount {
		t.Fatalf("take peaks len = %d, want %d", len(a.peaks[tk.ID]), peakCount)
	}
	rect, ok := tt.Find("Waveform")
	if !ok {
		t.Fatal("Waveform control not found in preview transport")
	}
	if rect.W < 100 || rect.H < 38 || rect.H > 48 {
		t.Fatalf("unexpected waveform rect: %+v", rect)
	}

	// Click at 25% of 2.0s -> ~0.50s ("world.").
	pt := func(frac float32) ui.Point {
		return ui.Point{X: rect.X + rect.W*frac, Y: rect.Y + rect.H/2}
	}
	tt.ClickAt(pt(0.25))
	tt.Frame()
	if a.pl.Current() != a.alignPlayID() {
		t.Fatalf("click did not start align playback: current=%q", a.pl.Current())
	}
	if pos := a.alignPosition(); pos < 0.35 || pos > 0.70 {
		t.Fatalf("click seek pos = %.3f, want ~0.50", pos)
	}

	// Drag from 20% to 70% (1.40s -> active word "好") and release at 80% (1.60s).
	tt.Press(pt(0.20), 0)
	tt.Frame()
	if !a.alScrubbing {
		t.Fatal("expected alScrubbing=true after PointerPress")
	}
	tt.MoveTo(pt(0.70))
	tt.Frame()
	if !a.alScrubbing {
		t.Fatal("expected alScrubbing=true during PointerMove")
	}
	pos := a.alignPosition()
	if pos < 1.30 || pos > 1.50 {
		t.Fatalf("dragged pos = %.3f, want ~1.40", pos)
	}
	if got := activeWordIndex(a.alResult.Words, pos); got != 3 {
		t.Fatalf("dragged active word = %d, want 3 (好)", got)
	}
	if !tt.HasText("0:01 / 0:02") {
		t.Fatalf("transport clock did not reflect dragged time: %q", tt.Texts())
	}
	tt.Release(pt(0.80))
	tt.Frame()
	if a.alScrubbing {
		t.Fatal("expected alScrubbing=false after PointerRelease")
	}
	if pos := a.alignPosition(); pos < 1.45 || pos > 1.85 {
		t.Fatalf("released pos = %.3f, want ~1.60", pos)
	}
	a.pl.Stop()

	// Imported local WAV loads peaks into bounded a.alPeaks cache.
	dir := t.TempDir()
	wavPath := filepath.Join(dir, "imported.wav")
	writeToneWAV(t, wavPath, 2.0)
	a.selectAlignFile(wavPath)
	a.alText = "Hello world. 你好世界。"
	a.bump()
	tt.Frame()
	if err := tt.Click("Start alignment"); err != nil {
		t.Fatal(err)
	}
	job := eng.lastOf(t, services.KindAlign)
	eng.succeed(job.ID, sampleAlignOutput(wavPath))
	tt.Frame()
	tt.Frame()
	if len(a.alPeaks[wavPath]) != peakCount {
		t.Fatalf("imported alPeaks len = %d, want %d", len(a.alPeaks[wavPath]), peakCount)
	}

	// Verify bounded eviction at alignPeakCacheMax.
	for i := range alignPeakCacheMax + 4 {
		a.storeAlignPeaks(fmt.Sprintf("/tmp/fake-%d.wav", i), []float32{0.5})
	}
	if len(a.alPeaks) > alignPeakCacheMax {
		t.Fatalf("alPeaks exceeded cap: %d > %d", len(a.alPeaks), alignPeakCacheMax)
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
	if _, ok := tt.Find("Align timestamps"); !ok {
		t.Fatalf("unaligned take should show Align timestamps icon button: %q", tt.Texts())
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
	if _, ok := tt.Find("Time preview"); !ok {
		t.Fatalf("aligned take should show Time preview icon button: %q", tt.Texts())
	}
	if err := tt.Click("Time preview"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() != "/align" || a.alResult == nil || len(a.alResult.Words) != 5 {
		t.Fatalf("Time preview click: path=%s res=%v", a.router.Path(), a.alResult)
	}
}

// TestAlignPauseButtonStableAcrossTicks checks that pressing the Pause
// button and holding across multiple 100ms playback refresh ticks never
// unmounts the button or drops the click on release.
func TestAlignPauseButtonStableAcrossTicks(t *testing.T) {
	a, _, tt := newTestApp(t)
	t.Cleanup(a.pl.Stop)
	tk := alignedTake(t, a, "T-PAUSE-TICK", true)
	a.openAlignForTake(tk)
	tt.Frame()

	id := a.alignPlayID()
	if err := tt.Click("Play"); err != nil {
		t.Fatalf("click Play: %v", err)
	}
	tt.Frame()
	if !a.pl.Playing(id) {
		t.Fatal("expected playback to be running after clicking Play")
	}

	pauseRect, ok := tt.Find("Pause")
	if !ok {
		t.Fatalf("Pause button not found after starting playback: %q", tt.Texts())
	}
	center := ui.Point{X: pauseRect.X + pauseRect.W/2, Y: pauseRect.Y + pauseRect.H/2}
	tt.Press(center, 0)
	tt.Frame()

	// Simulate several 100ms playback ticks while pointer is held down.
	for i := range 5 {
		a.bumpAlignPos()
		tt.Frame()
		midRect, ok := tt.Find("Pause")
		if !ok {
			t.Fatalf("tick %d: Pause button disappeared while pressed", i)
		}
		if midRect != pauseRect {
			t.Fatalf("tick %d: Pause button shifted from %+v to %+v", i, pauseRect, midRect)
		}
	}

	tt.Release(center)
	tt.Frame()
	if a.pl.Playing(id) {
		t.Fatal("expected playback to pause after releasing Pause button across 100ms ticks")
	}
	playRect, ok := tt.Find("Play")
	if !ok {
		t.Fatalf("Play button not found after pausing: %q", tt.Texts())
	}
	if playRect != pauseRect {
		t.Fatalf("play/pause button geometry changed: pause=%+v play=%+v", pauseRect, playRect)
	}
}

// TestAlignWordHighlightZeroShift checks that stepping the active word
// highlight across every word in Follow along view produces zero horizontal
// or vertical layout shift for every word button.
func TestAlignWordHighlightZeroShift(t *testing.T) {
	a, _, tt := newTestApp(t)
	t.Cleanup(a.pl.Stop)
	tk := alignedTake(t, a, "T-ZERO-SHIFT", true)
	a.openAlignForTake(tk)
	tt.Frame()

	words := a.alResult.Words
	dur := a.alignDuration()
	if len(words) < 5 || dur <= 0 {
		t.Fatalf("unexpected align fixture: words=%d dur=%.2f", len(words), dur)
	}

	baseline := make([]ui.Rect, len(words))
	for i, w := range words {
		r, ok := tt.Find(w.Text)
		if !ok {
			t.Fatalf("baseline: word %q not found", w.Text)
		}
		baseline[i] = r
	}

	// Step highlight through words 0, 1, 2, 3, 4 deterministically.
	a.alScrubbing = true
	for active := range words {
		mid := (words[active].Start + words[active].End) / 2
		a.alScrubFrac = float32(mid / dur)
		a.bumpAlignPos()
		tt.Frame()
		if got := activeWordIndex(words, a.alignPosition()); got != active {
			t.Fatalf("step %d: activeWordIndex = %d, want %d (pos=%.3f)", active, got, active, a.alignPosition())
		}
		for i, w := range words {
			got, ok := tt.Find(w.Text)
			if !ok {
				t.Fatalf("step %d: word %q missing", active, w.Text)
			}
			if got != baseline[i] {
				t.Errorf("step %d word %q shifted: got %+v, want %+v (dx=%.2f dy=%.2f dw=%.2f dh=%.2f)",
					active, w.Text, got, baseline[i],
					got.X-baseline[i].X, got.Y-baseline[i].Y, got.W-baseline[i].W, got.H-baseline[i].H)
			}
		}
	}
	a.alScrubbing = false
}
