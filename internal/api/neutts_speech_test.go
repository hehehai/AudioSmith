package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/jobs"
)

func TestNeuTTSRefTextValidationAndMLXGateExemption(t *testing.T) {
	refFile := filepath.Join(t.TempDir(), "ref.wav")
	if err := os.WriteFile(refFile, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}

	f := newFake(t)
	_, ts := f.server()

	// 1. ref_audio without ref_text on NeuTTS Mini 1 -> 400 invalid_request_error on ref_text.
	bodyNoText, _ := json.Marshal(map[string]any{
		"model":     "neutts-mini-1",
		"input":     "Hello world",
		"ref_audio": refFile,
	})
	resp := sdkSpeech(t, ts, string(bodyNoText))
	var e apiErr
	_ = json.NewDecoder(resp.Body).Decode(&e)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || e.Error.Type != "invalid_request_error" ||
		e.Error.Code != CodeInvalid || e.Error.Param != "ref_text" {
		t.Fatalf("neutts ref_audio without ref_text: status=%d err=%+v", resp.StatusCode, e)
	}

	// 2. Same check on POST /api/generate.
	genNoText, _ := json.Marshal(map[string]any{
		"model":     "neutts-mini-1",
		"text":      "Hello world",
		"ref_audio": refFile,
	})
	req, _ := http.NewRequest("POST", ts.URL+"/api/generate", strings.NewReader(string(genNoText)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderCSRF, "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	e = apiErr{}
	_ = json.NewDecoder(resp.Body).Decode(&e)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || e.Error.Type != "invalid_request_error" || e.Error.Param != "ref_text" {
		t.Fatalf("/api/generate neutts missing ref_text: status=%d err=%+v", resp.StatusCode, e)
	}

	// 3. When Swift MLX engine is stopped/failed, NeuTTS Mini 1 bypasses engineGate()
	//    while MLX models (tts-1) are still refused with 503.
	f.update(func(f *fakeBackend) {
		f.status = Status{State: StateStopped, Detail: "Swift MLX engine offline", RetryAfter: 5}
	})

	resp = sdkSpeech(t, ts, `{"model":"tts-1","input":"hi","voice":"alloy"}`)
	e = apiErr{}
	_ = json.NewDecoder(resp.Body).Decode(&e)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || e.Error.Code != CodeEngineUnavailable {
		t.Fatalf("MLX model while engine stopped: status=%d err=%+v", resp.StatusCode, e)
	}

	bodyOK, _ := json.Marshal(map[string]any{
		"model":           "neutts-mini-1",
		"input":           "Hello from NeuTTS",
		"ref_audio":       refFile,
		"ref_text":        "Reference clip transcript",
		"response_format": "wav",
	})
	resp = sdkSpeech(t, ts, string(bodyOK))
	wavBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(wavBytes, []byte("RIFF")) {
		t.Fatalf("neutts while MLX engine stopped: status=%d body=%q", resp.StatusCode, string(wavBytes))
	}

	// 4. neutts_unavailable job error maps to HTTP 503 with Retry-After.
	f.update(func(f *fakeBackend) {
		f.failRender = &jobs.Error{Code: "neutts_unavailable", Message: "audiosmith-neutts helper binary is not available"}
	})
	resp = sdkSpeech(t, ts, `{"model":"neutts-mini-1","input":"Hello","voice":"arthur"}`)
	e = apiErr{}
	_ = json.NewDecoder(resp.Body).Decode(&e)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" || e.Error.Code != "neutts_unavailable" {
		t.Fatalf("neutts_unavailable mapping: status=%d retry=%q err=%+v", resp.StatusCode, resp.Header.Get("Retry-After"), e)
	}
}
