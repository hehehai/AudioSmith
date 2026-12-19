package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/audio"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/store"
)

// TestPtrRefCountCleanupAndResync verifies P1-1:
//   - Mounting forms/story lines adds entries to a.ptrs.
//   - Unmounting lines or switching pages drops ref-counted entries and textSels.
//   - Concurrent bindings on the same pointer only delete when the last holder unmounts.
//   - Calling usePtr/sliderPtr/readPtr outside a UI scope never panics.
//   - Remounting after cleanup preserves full two-way sync.
func TestPtrRefCountCleanupAndResync(t *testing.T) {
	// Outside any UI scope (no current window/owner): must never panic.
	plain := &app{}
	plain.initUI()
	sVal := "hello"
	fVal := 1.25
	sigS := usePtr(plain, &sVal)
	sigF := sliderPtr(plain, &fVal)
	sigR := readPtr(plain, &sVal)
	if sigS != sigR || sigF.Peek() != 1.25 {
		t.Fatalf("outside-UI ptr signals mismatch: %v %v %v", sigS, sigR, sigF.Peek())
	}

	// Concurrent holders inside one Tester tree: ref-count must stay alive until
	// the last holder unmounts.
	host := &app{}
	host.initUI()
	shared := "alpha"
	showA := ui.NewSignal(true)
	showB := ui.NewSignal(true)
	ttShared := ui.NewTester(func() {
		ui.Show(showA.Get, func() {
			ui.TextInput(usePtr(host, &shared)).Key("a")
		})
		ui.Show(showB.Get, func() {
			_ = readPtr(host, &shared)
			ui.Text("b")
		})
	}, 400, 200)
	ttShared.Frame()
	if b, ok := host.ptrs[&shared]; !ok || b.refs != 2 {
		t.Fatalf("concurrent refs = %d (ok=%v), want 2", b.refs, ok)
	}
	showB.Set(false)
	ttShared.Frame()
	if b, ok := host.ptrs[&shared]; !ok || b.refs != 1 {
		t.Fatalf("after first unmount refs = %d (ok=%v), want 1", b.refs, ok)
	}
	showA.Set(false)
	ttShared.Frame()
	if _, ok := host.ptrs[&shared]; ok {
		t.Fatalf("entry leaked in host.ptrs after last holder unmounted")
	}

	// Full app Stories lifecycle: mount lines -> navigate away -> return & edit.
	a, _, tt := newTestApp(t)
	a.navigate("/stories")
	p := a.lfStories
	p.opened, p.listing = true, false
	p.doc.Lines = []services.StoryLine{
		{ID: "L1", Text: "First line"},
		{ID: "L2", Text: "Second line"},
		{ID: "L3", Text: "Third line"},
	}
	a.bump()
	frames(tt)

	l1Ptr, l2Ptr, l3Ptr := &p.doc.Lines[0].Text, &p.doc.Lines[1].Text, &p.doc.Lines[2].Text
	if _, ok := a.ptrs[l1Ptr]; !ok {
		t.Fatalf("expected L1 pointer to be registered while Stories mounted")
	}
	storiesPtrCount := len(a.ptrs)

	// Deleting a line removes its pointer binding and (on next bump) its caret cache.
	a.textSels[l3Ptr] = savedTextSel{start: 1, end: 1, textLen: len(*l3Ptr)}
	p.doc.Lines = p.doc.Lines[:2]
	a.bump()
	frames(tt)
	if _, ok := a.ptrs[l3Ptr]; ok {
		t.Errorf("removed story line L3 still pinned in a.ptrs")
	}
	a.bump()
	frames(tt)
	if _, ok := a.textSels[l3Ptr]; ok {
		t.Errorf("removed story line L3 still pinned in a.textSels")
	}

	// Navigating away unmounts all Stories line bindings.
	a.navigate("/studio")
	frames(tt)
	for name, ptr := range map[string]*string{"L1": l1Ptr, "L2": l2Ptr} {
		if _, ok := a.ptrs[ptr]; ok {
			t.Errorf("story pointer %s remained in a.ptrs after leaving /stories", name)
		}
	}
	if len(a.ptrs) >= storiesPtrCount {
		t.Errorf("len(a.ptrs) did not drop on navigation: before=%d after=%d", storiesPtrCount, len(a.ptrs))
	}

	// Returning to /stories re-binds and keeps two-way sync intact.
	a.navigate("/stories")
	frames(tt)
	if _, ok := a.ptrs[l1Ptr]; !ok {
		t.Fatalf("L1 pointer was not re-bound after returning to /stories")
	}
	p.doc.Lines[0].Text = "Updated from model"
	a.bump()
	frames(tt)
	b, ok := a.ptrs[l1Ptr]
	if !ok {
		t.Fatalf("L1 pointer missing after bump")
	}
	if got := b.sig.(*ui.Signal[string]).Peek(); got != "Updated from model" {
		t.Errorf("model->signal sync after remount = %q, want %q", got, "Updated from model")
	}
	b.sig.(*ui.Signal[string]).Set("Edited by widget")
	frames(tt)
	if p.doc.Lines[0].Text != "Edited by widget" {
		t.Errorf("signal->model sync after remount = %q, want %q", p.doc.Lines[0].Text, "Edited by widget")
	}
}

// TestDubProgressOnlyAndProgressMessageLive verifies P1-2:
//   - Running DubChanged updates with unchanged structure stay live (no full rev bump).
//   - Phase completion/failure still bumps a.rev.
//   - High-frequency Progress.Message changes on music/download/workflow jobs stay live.
func TestDubProgressOnlyAndProgressMessageLive(t *testing.T) {
	// 1. progressOnly keeps high-frequency Progress.Message changes live for all jobs.
	musicRun := jobs.Job{
		ID:       "m1",
		Owner:    "music:1",
		State:    jobs.StateRunning,
		Progress: jobs.Progress{Stage: "rendering", Fraction: 0.45, Message: "DiT step 1/8"},
	}
	musicNext := musicRun
	musicNext.Progress.Fraction = 0.50
	musicNext.Progress.Message = "DiT step 2/8"
	if !progressOnly(musicRun, musicNext) {
		t.Errorf("music Progress.Message step change should stay progressOnly")
	}
	musicStage := musicNext
	musicStage.Progress.Stage = "decoding"
	if progressOnly(musicNext, musicStage) {
		t.Errorf("stage change must not be progressOnly")
	}

	// 2. dubProgressOnly & dubChanged live path.
	a, _, tt := newTestApp(t)
	p := dub.New("D1", time.Now())
	p.Title = "Demo"
	p.Source = dub.Source{Kind: dub.SourceFile, Path: "/tmp/demo.mp4", Duration: 60}
	p.ChooseTargets([]string{"zh"})
	p.Segments = []dub.Segment{
		{ID: "s1", Start: 0, End: 2, Text: "Hello", Lines: map[string]dub.Line{}},
		{ID: "s2", Start: 2, End: 4, Text: "World", Lines: map[string]dub.Line{}},
	}
	p.SetStage(dub.StageTranscribe, "", dub.StageState{Status: dub.StatusDone})
	p.SetStage(dub.StageTranslate, "zh", dub.StageState{Status: dub.StatusRunning})

	a.dubShow(p.Clone(), nil)
	a.dubPutRecord(p)
	a.navigate("/dub/D1")
	frames(tt)

	revBefore := a.rev.Peek()
	liveBefore := a.live.Peek()

	// Simulated per-line translation progress while staying in PhaseTranslating.
	p2 := p.Clone()
	p2.Segments[0].Lines["zh"] = dub.Line{Text: "你好"}
	p2.UpdatedAt = time.Now().Add(time.Second)
	a.post(func() { a.dubChanged(services.DubChanged{ID: "D1", Project: p2}) })
	frames(tt)
	if a.rev.Peek() != revBefore {
		t.Errorf("in-flight DubChanged bumped a.rev from %d to %d", revBefore, a.rev.Peek())
	}
	if a.live.Peek() <= liveBefore {
		t.Errorf("in-flight DubChanged did not advance a.live (%d -> %d)", liveBefore, a.live.Peek())
	}

	// Phase transition (Translating -> Translated) must trigger a full bump.
	p3 := p2.Clone()
	p3.Segments[1].Lines["zh"] = dub.Line{Text: "世界"}
	p3.SetStage(dub.StageTranslate, "zh", dub.StageState{Status: dub.StatusDone})
	a.post(func() { a.dubChanged(services.DubChanged{ID: "D1", Project: p3}) })
	frames(tt)
	if a.rev.Peek() == revBefore {
		t.Errorf("phase transition DubChanged did not bump a.rev")
	}
}

// TestPreviewAndBoundedCachesRelease verifies P2-5:
//   - coverCache is bounded to coverCacheMax (32) with LRU eviction and scales oversized images.
//   - a.peaks is bounded to peaksCacheMax (256) with LRU eviction.
//   - a.preview is retained while awaited or streaming, and released on playback end or switch.
//   - Secondary maps (dubCovers, lfAuditions, checkOpen) are cleaned on delete/finish.
func TestPreviewAndBoundedCachesRelease(t *testing.T) {
	// 1. coverCache LRU bound + oversized cover scaling.
	big := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	for y := 0; y < 900; y += 50 {
		for x := 0; x < 1200; x += 50 {
			big.Set(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, big); err != nil {
		t.Fatal(err)
	}
	bmp := decodeCoverBitmap(pngBuf.Bytes())
	if bmp == nil {
		t.Fatalf("decodeCoverBitmap returned nil")
	}
	if w, h := bmp.Size(); w > coverMaxSide || h > coverMaxSide || w <= 0 || h <= 0 {
		t.Errorf("scaled cover size = %dx%d, want <= %d", w, h, coverMaxSide)
	}

	cache := newLRUCache[string, *ui.Bitmap](coverCacheMax)
	for i := range coverCacheMax {
		cache.put(fmt.Sprintf("c%02d", i), bmp)
	}
	// Touch c00 so it becomes MRU; c01 should be evicted next.
	if _, ok := cache.get("c00"); !ok {
		t.Fatal("c00 missing before touch")
	}
	cache.put("c_extra", bmp)
	if cache.order.Len() != coverCacheMax {
		t.Errorf("coverCache len = %d, want %d", cache.order.Len(), coverCacheMax)
	}
	if _, ok := cache.get("c00"); !ok {
		t.Errorf("recently touched c00 was evicted")
	}
	if _, ok := cache.get("c01"); ok {
		t.Errorf("least-recently-used c01 was not evicted")
	}

	// 2. a.peaks bounded LRU (256).
	a, _, tt := newTestApp(t)
	for i := range peaksCacheMax {
		a.putPeaks(fmt.Sprintf("T%03d", i), []float32{float32(i)})
	}
	if _, ok := a.getPeaks("T000"); !ok {
		t.Fatal("T000 missing before touch")
	}
	for i := peaksCacheMax; i < peaksCacheMax+40; i++ {
		a.putPeaks(fmt.Sprintf("T%03d", i), []float32{float32(i)})
	}
	if len(a.peaks) != peaksCacheMax {
		t.Errorf("len(a.peaks) = %d, want %d", len(a.peaks), peaksCacheMax)
	}
	if _, ok := a.peaks["T000"]; !ok {
		t.Errorf("recently accessed T000 was evicted from a.peaks")
	}
	if _, ok := a.peaks["T001"]; ok {
		t.Errorf("stale T001 was not evicted from a.peaks")
	}

	// 3. a.preview timely release without premature eviction.
	a.awaitTake = "P1"
	a.previewChunk("P1", proto.ChunkParams{Encoding: "pcm16le", SampleRate: 24000, Channels: 1, Data: pcm16(4800), Final: false})
	if a.preview == nil {
		t.Fatal("preview not created")
	}
	// Still awaiting take: releasePreview must keep it.
	a.releasePreview()
	if a.preview == nil {
		t.Fatal("releasePreview dropped preview while still awaited")
	}
	// Start streaming playback, then finish awaiting: still streaming -> must keep.
	a.playPreview()
	a.awaitTake = ""
	a.preview.Finish()
	a.releasePreview()
	if a.preview == nil {
		t.Fatal("releasePreview dropped preview while actively streaming")
	}
	// Stopping and triggering playback end (or switching to another take) releases it.
	a.pl.Stop()
	a.onPlaybackEnd()
	if a.preview != nil || a.previewID != "" {
		t.Errorf("preview not released after playback ended: %v %q", a.preview, a.previewID)
	}

	// Also verify switching to a file take releases a non-streaming finished preview.
	tk := core.Take{ID: "T-FILE", CreatedAt: time.Now(), Text: "hi", Model: kokoro, Voice: "af_heart", SampleRate: 24000, AudioSeconds: 0.2}
	addTake(t, a, tk, 0.2)
	a.preview = audio.NewStream(24000, 1, 0)
	a.previewID = "OLD"
	a.play(&tk)
	if a.preview != nil || a.previewID != "" {
		t.Errorf("preview not released when switching to file playback")
	}
	a.pl.Stop()

	// 4. Secondary maps cleaned on delete / finish.
	a.dubCovers["D-DEL"] = "/tmp/cover.jpg"
	a.dubChanged(services.DubChanged{ID: "D-DEL", Deleted: true})
	if _, ok := a.dubCovers["D-DEL"]; ok {
		t.Errorf("a.dubCovers entry leaked after dub deletion")
	}

	a.lfAuditions["R-AU"] = lfAudition{kind: core.ProjectStory, what: "line:1"}
	a.renderEnded(&lfRender{rec: core.Render{ID: "R-AU", Audition: true, State: core.RenderDone}})
	if _, ok := a.lfAuditions["R-AU"]; ok {
		t.Errorf("a.lfAuditions entry leaked after audition finished")
	}

	a.checkOpen["T-FILE"] = true
	a.checking["T-FILE"] = true
	a.takeDeleted("T-FILE")
	if a.checkOpen["T-FILE"] || a.checking["T-FILE"] {
		t.Errorf("a.checkOpen / a.checking leaked after takeDeleted")
	}
	frames(tt)
}

// TestStoriesPrecomputeAlignFanoutAndAssetsCache verifies P2-6:
//   - storySpokenNumbers and storyCastOptions precompute accurately.
//   - alignFollowView block state matches exact word states and stays equal within a word.
//   - alignTimelineView paginates large segment lists with "Show more".
//   - assets() caches otherAssets/merged rows and invalidates on source updates; historyModels deduplicates.
func TestStoriesPrecomputeAlignFanoutAndAssetsCache(t *testing.T) {
	// 1. Stories precomputation.
	lines := []services.StoryLine{
		{ID: "c1", Chapter: true, Text: "Ch 1"},
		{ID: "l1", Text: "One"},
		{ID: "l2", Text: "Two"},
		{ID: "c2", Chapter: true, Text: "Ch 2"},
		{ID: "l3", Text: "Three"},
	}
	gotNums := storySpokenNumbers(lines)
	wantNums := []int{0, 1, 2, 0, 3}
	if !slices.Equal(gotNums, wantNums) {
		t.Fatalf("storySpokenNumbers = %v, want %v", gotNums, wantNums)
	}
	labels, ids := storyCastOptions([]services.CastMember{{ID: "a", Name: "Alice"}, {ID: "b", Name: "  "}})
	if len(labels) != 3 || labels[0] != i18n.T("Narrator") || labels[1] != "Alice" || labels[2] != i18n.T("Character") || !slices.Equal(ids, []string{"", "a", "b"}) {
		t.Fatalf("storyCastOptions = %q / %q", labels, ids)
	}

	// 2. Align block state equivalence and zero intra-word fan-out.
	words := make([]core.Word, 64)
	for i := range words {
		words[i] = core.Word{Text: fmt.Sprintf("w%d", i), Start: float64(i) * 0.5, End: float64(i)*0.5 + 0.45}
	}
	b0 := words[:alignFollowBlockSize]
	b1 := words[alignFollowBlockSize:]
	b0Min, b0Max := alignWordsBounds(b0)
	b1Min, b1Max := alignWordsBounds(b1)
	// Scrubbing inside word 5 (2.50..2.95s): both positions yield identical block states
	// for block 0 and constant unread state for block 1.
	posA, posB := 2.60, 2.75
	actA, actB := activeWordIndex(words, posA), activeWordIndex(words, posB)
	s0A := evalAlignBlockState(b0, 0, posA, actA, b0Min, b0Max)
	s0B := evalAlignBlockState(b0, 0, posB, actB, b0Min, b0Max)
	if s0A != s0B {
		t.Errorf("intra-word scrub changed block state: %+v vs %+v", s0A, s0B)
	}
	if s0A.wordState(4) != 2 || s0A.wordState(5) != 1 || s0A.wordState(6) != 0 {
		t.Errorf("word states at pos %.2f: [4]=%d [5]=%d [6]=%d", posA, s0A.wordState(4), s0A.wordState(5), s0A.wordState(6))
	}
	s1A := evalAlignBlockState(b1, alignFollowBlockSize, posA, actA, b1Min, b1Max)
	s1B := evalAlignBlockState(b1, alignFollowBlockSize, posB, actB, b1Min, b1Max)
	if s1A != s1B || s1A.phase != 0 {
		t.Errorf("inactive block changed on scrub: %+v vs %+v", s1A, s1B)
	}

	// 3. alignTimelineView pagination (> alignTimelinePage segments).
	prevPage := alignTimelinePage
	alignTimelinePage = 6
	t.Cleanup(func() { alignTimelinePage = prevPage })
	a, _, tt := newTestApp(t)
	tt.Resize(1100, 1200)
	segs := make([]core.Segment, 12)
	for i := range segs {
		segs[i] = core.Segment{Start: float64(i), End: float64(i) + 0.8, Text: fmt.Sprintf("SegMarker-%04d", i)}
	}
	a.alResult = &services.AlignOutput{Segments: segs, Text: "many"}
	a.alResultKey = "many"
	a.alViewMode = alignViewTimeline
	a.alWordLimit = alignTimelinePage
	a.navigate("/align")
	frames(tt)
	if !tt.HasText("SegMarker-0000") {
		t.Fatalf("first timeline segment not rendered")
	}
	if tt.HasText("SegMarker-0010") {
		t.Errorf("timeline rendered beyond pagination limit %d", alignTimelinePage)
	}
	if !tt.HasText(i18n.T("Show more")) {
		t.Fatalf("Show more button missing for paginated timeline")
	}
	if err := tt.Click(i18n.T("Show more")); err != nil {
		t.Fatalf("click Show more: %v", err)
	}
	frames(tt)
	if !tt.HasText("SegMarker-0010") {
		t.Errorf("segment after Show more still missing")
	}

	// 4. Assets cache reuse + invalidation + historyModels O(N) dedup.
	a.takes = []core.Take{
		{ID: "T1", CreatedAt: time.Now(), Text: "hello", Model: kokoro},
		{ID: "T2", CreatedAt: time.Now().Add(-time.Second), Text: "world", Model: kokoro},
	}
	a.history.exLoaded = true
	first := a.assets()
	second := a.assets()
	if len(first) != 2 || len(second) != 2 || &first[0] != &second[0] {
		t.Errorf("assets() did not reuse cached slice when inputs were unchanged")
	}
	a.dubList = append(a.dubList, store.DubRecord{ID: "D-NEW", Source: "/tmp/movie.mp4", CreatedAt: time.Now().Add(time.Minute)})
	third := a.assets()
	if len(third) != 3 {
		t.Errorf("assets() did not invalidate cache after dubList changed: len=%d", len(third))
	}
	models := a.historyModels()
	if len(models) != 1 || models[0] != modelName(kokoro) {
		t.Errorf("historyModels() = %v, want [%q]", models, modelName(kokoro))
	}
}

// TestDubMirrorStreamingParity verifies P2-7: dubMirrorWAV streams each
// segment via wav.Open + ReadFrames and matches full-buffer Project.Mirror.
func TestDubMirrorStreamingParity(t *testing.T) {
	const rate = 16000
	// 5 stereo speech-like segments for one speaker: 4 normal lines and 1 loud/high-pitch line.
	type segSpec struct {
		f0     float64
		db     float64
		period float64
	}
	specs := []segSpec{
		{150, -24, 0.25},
		{152, -24, 0.25},
		{148, -23, 0.25},
		{151, -24, 0.25},
		{290, -6, 0.16}, // louder, higher pitch, faster
	}
	var parts []dsp.Buffer
	var segs []dub.Segment
	tCur := 0.0
	for i, sp := range specs {
		sil := dsptest.Silence(rate, 1, 0.2)
		parts = append(parts, sil)
		tCur += sil.Seconds()
		s := dsptest.Syllables(rate, 7, sp.f0, 0.12, sp.period, 0, sp.db)
		dsptest.Add(s, dsptest.Noise(rate, 1, -75, s.Seconds(), uint64(i+1)), 0)
		parts = append(parts, s)
		segs = append(segs, dub.Segment{
			ID:      fmt.Sprintf("s%d", i+1),
			Start:   tCur,
			End:     tCur + s.Seconds(),
			Speaker: "S1",
		})
		tCur += s.Seconds()
	}
	mono := dsptest.Concat(parts...)
	stereo := dsp.New(rate, 2, mono.Frames())
	for i, v := range mono.Samples {
		stereo.Samples[2*i] = v
		stereo.Samples[2*i+1] = v * 0.9
	}
	path := filepath.Join(t.TempDir(), "stereo.wav")
	if err := wav.WriteFile(path, stereo, wav.PCM16, wav.Options{}); err != nil {
		t.Fatal(err)
	}

	makeProj := func() *dub.Project {
		p := dub.New("M1", time.Now())
		p.Segments = append([]dub.Segment(nil), segs...)
		return p
	}

	fullBuf, err := readWAVMono(path)
	if err != nil {
		t.Fatal(err)
	}
	qFull := makeProj()
	want := qFull.Mirror(fullBuf)

	qStream := makeProj()
	got, err := dubMirrorWAV(qStream, path)
	if err != nil {
		t.Fatalf("dubMirrorWAV: %v", err)
	}
	if got.Measured != want.Measured || got.Measured < dub.MirrorMinLines {
		t.Fatalf("Measured = %d, want %d (>= %d)", got.Measured, want.Measured, dub.MirrorMinLines)
	}
	if len(got.Applied) != len(want.Applied) || len(got.Applied) == 0 {
		t.Fatalf("Applied = %v, want %v", got.Applied, want.Applied)
	}
	for id, wdir := range want.Applied {
		if got.Applied[id] != wdir {
			t.Errorf("segment %s direction = %q, want %q", id, got.Applied[id], wdir)
		}
	}
}

// TestIntegrationsStatusStreamingLargeJSONAndNoStat verifies P3-2:
//   - Large (>2 MiB) ~/.claude.json files with mcpServers near the end are detected via streaming JSON decoding.
//   - Non-regular paths (directories) and malformed JSON return false safely.
//   - WorkBuddy resolved skill directory is cached in agentDiskStatus/agentConnStatus
//     so UI rendering performs zero os.Stat calls.
func TestIntegrationsStatusStreamingLargeJSONAndNoStat(t *testing.T) {
	dir := t.TempDir()

	// 1. >2.5 MiB JSON file where "mcpServers" appears past the old 2 MiB LimitReader cap.
	largePath := filepath.Join(dir, "claude.json")
	var sb strings.Builder
	sb.WriteString(`{"projects":[`)
	chunk := `{"path":"/tmp/project","history":"` + strings.Repeat("a", 4096) + `"}`
	for i := range 650 { // ~2.7 MiB before mcpServers
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(chunk)
	}
	sb.WriteString(`],"mcpServers":{"other":{"url":"http://127.0.0.1:9"},"AudioSmith":{"url":"http://127.0.0.1:3901/mcp"}}}`)
	if sb.Len() <= integConfigMaxBytes {
		t.Fatalf("test fixture too small: %d bytes", sb.Len())
	}
	if err := os.WriteFile(largePath, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasJSONMCPServer(largePath) {
		t.Errorf("hasJSONMCPServer returned false on >2 MiB valid JSON containing audiosmith")
	}

	// 2. Non-regular path (directory) rejected by readSmallFile and hasJSONMCPServer.
	if _, ok := readSmallFile(dir); ok {
		t.Errorf("readSmallFile accepted a directory")
	}
	if hasJSONMCPServer(dir) {
		t.Errorf("hasJSONMCPServer accepted a directory")
	}

	// 3. Malformed JSON rejected safely.
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte(`{"mcpServers":{"audiosmith":`), 0o644); err != nil {
		t.Fatal(err)
	}
	if hasJSONMCPServer(badPath) {
		t.Errorf("hasJSONMCPServer accepted truncated JSON")
	}

	// 4. WorkBuddy fallback skillDir cached in background probe and served without os.Stat.
	home := useTestIntegHome(t)
	writeTestFile(t, filepath.Join(home, ".workbuddy", ".mcp.json"), `{"mcpServers":{"audiosmith":{"url":"http://127.0.0.1:3901/mcp"}}}`)
	disk := scanAgentDiskStatus(home)
	if got := disk["workbuddy"].skillDir; got != "~/.workbuddy/skills/audiosmith" {
		t.Fatalf("disk[workbuddy].skillDir = %q, want ~/.workbuddy/skills/audiosmith", got)
	}

	a, _, tt := newTestApp(t)
	a.refreshIntegStatus(true)
	frames(tt)
	if got := a.cachedSkillDir("workbuddy"); got != "~/.workbuddy/skills/audiosmith" {
		t.Fatalf("cachedSkillDir(workbuddy) = %q, want ~/.workbuddy/skills/audiosmith", got)
	}
	// Remove ~/.workbuddy from disk: cachedSkillDir must still serve the cached value
	// without hitting os.Stat on the UI thread.
	if err := os.RemoveAll(filepath.Join(home, ".workbuddy")); err != nil {
		t.Fatal(err)
	}
	if got := a.cachedSkillDir("workbuddy"); got != "~/.workbuddy/skills/audiosmith" {
		t.Errorf("cachedSkillDir unexpectedly re-probed disk: got %q", got)
	}
	a.navigate("/developers/workbuddy")
	frames(tt)
}
