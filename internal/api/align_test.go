package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/services"
)

func postAlignMultipart(t *testing.T, ts *httptest.Server, filename string, fileData []byte, fields map[string]string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if filename != "" {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(fileData)
	}
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	mw.Close()
	req, err := http.NewRequest("POST", ts.URL+"/v1/audio/align", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestV1AudioAlignMultipart(t *testing.T) {
	f := newFake(t)
	_, ts := f.server()

	// JSON response
	resp := postAlignMultipart(t, ts, "clip.wav", []byte("RIFFfake"), map[string]string{
		"text":     "Hello world today.",
		"language": "en",
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("multipart align status=%d body=%s", resp.StatusCode, b)
	}
	var out AlignJSON
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Model != services.DefaultAlignerRepo || out.Language != "en" || len(out.Words) != 3 || len(out.Segments) != 1 {
		t.Fatalf("align json = %+v", out)
	}
	if out.Words[0].Text != "Hello" || out.Words[2].Text != "today." || out.Words[0].End <= out.Words[0].Start {
		t.Fatalf("words = %+v", out.Words)
	}

	// All subtitle/text formats and Content-Types
	wantCT := map[string]string{
		"srt": "application/x-subrip; charset=utf-8",
		"vtt": "text/vtt; charset=utf-8",
		"ass": "text/plain; charset=utf-8",
		"lrc": "text/plain; charset=utf-8",
		"md":  "text/markdown; charset=utf-8",
	}
	wantSub := map[string]string{
		"srt": "-->",
		"vtt": "WEBVTT",
		"ass": "[Events]",
		"lrc": "[00:00.00]",
		"md":  "Hello world today.",
	}
	for fmtName, ct := range wantCT {
		r := postAlignMultipart(t, ts, "clip.wav", []byte("RIFFfake"), map[string]string{
			"text":            "Hello world today.",
			"response_format": fmtName,
		})
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != ct {
			t.Fatalf("%s: status=%d ct=%q body=%s", fmtName, r.StatusCode, r.Header.Get("Content-Type"), body)
		}
		if !strings.Contains(string(body), wantSub[fmtName]) {
			t.Fatalf("%s: missing %q in %q", fmtName, wantSub[fmtName], string(body))
		}
	}

	// Missing text -> 400 invalid_request
	r := postAlignMultipart(t, ts, "clip.wav", []byte("RIFFfake"), map[string]string{})
	var ae apiErr
	json.NewDecoder(r.Body).Decode(&ae)
	r.Body.Close()
	if r.StatusCode != http.StatusBadRequest || ae.Error.Code != CodeInvalid {
		t.Fatalf("missing text: %d %+v", r.StatusCode, ae)
	}

	// Unsupported format -> 400 unsupported_format
	r = postAlignMultipart(t, ts, "clip.wav", []byte("RIFFfake"), map[string]string{"text": "Hi.", "response_format": "xml"})
	ae = apiErr{}
	json.NewDecoder(r.Body).Decode(&ae)
	r.Body.Close()
	if r.StatusCode != http.StatusBadRequest || ae.Error.Code != CodeUnsupportedFormat {
		t.Fatalf("bad format: %d %+v", r.StatusCode, ae)
	}
}

func TestV1AudioAlignJSONAndSecurity(t *testing.T) {
	f := newFake(t)
	s, ts := f.server()

	// Create a local audio file for audio_path tests
	audioFile := filepath.Join(t.TempDir(), "sample.wav")
	if err := os.WriteFile(audioFile, []byte("RIFFfake"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Local audio_path works on loopback
	var out AlignJSON
	resp := do(t, ts, "POST", "/v1/audio/align", map[string]any{
		"audio_path": audioFile,
		"text":       "One two three.",
		"language":   "en",
	}, &out)
	if resp.StatusCode != http.StatusOK || len(out.Words) != 3 {
		t.Fatalf("audio_path align: %d %+v", resp.StatusCode, out)
	}

	// 2. Relative audio_path rejected
	var ae apiErr
	if resp = do(t, ts, "POST", "/v1/audio/align", map[string]any{"audio_path": "relative.wav", "text": "Hi"}, &ae); resp.StatusCode != http.StatusBadRequest || ae.Error.Code != CodeInvalid {
		t.Fatalf("relative path: %d %+v", resp.StatusCode, ae)
	}

	// 3. Both take_id and audio_path rejected
	if resp = do(t, ts, "POST", "/v1/audio/align", map[string]any{"take_id": "t1", "audio_path": audioFile, "text": "Hi"}, &ae); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("both inputs: %d %+v", resp.StatusCode, ae)
	}

	// 4. LAN PIN-only client cannot read local audio_path
	share, err := s.StartLAN(0)
	if err != nil {
		t.Fatal(err)
	}
	defer s.StopLAN()
	lan := httptest.NewServer(s.LANHandler(share.Port))
	defer lan.Close()
	ae = apiErr{}
	if resp = do(t, lan, "POST", "/v1/audio/align", map[string]any{"audio_path": audioFile, "text": "Hi"}, &ae, HeaderPIN, share.PIN); resp.StatusCode != http.StatusForbidden || ae.Error.Code != CodeUnauthorized {
		t.Fatalf("LAN audio_path: %d %+v", resp.StatusCode, ae)
	}

	// 5. Take-based alignment: fresh run -> cached hit -> force re-run
	f.update(func(f *fakeBackend) {
		f.takes["t1"] = core.Take{ID: "t1", Text: "Good morning friend.", Model: "kokoro", Language: "en", AudioSeconds: 1.6, CreatedAt: time.Now()}
		f.aligned = nil
	})

	out = AlignJSON{}
	if resp = do(t, ts, "POST", "/v1/audio/align", map[string]any{"take_id": "t1"}, &out); resp.StatusCode != http.StatusOK || out.TakeID != "t1" || out.Cached || len(out.Words) != 3 {
		t.Fatalf("first take align: %d %+v", resp.StatusCode, out)
	}
	if len(f.aligned) != 1 || !f.aligned[0].SaveToTake {
		t.Fatalf("expected 1 align call with SaveToTake=true, got %+v", f.aligned)
	}

	// Second call without force reuses saved words without calling Aligner again
	out = AlignJSON{}
	if resp = do(t, ts, "POST", "/v1/audio/align", map[string]any{"take_id": "t1"}, &out); resp.StatusCode != http.StatusOK || !out.Cached || len(out.Words) != 3 {
		t.Fatalf("cached take align: %d %+v", resp.StatusCode, out)
	}
	if len(f.aligned) != 1 {
		t.Fatalf("expected cache reuse (still 1 align call), got %d", len(f.aligned))
	}

	// Third call with force: true re-runs Aligner
	out = AlignJSON{}
	if resp = do(t, ts, "POST", "/v1/audio/align", map[string]any{"take_id": "t1", "force": true}, &out); resp.StatusCode != http.StatusOK || out.Cached {
		t.Fatalf("forced take align: %d %+v", resp.StatusCode, out)
	}
	if len(f.aligned) != 2 {
		t.Fatalf("expected 2 align calls after force, got %d", len(f.aligned))
	}
}

func TestTakeTimestampsAndAlignEndpoints(t *testing.T) {
	f := newFake(t)
	_, ts := f.server()

	f.update(func(f *fakeBackend) {
		f.takes["plain"] = core.Take{ID: "plain", Text: "No timestamps yet.", Model: "kokoro", CreatedAt: time.Now()}
	})

	// GET /v1/takes/plain/timestamps -> 409 not_aligned
	var ae apiErr
	resp := do(t, ts, "GET", "/v1/takes/plain/timestamps", nil, &ae)
	if resp.StatusCode != http.StatusConflict || ae.Error.Code != CodeNotAligned || !strings.Contains(ae.Error.Message, "/v1/takes/plain/align") {
		t.Fatalf("unaligned timestamps: %d %+v", resp.StatusCode, ae)
	}

	// GET /v1/takes/plain shows aligned=false
	var tk TakeJSON
	if resp = do(t, ts, "GET", "/v1/takes/plain", nil, &tk); resp.StatusCode != http.StatusOK || tk.Aligned || tk.WordCount != 0 {
		t.Fatalf("take before align: %d %+v", resp.StatusCode, tk)
	}

	// POST /v1/takes/plain/align with empty body aligns and persists
	var out AlignJSON
	if resp = do(t, ts, "POST", "/v1/takes/plain/align", nil, &out); resp.StatusCode != http.StatusOK || len(out.Words) != 3 || out.TakeID != "plain" {
		t.Fatalf("align take: %d %+v", resp.StatusCode, out)
	}

	// GET /v1/takes & GET /v1/takes/plain now report aligned=true and word_count=3
	tk = TakeJSON{}
	if resp = do(t, ts, "GET", "/v1/takes/plain", nil, &tk); resp.StatusCode != http.StatusOK || !tk.Aligned || tk.WordCount != 3 {
		t.Fatalf("take after align: %d %+v", resp.StatusCode, tk)
	}
	var list struct {
		Data []TakeJSON `json:"data"`
	}
	if resp = do(t, ts, "GET", "/v1/takes", nil, &list); resp.StatusCode != http.StatusOK || len(list.Data) != 1 || !list.Data[0].Aligned || list.Data[0].WordCount != 3 {
		t.Fatalf("v1 list takes: %d %+v", resp.StatusCode, list)
	}

	// GET /v1/takes/plain/timestamps?format=srt & /api/takes/plain/timestamps?format=vtt
	req, _ := http.NewRequest("GET", ts.URL+"/v1/takes/plain/timestamps?format=srt", nil)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK || !strings.Contains(string(body), "No timestamps yet.") || !strings.Contains(string(body), "-->") {
		t.Fatalf("srt timestamps: %d %s", r.StatusCode, body)
	}

	req, _ = http.NewRequest("GET", ts.URL+"/api/takes/plain/timestamps?format=vtt", nil)
	r, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK || !strings.Contains(string(body), "WEBVTT") {
		t.Fatalf("api vtt timestamps: %d %s", r.StatusCode, body)
	}

	// POST /v1/takes/plain/align with response_format=lrc reuses cache and returns LRC
	req, _ = http.NewRequest("POST", ts.URL+"/v1/takes/plain/align", strings.NewReader(`{"response_format":"lrc"}`))
	req.Header.Set("Content-Type", "application/json")
	r, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK || !strings.Contains(string(body), "[00:00.00]") {
		t.Fatalf("lrc align take: %d %s", r.StatusCode, body)
	}
}

func TestV1SpeechWithAlignAndDiscovery(t *testing.T) {
	f := newFake(t)
	_, ts := f.server()

	for _, field := range []string{"align", "word_timings"} {
		body := `{"model":"tts-1","voice":"alloy","input":"Hello aligned world.","` + field + `":true}`
		req, _ := http.NewRequest("POST", ts.URL+"/v1/audio/speech", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		audio, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		takeID := resp.Header.Get("X-AudioSmith-Take-Id")
		if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(audio, []byte("RIFF")) {
			t.Fatalf("%s: status=%d len=%d", field, resp.StatusCode, len(audio))
		}
		if takeID == "" || resp.Header.Get("X-AudioSmith-Aligned") != "true" || resp.Header.Get("X-AudioSmith-Word-Count") != "3" {
			t.Fatalf("%s: headers take=%q aligned=%q words=%q", field, takeID, resp.Header.Get("X-AudioSmith-Aligned"), resp.Header.Get("X-AudioSmith-Word-Count"))
		}

		// Immediately fetch timestamps for that take
		var tsJSON AlignJSON
		if r := do(t, ts, "GET", "/v1/takes/"+takeID+"/timestamps", nil, &tsJSON); r.StatusCode != http.StatusOK || len(tsJSON.Words) != 3 {
			t.Fatalf("%s: fetch timestamps: %d %+v", field, r.StatusCode, tsJSON)
		}
	}

	// Discovery: GET /v1 and GET /.well-known/audiosmith-speech
	var v1 map[string]any
	if r := do(t, ts, "GET", "/v1", nil, &v1); r.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1: %d", r.StatusCode)
	}
	eps := v1["endpoints"].(map[string]any)
	for _, k := range []string{"align", "take_timestamps", "take_align", "take_export"} {
		if eps[k] == "" || eps[k] == nil {
			t.Errorf("GET /v1 missing endpoint %s: %+v", k, eps)
		}
	}

	var caps map[string]any
	if r := do(t, ts, "GET", "/.well-known/audiosmith-speech", nil, &caps); r.StatusCode != http.StatusOK {
		t.Fatalf("capabilities: %d", r.StatusCode)
	}
	if caps["endpoints"].(map[string]any)["align"] != "/v1/audio/align" {
		t.Fatalf("capabilities endpoints = %+v", caps["endpoints"])
	}
	if caps["features"].(map[string]any)["forced_alignment"] != true {
		t.Fatalf("capabilities features = %+v", caps["features"])
	}
}

func TestNormalizeAlsoSaveAndExportFormats(t *testing.T) {
	got, err := NormalizeAlsoSave([]string{"SRT", "timestamps_json", "json", "vtt", "txt"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"srt", "json", "vtt", "txt"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("NormalizeAlsoSave = %v, want %v", got, want)
	}
	if _, err := NormalizeAlsoSave([]string{"docx"}); err == nil {
		t.Fatal("expected error for invalid also_save format")
	}
	for _, f := range []string{"srt", "vtt", "ass", "lrc", "timestamps_json", "md"} {
		if _, ok := IsAlignExportFormat(f); !ok {
			t.Errorf("IsAlignExportFormat(%q) = false", f)
		}
	}
	if _, ok := IsAlignExportFormat("wav"); ok {
		t.Error("wav should not be an align export format")
	}
}
