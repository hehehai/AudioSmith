package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
)

type studioStub struct {
	*fakeBackend
	Studio
	lastLFExport  LongformExport
	lastDubEdit   DubEdit
	lastDubExport DubExport
}

func (s *studioStub) ExportLongform(_ context.Context, req LongformExport) (ExportJSON, error) {
	s.lastLFExport = req
	return ExportJSON{Format: req.Format}, nil
}

func (s *studioStub) EditDub(_ context.Context, req DubEdit) (DubJSON, error) {
	s.lastDubEdit = req
	return DubJSON{ID: req.ID}, nil
}

func (s *studioStub) ExportDub(_ context.Context, req DubExport) (JobJSON, error) {
	s.lastDubExport = req
	return JobJSON{ID: "job-dub-exp"}, nil
}

func TestV1MusicAlignAndLANPathIsolation(t *testing.T) {
	fb := newFake(t)
	mf := &musicFake{
		fakeBackend: fb,
		res: MusicResult{
			TakeID:       "01JTESTMUSICALIGN",
			Model:        "ace-step-1.5-turbo-gguf",
			File:         "/Users/secret/AudioSmith/01JTESTMUSICALIGN.wav",
			AudioURL:     "/api/takes/01JTESTMUSICALIGN/audio",
			Duration:     12.0,
			GenSeconds:   1.5,
			SampleRate:   48000,
			Aligned:      true,
			WordCount:    2,
			Words:        []core.Word{{Text: "Hello", Start: 0.2, End: 0.6}, {Text: "world", Start: 0.7, End: 1.1}},
			Subtitle:     "[00:00.20]Hello world\n",
			SubtitleFile: "/Users/secret/AudioSmith/01JTESTMUSICALIGN.lrc",
		},
	}
	srv := New(Options{Backend: mf, Sched: fb.sched, Bus: fb.bus, Version: "test"})

	// 1. Default align is false when omitted.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/audio/music",
		bytes.NewBufferString(`{"prompt":"acoustic folk","lyrics":"[Verse]\nHello world"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if mf.gotReq.Align || mf.gotReq.SubtitleFormat != "" {
		t.Fatalf("default align should be false: %+v", mf.gotReq)
	}

	// 2. Invalid subtitle_format -> 400.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/audio/music",
		bytes.NewBufferString(`{"prompt":"acoustic folk","subtitle_format":"docx"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid subtitle_format: status %d: %s", rec.Code, rec.Body.String())
	}

	// 3. subtitle_format implies align: true and returns timestamps.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/audio/music",
		bytes.NewBufferString(`{"prompt":"acoustic folk","lyrics":"[Verse]\nHello world","subtitle_format":"lrc"}`))
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if !mf.gotReq.Align || mf.gotReq.SubtitleFormat != "lrc" {
		t.Fatalf("expected align=true, subtitle_format=lrc, got %+v", mf.gotReq)
	}
	var out MusicResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Aligned || out.WordCount != 2 || !strings.Contains(out.Subtitle, "Hello world") {
		t.Fatalf("unexpected music align result: %+v", out)
	}

	// 4. LAN PIN caller gets inline words/subtitle, never host File or SubtitleFile.
	srv.SetKey("as-test-admin-key")
	share, err := srv.StartLAN(0)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.StopLAN()
	lan := httptest.NewServer(srv.LANHandler(share.Port))
	defer lan.Close()

	var lanOut MusicResult
	resp := do(t, lan, http.MethodPost, "/v1/audio/music",
		map[string]any{"prompt": "acoustic folk", "lyrics": "Hello world", "align": true, "subtitle_format": "lrc"},
		&lanOut, HeaderPIN, share.PIN)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("LAN POST /v1/audio/music status %d: %+v", resp.StatusCode, lanOut)
	}
	if lanOut.File != "" || lanOut.SubtitleFile != "" {
		t.Fatalf("LAN PIN caller leaked host path: file=%q subtitle_file=%q", lanOut.File, lanOut.SubtitleFile)
	}
	if !lanOut.Aligned || lanOut.WordCount != 2 || lanOut.Subtitle == "" {
		t.Fatalf("LAN PIN caller should receive inline alignment data: %+v", lanOut)
	}
}

func TestStudioLongformAndDubAlignValidation(t *testing.T) {
	fb := newFake(t)
	st := &studioStub{fakeBackend: fb}
	srv := New(Options{Backend: st, Sched: fb.sched, Bus: fb.bus, Version: "test"})
	outDir := t.TempDir()

	// Longform export accepts srt, vtt, ass, lrc, json.
	for _, fmtID := range []string{"srt", "vtt", "ass", "lrc", "json"} {
		if _, err := srv.ExportLongform(context.Background(), LongformExport{ID: "p1", Format: fmtID, Dir: outDir}); err != nil {
			t.Errorf("ExportLongform(%s) rejected valid format: %v", fmtID, err)
		}
	}
	if _, err := srv.ExportLongform(context.Background(), LongformExport{ID: "p1", Format: "bogus", Dir: outDir}); err == nil {
		t.Error("ExportLongform(bogus) should fail validation")
	}

	// Dub edit accepts align_words alone.
	on := true
	if _, err := srv.EditDub(context.Background(), DubEdit{ID: "d1", AlignWords: &on}); err != nil {
		t.Errorf("EditDub(align_words) should be accepted: %v", err)
	}
	if st.lastDubEdit.AlignWords == nil || !*st.lastDubEdit.AlignWords {
		t.Fatalf("EditDub did not forward AlignWords: %+v", st.lastDubEdit)
	}

	// Dub export accepts lrc, json, and word_timestamps on srt/vtt/ass.
	for _, tc := range []DubExport{
		{ID: "d1", Format: "lrc", Dir: outDir},
		{ID: "d1", Format: "json", Dir: outDir},
		{ID: "d1", Format: "srt", WordTimestamps: true, Dir: outDir},
		{ID: "d1", Format: "vtt", WordTimestamps: true, Dir: outDir},
		{ID: "d1", Format: "ass", WordTimestamps: true, Dir: outDir},
	} {
		if _, err := srv.ExportDub(context.Background(), tc); err != nil {
			t.Errorf("ExportDub(%+v) failed validation: %v", tc, err)
		}
	}
}
