package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type musicFake struct {
	*fakeBackend
	models     []MusicModelJSON
	gotReq     MusicRequest
	res        MusicResult
	err        error
	styles     []MusicStyleJSON
	gotStyleQ  MusicStyleQuery
	polishRes  MusicPolishResult
	gotPolish  MusicPolishRequest
	writingRes MusicWritingResult
	gotWriting MusicWritingRequest
}

func (m *musicFake) GenerateMusic(_ context.Context, req MusicRequest) (MusicResult, error) {
	m.gotReq = req
	return m.res, m.err
}

func (m *musicFake) MusicModels(_ context.Context) ([]MusicModelJSON, error) {
	return m.models, nil
}

func (m *musicFake) MusicStyles(_ context.Context, q MusicStyleQuery) ([]MusicStyleJSON, error) {
	m.gotStyleQ = q
	return m.styles, nil
}

func (m *musicFake) PolishMusic(_ context.Context, req MusicPolishRequest) (MusicPolishResult, error) {
	m.gotPolish = req
	return m.polishRes, nil
}

func (m *musicFake) AssistMusicWriting(_ context.Context, req MusicWritingRequest) (MusicWritingResult, error) {
	m.gotWriting = req
	return m.writingRes, nil
}

func TestV1MusicEndpoints(t *testing.T) {
	fb := newFake(t)
	mf := &musicFake{
		fakeBackend: fb,
		models: []MusicModelJSON{
			{ID: "ace-step-1.5-turbo-gguf", Label: "ACE-Step 1.5 Turbo (GGUF)", Downloaded: true, Ready: true, Recommended: true},
			{ID: "ace-music-v1-flash-local", Label: "ACE-Music V1 Flash (Local)", External: true, AttributionText: "ACE Music", AttributionURL: "https://acemusic.ai"},
		},
		res: MusicResult{
			TakeID:     "01JTESTMUSIC",
			Model:      "ace-step-1.5-turbo-gguf",
			File:       "/tmp/01JTESTMUSIC.wav",
			AudioURL:   "/api/takes/01JTESTMUSIC/audio",
			Duration:   30.5,
			GenSeconds: 4.2,
			SampleRate: 48000,
			BPM:        108,
			Key:        "C major",
			Credit:     "ACE Music (https://acemusic.ai)",
		},
	}
	srv := New(Options{Backend: mf, Sched: fb.sched, Bus: fb.bus, Version: "test"})

	// GET /v1/music/models
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/v1/music/models", nil)
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/music/models status %d: %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Object string           `json:"object"`
		Data   []MusicModelJSON `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Data) != 2 {
		t.Fatalf("models = %+v, err=%v", list, err)
	}

	// POST /v1/audio/music missing prompt -> 400
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/audio/music", bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "application/json")
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty prompt status %d, want 400", rec.Code)
	}

	// POST /v1/audio/music happy path
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/audio/music",
		bytes.NewBufferString(`{"prompt":"Warm indie folk","instrumental":true,"bpm":108,"duration":30}`))
	req.Header.Set("Content-Type", "application/json")
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/audio/music status %d: %s", rec.Code, rec.Body.String())
	}
	var out MusicResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.TakeID != "01JTESTMUSIC" || out.AudioURL != "/api/takes/01JTESTMUSIC/audio" || out.Credit != "ACE Music (https://acemusic.ai)" {
		t.Fatalf("unexpected response: %+v", out)
	}
	if mf.gotReq.Prompt != "Warm indie folk" || !mf.gotReq.Instrumental || mf.gotReq.BPM != 108 {
		t.Fatalf("backend received %+v", mf.gotReq)
	}
}

func TestMusicToolsValidationAndDispatch(t *testing.T) {
	fb := newFake(t)
	mf := &musicFake{
		fakeBackend: fb,
		styles:      []MusicStyleJSON{{ID: "lofi", Name: "Lo-fi guitar BGM", Instrumental: true, BPM: 82}},
		polishRes:   MusicPolishResult{TakeID: "t2", Preset: "standard", BeforeLUFS: -20, AfterLUFS: -16, File: "/tmp/t2.wav"},
		writingRes:  MusicWritingResult{Mode: "refine_prompt", Text: "Warm lo-fi guitar", Model: "qwen3-4b-4bit"},
	}
	srv := New(Options{Backend: mf, Sched: fb.sched, Bus: fb.bus, Version: "test"})

	// MusicStyles
	inst := true
	styles, err := srv.MusicStyles(t.Context(), MusicStyleQuery{Search: "lofi", Instrumental: &inst})
	if err != nil || len(styles) != 1 || mf.gotStyleQ.Search != "lofi" || mf.gotStyleQ.Instrumental == nil || !*mf.gotStyleQ.Instrumental {
		t.Fatalf("MusicStyles = %+v, err=%v", styles, err)
	}

	// PolishMusic validation
	if _, err := srv.PolishMusic(t.Context(), MusicPolishRequest{}); err == nil {
		t.Fatal("expected error when both take_id and path are empty")
	}
	if _, err := srv.PolishMusic(t.Context(), MusicPolishRequest{TakeID: "a", Path: "/tmp/a.wav"}); err == nil {
		t.Fatal("expected error when both take_id and path are set")
	}
	if _, err := srv.PolishMusic(t.Context(), MusicPolishRequest{TakeID: "a", Preset: "unknown"}); err == nil {
		t.Fatal("expected error on unknown preset")
	}
	bad := 150
	if _, err := srv.PolishMusic(t.Context(), MusicPolishRequest{TakeID: "a", Resonance: &bad}); err == nil {
		t.Fatal("expected error on resonance > 100")
	}
	pres, err := srv.PolishMusic(t.Context(), MusicPolishRequest{TakeID: "a", Normalize: true})
	if err != nil || pres.TakeID != "t2" || mf.gotPolish.Preset != "soft" || !mf.gotPolish.Normalize {
		t.Fatalf("PolishMusic = %+v, got=%+v, err=%v", pres, mf.gotPolish, err)
	}

	// AssistMusicWriting validation
	if _, err := srv.AssistMusicWriting(t.Context(), MusicWritingRequest{Mode: "bad"}); err == nil {
		t.Fatal("expected error on invalid mode")
	}
	if _, err := srv.AssistMusicWriting(t.Context(), MusicWritingRequest{Mode: "write_lyrics", Instrumental: true}); err == nil {
		t.Fatal("expected error for write_lyrics with instrumental=true")
	}
	wres, err := srv.AssistMusicWriting(t.Context(), MusicWritingRequest{Mode: "refine_prompt", Prompt: "guitar", Instrumental: true})
	if err != nil || wres.Text != "Warm lo-fi guitar" || mf.gotWriting.Mode != "refine_prompt" {
		t.Fatalf("AssistMusicWriting = %+v, err=%v", wres, err)
	}
}
