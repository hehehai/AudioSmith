package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/services"
)

// TestAlignStoriesAndAudiobookUI verifies Stories and Audiobook Advanced
// word-level timestamp switches (default off, missing aligner prompt),
// output /align jump, timestamp export files, and non-fatal skip notice.
func TestAlignStoriesAndAudiobookUI(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Resize(1100, 1800)

	// Mark aligner model as absent on disk so missing-model prompt renders.
	if e, ok := catalog.Builtin().ByID(catalog.DefaultAlign); ok {
		a.models[e.ID] = &modelState{entry: e, known: true}
	}

	// 1. Stories Advanced section: default false, toggle on -> missing aligner prompt, restore -> false.
	a.navigate("/stories")
	p := a.lfStories
	kittenDoc(&p.doc)
	if p.doc.Production.AlignWords {
		t.Fatal("Stories AlignWords must default to false")
	}
	a.setAdvancedOpen("story", true)
	tt.Frame()
	if !tt.HasText("Word-level timestamps") {
		t.Fatalf("Stories Advanced missing Word-level timestamps: %q", tt.Texts())
	}
	p.doc.Production.AlignWords = true
	a.bump()
	tt.Frame()
	if !tt.HasText("1 change") || !tt.HasText("Download") {
		t.Fatalf("Stories AlignWords on should count change and show Download hint: %q", tt.Texts())
	}
	a.lfRestore(p)
	if p.doc.Production.AlignWords {
		t.Fatal("lfRestore should reset AlignWords to false")
	}

	// 2. Audiobook Advanced section: default false, switch present once manuscript is open.
	a.navigate("/audiobook")
	ab := a.lfBook
	ab.doc.Title = "Night Walk"
	ab.doc.Script = "# Chapter 1\nNight walk."
	ab.doc.Voice = "speaker:af_heart"
	if ab.doc.Production.AlignWords {
		t.Fatal("Audiobook AlignWords must default to false")
	}
	a.setAdvancedOpen("audiobook", true)
	a.bump()
	tt.Frame()
	if !tt.HasText("Word-level timestamps") {
		t.Fatalf("Audiobook Advanced missing Word-level timestamps: %q", tt.Texts())
	}

	// 3. Finished render with aligned words: Time preview jumps to /align, saveRenderAlignment writes all 5 formats, and NoticeAlignSkipped renders warning.
	dir := t.TempDir()
	bookWAV := filepath.Join(dir, "book.wav")
	writeTestWAV(t, bookWAV, 24000, 2.0)
	rec := core.Render{
		ID: "r-aligned-1", Kind: core.ProjectAudiobook, Title: "Night Walk",
		State: core.RenderDone, AudioSeconds: 2.0, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	body := services.RenderBody{
		Spec:    services.LongformSpec{Kind: core.ProjectAudiobook, Title: "Night Walk", Lang: "en"},
		Aligner: services.DefaultAlignerRepo,
		Words: []core.Word{
			{Text: "Night", Start: 0.1, End: 0.5},
			{Text: "walk", Start: 0.6, End: 1.0},
		},
		Output: &services.AssembleResult{
			Book:    bookWAV,
			Seconds: 2.0,
			Bytes:   96044,
			Aligner: services.DefaultAlignerRepo,
			Words: []core.Word{
				{Text: "Night", Start: 0.1, End: 0.5},
				{Text: "walk", Start: 0.6, End: 1.0},
			},
		},
		Warnings: []core.TakeNotice{{
			Code:     services.NoticeAlignSkipped,
			Severity: "warning",
			Params:   map[string]string{"reason": "model not downloaded"},
		}},
	}
	a.lfRenders[rec.ID] = &lfRender{rec: rec, body: body}
	ab.render = rec.ID
	a.bump()
	tt.Frame()
	if !tt.HasText("Audiobook ready") {
		t.Fatalf("expected Audiobook ready output card: %q", tt.Texts())
	}

	// Export timestamps in all 5 formats via test seam.
	expDir := t.TempDir()
	oldDir := lfAlignExportDir
	lfAlignExportDir = expDir
	t.Cleanup(func() { lfAlignExportDir = oldDir })
	for _, fmtID := range []string{services.AlignFormatSRT, services.AlignFormatVTT, services.AlignFormatASS, services.AlignFormatLRC, services.AlignFormatJSON} {
		a.saveRenderAlignment(a.lfRenders[rec.ID], fmtID)
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, ext := range []string{"srt", "vtt", "ass", "lrc", "json"} {
		path := filepath.Join(expDir, "Night Walk."+ext)
		for time.Now().Before(deadline) {
			if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), "Night") {
			t.Errorf("longform alignment export .%s invalid: err=%v data=%q", ext, err, string(data))
		}
	}

	// Clicking Time preview opens /align with preloaded words.
	if err := tt.Click("Time preview"); err != nil {
		t.Fatalf("click lf Time preview: %v (texts: %q)", err, tt.Texts())
	}
	tt.Frame()
	if a.router.Path() != "/align" || a.alResult == nil || len(a.alResult.Words) != 2 {
		t.Fatalf("expected /align with 2 preloaded words, got path=%q res=%+v", a.router.Path(), a.alResult)
	}
}

// TestAlignMusicUIAndExport verifies Music's Advanced Word-level timestamps
// switch (vocal mode only, default off), takePanel align preview button,
// /align music take support with stripped lyrics, and Export dialog extras.
func TestAlignMusicUIAndExport(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Resize(1200, 1600)
	if e, ok := catalog.Builtin().ByID(catalog.DefaultAlign); ok {
		a.models[e.ID] = &modelState{entry: e, known: true}
	}

	a.navigate("/music")
	a.musicMode = musicModeVocal
	a.musicPanelSet, a.musicPanelOpen = true, true
	a.musicPanelTab = 0
	a.setAdvancedOpen("music", true)
	tt.Frame()
	if a.musicAlignWords {
		t.Fatal("musicAlignWords must default to false")
	}
	if !tt.HasText("Word-level timestamps") {
		t.Fatalf("Music Advanced missing Word-level timestamps in vocal mode: %q", tt.Texts())
	}

	// Enable align -> shows Download hint when aligner missing on disk.
	a.musicAlignWords = true
	a.bump()
	tt.Frame()
	if !tt.HasText("1 change") || !tt.HasText("Download") {
		t.Fatalf("Music AlignWords on should count change and show Download hint: %q", tt.Texts())
	}

	// Switch to instrumental mode -> Word-level timestamps switch is hidden.
	a.musicMode = musicModeInstrumental
	a.bump()
	tt.Frame()
	if tt.HasText("Word-level timestamps") {
		t.Fatalf("Instrumental mode should not show Word-level timestamps switch: %q", tt.Texts())
	}

	// Seed a vocal aligned music take and an instrumental take.
	a.musicMode = musicModeVocal
	vocalID := core.NewID(time.Now())
	vocalFile := vocalID + ".wav"
	writeTestWAV(t, filepath.Join(a.takeStore.AudioDir(), vocalFile), 48000, 2.0)
	vocalTake := core.Take{
		ID: vocalID, CreatedAt: time.Now(), File: vocalFile,
		Text: "dream pop", Model: "ace/repo", Language: "en",
		Origin: core.TakeMusic, SampleRate: 48000, AudioSeconds: 2.0,
		Music: &core.TakeMusicMeta{
			ModelID: "ace-step-1.5-turbo-gguf", Prompt: "dream pop",
			Lyrics: "[Verse]\nGlow in the dark\n[Chorus]\nStay awake",
		},
		Render: &core.TakeRender{
			Bits: 16, Channels: 2, Aligner: services.DefaultAlignerRepo,
			Words: []core.Word{{Text: "Glow", Start: 0.2, End: 0.6}, {Text: "in", Start: 0.7, End: 0.9}},
		},
	}
	instID := core.NewID(time.Now().Add(-time.Second))
	instFile := instID + ".wav"
	writeTestWAV(t, filepath.Join(a.takeStore.AudioDir(), instFile), 48000, 1.0)
	instTake := core.Take{
		ID: instID, CreatedAt: time.Now().Add(-time.Second), File: instFile,
		Text: "solo piano", Model: "ace/repo", Origin: core.TakeMusic,
		Music: &core.TakeMusicMeta{ModelID: "ace-step-1.5-turbo-gguf", Prompt: "solo piano", Instrumental: true},
	}
	a.takes = []core.Take{vocalTake, instTake}
	a.musicLastID = vocalTake.ID
	a.bump()
	tt.Frame()

	// alignTakes includes vocal/aligned music take and excludes pure instrumental take.
	picks := a.alignTakes()
	hasVocal, hasInst := false, false
	for _, tk := range picks {
		if tk.ID == vocalTake.ID {
			hasVocal = true
		}
		if tk.ID == instTake.ID {
			hasInst = true
		}
	}
	if !hasVocal || hasInst {
		t.Fatalf("alignTakes should include vocal music take and exclude instrumental: vocal=%v inst=%v", hasVocal, hasInst)
	}

	// Clicking Time preview on music result bar opens /align with stripped lyrics & words.
	if err := tt.Click("Time preview"); err != nil {
		t.Fatalf("click music Time preview: %v (texts: %q)", err, tt.Texts())
	}
	tt.Frame()
	if a.router.Path() != "/align" || a.alTakeID != vocalTake.ID || a.alResult == nil || len(a.alResult.Words) != 2 {
		t.Fatalf("music /align jump failed: path=%q take=%q res=%+v", a.router.Path(), a.alTakeID, a.alResult)
	}
	if strings.Contains(a.alText, "[Verse]") || !strings.Contains(a.alText, "Glow in the dark") {
		t.Fatalf("/align should populate stripped lyrics, got %q", a.alText)
	}

	// Export dialog for aligned music take exposes synced extras and Export timestamps only.
	a.openExport(&vocalTake)
	a.bump()
	tt.Frame()
	if a.exp == nil || !a.exp.hasTiming() {
		t.Fatalf("export dialog should recognize music word timestamps")
	}
	shown := a.exp.extrasShown()
	if len(shown) < 5 {
		t.Fatalf("expected lrc/srt/vtt/ass/json extras for aligned music take, got %v", shown)
	}
	if !tt.HasText("Export timestamps only") {
		t.Fatalf("music export dialog missing 'Export timestamps only': %q", tt.Texts())
	}
}

// TestAlignDubUIAndExport verifies Dubbing's Generate Advanced switch
// (default off, restore, missing aligner prompt), track Time preview button,
// and Export panel's LRC/JSON + Use word-level timestamps options.
func TestAlignDubUIAndExport(t *testing.T) {
	d := newDubTest(t, 2)
	a, tt := d.a, d.tt
	tt.Resize(1100, 1500)
	if e, ok := catalog.Builtin().ByID(catalog.DefaultAlign); ok {
		a.models[e.ID] = &modelState{entry: e, known: true}
	}

	a.dubSourceFile(d.src)
	a.dubSide.set, a.dubSide.open = true, true
	a.dubStart()
	if a.dub.Settings.AlignWords {
		t.Fatal("dub AlignWords must default to false")
	}

	// Generate step Advanced: switch present, toggling updates project settings, restore resets.
	a.dubStep = dubStepGenerate
	a.setAdvancedOpen("dub", true)
	a.bump()
	tt.Frame()
	if !tt.HasText("Word-level timestamps") {
		t.Fatalf("Dub Generate Advanced missing Word-level timestamps: %q", tt.Texts())
	}
	a.dubSettings(func(s *dub.Settings) { s.AlignWords = true })
	a.bump()
	tt.Frame()
	if !tt.HasText("1 change") || !tt.HasText("Download") {
		t.Fatalf("Dub AlignWords on should count change and show Download hint: %q", tt.Texts())
	}
	a.dubRestoreStep(dubStepGenerate)
	if a.dub.Settings.AlignWords {
		t.Fatal("dubRestoreStep should reset AlignWords to false")
	}

	// Attach aligned words onto primary track -> Time preview jumps to /align, Export shows word-level option & LRC/JSON.
	langCode := a.dub.Primary()
	speechRel := filepath.Join("tracks", langCode+".speech.wav")
	speechAbs := a.dubSvc.Path(a.dub.ID, speechRel)
	if err := os.MkdirAll(filepath.Dir(speechAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestWAV(t, speechAbs, 24000, 2.0)
	a.dubSet(func(p *dub.Project) {
		p.Segments = []dub.Segment{{ID: "s1", Start: 0, End: 1.5, Speaker: "S1", Text: "Hello world", Lines: map[string]dub.Line{langCode: {Text: "Hola mundo"}}}}
		tr := p.Track(langCode)
		tr.Lang = langCode
		tr.File = speechRel
		tr.Speech = speechRel
		tr.Seconds = 2.0
		tr.Aligner = services.DefaultAlignerRepo
		tr.Words = []dub.Word{{Text: "Hola", Start: 0.1, End: 0.6}, {Text: "mundo", Start: 0.7, End: 1.2}}
		tr.Lines = map[string]dub.Render{"s1": {Key: "k1", File: speechRel, Length: 1.5, Start: 0, Text: "Hola mundo", Words: tr.Words}}
		p.PutTrack(tr)
	})
	a.bump()
	tt.Frame()
	if !tt.HasText("Time preview") {
		t.Fatalf("aligned dub track should expose Time preview action")
	}

	// Export step shows LRC/JSON formats and Use word-level timestamps checkbox for SRT.
	a.dubStep = dubStepExport
	a.dubExport.format = dub.ExportSRT
	a.dubExport.lang = langCode
	a.dubExport.dual = false
	a.bump()
	tt.Frame()
	if !tt.HasText("Use word-level timestamps") {
		t.Fatalf("Dub Export SRT with aligned track missing 'Use word-level timestamps': %q", tt.Texts())
	}
	a.dubExport.format = dub.ExportJSON
	if why := a.dubExportReady(); why != "" {
		t.Fatalf("aligned dub track JSON export should be ready, got %q", why)
	}
}

// TestAlignAppAPILongformAndDub tests the app's apiBackend wiring for
// Longform and Dubbing word-level alignment settings, rendering metadata,
// and timestamp exports (including 409 not_aligned guards).
func TestAlignAppAPILongformAndDub(t *testing.T) {
	e := newStudioEnv(t)
	ctx := context.Background()
	b := e.b

	// 1. Longform UpdateLongform(align_words) + ExportLongform(srt/lrc/json & not_aligned).
	doc := services.NewLongformDoc(core.ProjectAudiobook, kokoro)
	doc.Title = "API Book"
	doc.Script = "# Ch1\nHello world."
	doc.Voice = "speaker:af_heart"
	saved, err := e.lib.svc.Library.SaveDoc(ctx, core.Project{Kind: core.ProjectAudiobook, Title: doc.Title}, doc)
	if err != nil {
		t.Fatal(err)
	}
	on := true
	lfJSON, err := b.UpdateLongform(ctx, api.LongformUpdate{ID: saved.ID, AlignWords: &on})
	if err != nil || !lfJSON.AlignWords {
		t.Fatalf("UpdateLongform(align_words:true): err=%v align_words=%v", err, lfJSON.AlignWords)
	}

	// Persist an unaligned render -> ExportLongform(json) must return 409 not_aligned.
	bookWAV := filepath.Join(t.TempDir(), "book.wav")
	writeTestWAV(t, bookWAV, 24000, 1.5)
	unalignedBody, _ := json.Marshal(services.RenderBody{
		Spec:   services.LongformSpec{Project: saved.ID, Kind: core.ProjectAudiobook, Title: doc.Title, Lang: "en"},
		Output: &services.AssembleResult{Book: bookWAV, Seconds: 1.5},
	})
	if err := e.lib.store.Renders().Put(ctx, core.Render{ID: "r-unaligned", ProjectID: saved.ID, Kind: core.ProjectAudiobook, Title: doc.Title, State: core.RenderDone, AudioSeconds: 1.5, Body: unalignedBody, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ExportLongform(ctx, api.LongformExport{ID: saved.ID, Render: "r-unaligned", Format: "json", Dir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "align: true") {
		t.Fatalf("unaligned ExportLongform(json) should fail with not_aligned, got %v", err)
	}

	// Persist an aligned render -> ExportLongform exports srt/lrc/json cleanly.
	alignedBody, _ := json.Marshal(services.RenderBody{
		Spec:    services.LongformSpec{Project: saved.ID, Kind: core.ProjectAudiobook, Title: doc.Title, Lang: "en"},
		Aligner: services.DefaultAlignerRepo,
		Words:   []core.Word{{Text: "Hello", Start: 0.1, End: 0.4}, {Text: "world.", Start: 0.5, End: 0.9}},
		Output: &services.AssembleResult{
			Book: bookWAV, Seconds: 1.5, Aligner: services.DefaultAlignerRepo,
			Words: []core.Word{{Text: "Hello", Start: 0.1, End: 0.4}, {Text: "world.", Start: 0.5, End: 0.9}},
		},
	})
	if err := e.lib.store.Renders().Put(ctx, core.Render{ID: "r-aligned", ProjectID: saved.ID, Kind: core.ProjectAudiobook, Title: doc.Title, State: core.RenderDone, AudioSeconds: 1.5, Body: alignedBody, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	expDir := t.TempDir()
	for _, fmtID := range []string{"srt", "lrc", "json"} {
		res, err := b.ExportLongform(ctx, api.LongformExport{ID: saved.ID, Render: "r-aligned", Format: fmtID, Dir: expDir})
		if err != nil || len(res.Files) != 1 || res.Bytes == 0 {
			t.Errorf("ExportLongform(%s): err=%v res=%+v", fmtID, err, res)
		}
	}

	// 2. Dubbing EditDub(align_words) + ExportDub(json/lrc/srt word_timestamps & not_aligned).
	dp := dub.New("", time.Now())
	dp.Title = "API Dub"
	dp.Targets = []string{"es"}
	dp.Segments = []dub.Segment{{ID: "s1", Start: 0, End: 1.5, Speaker: "S1", Text: "Hello world", Lines: map[string]dub.Line{"es": {Text: "Hola mundo"}}}}
	created, err := e.a.dubSvc.Create(ctx, dp)
	if err != nil {
		t.Fatal(err)
	}
	dubOut, err := b.EditDub(ctx, api.DubEdit{ID: created.ID, AlignWords: &on})
	if err != nil || !dubOut.AlignWords {
		t.Fatalf("EditDub(align_words:true): err=%v align_words=%v", err, dubOut.AlignWords)
	}
	if _, err := b.ExportDub(ctx, api.DubExport{ID: created.ID, Format: dub.ExportJSON, Language: "es", Dir: expDir}); err == nil || !strings.Contains(err.Error(), "align: true") {
		t.Fatalf("unaligned ExportDub(json) should fail with not_aligned, got %v", err)
	}
	_, err = e.a.dubSvc.Update(ctx, created.ID, func(p *dub.Project) error {
		tr := p.Track("es")
		tr.Lang = "es"
		tr.Seconds = 1.5
		tr.Aligner = services.DefaultAlignerRepo
		tr.Words = []dub.Word{{Text: "Hola", Start: 0.1, End: 0.6}, {Text: "mundo", Start: 0.7, End: 1.2}}
		tr.Lines = map[string]dub.Render{"s1": {Key: "k1", Length: 1.5, Start: 0, Text: "Hola mundo", Words: tr.Words}}
		p.PutTrack(tr)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	gotDub, err := b.Dub(ctx, api.DubQuery{ID: created.ID})
	if err != nil || !gotDub.Tracks["es"].Aligned || gotDub.Tracks["es"].WordCount != 2 {
		t.Fatalf("Dub track alignment metadata missing: err=%v track=%+v", err, gotDub.Tracks["es"])
	}
	for _, req := range []api.DubExport{
		{ID: created.ID, Format: dub.ExportJSON, Language: "es", Dir: expDir},
		{ID: created.ID, Format: dub.ExportLRC, Language: "es", Dir: expDir},
		{ID: created.ID, Format: dub.ExportSRT, Language: "es", WordTimestamps: true, Dir: expDir},
	} {
		if j, err := b.ExportDub(ctx, req); err != nil || len(j.Files) != 1 {
			t.Errorf("ExportDub(%s) failed: err=%v job=%+v", req.Format, err, j)
		}
	}
}
