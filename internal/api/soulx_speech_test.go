package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
)

// TestDialogueModelsSingleTurnValidation verifies Issue #31's API validation
// and parameter forwarding for SoulX-Podcast and MOSS-TTSD on both
// POST /v1/audio/speech and POST /api/generate.
func TestDialogueModelsSingleTurnValidation(t *testing.T) {
	refFile := filepath.Join(t.TempDir(), "ref.wav")
	if err := os.WriteFile(refFile, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	wantRef, err := filepath.EvalSymlinks(refFile)
	if err != nil {
		t.Fatal(err)
	}

	models := []struct {
		id    string
		label string
	}{
		{"soulx-podcast-1.7b-8bit", "SoulX-Podcast 1.7B"},
		{"moss-ttsd-v1.0-8bit", "MOSS-TTSD v1.0"},
	}

	for _, m := range models {
		t.Run(m.id, func(t *testing.T) {
			f := newFake(t)
			f.voices = []core.Voice{
				{ID: "v-with-text", Name: "SpeakerWithText", Kind: core.VoiceCloned, RefAudio: "reference.wav", RefText: "Reference transcript."},
				{ID: "v-no-text", Name: "SpeakerNoText", Kind: core.VoiceCloned, RefAudio: "reference.wav"},
			}
			_, ts := f.server()

			// 1. Neither ref_audio nor voice -> 400 needs_reference.
			resp := sdkSpeech(t, ts, `{"model":"`+m.id+`","input":"Hello world"}`)
			var e apiErr
			json.NewDecoder(resp.Body).Decode(&e)
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest || e.Error.Code != CodeNeedsReference || !strings.Contains(e.Error.Message, m.label) {
				t.Fatalf("no ref/voice: status=%d err=%+v", resp.StatusCode, e)
			}

			// 2. OpenAI voice without ref_audio -> 400 needs_reference.
			resp = sdkSpeech(t, ts, `{"model":"`+m.id+`","input":"Hello world","voice":"alloy"}`)
			e = apiErr{}
			json.NewDecoder(resp.Body).Decode(&e)
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest || e.Error.Code != CodeNeedsReference {
				t.Fatalf("openai voice no ref: status=%d err=%+v", resp.StatusCode, e)
			}

			// 3. ref_audio without ref_text -> 400 invalid_request on ref_text.
			bodyNoText, _ := json.Marshal(map[string]any{
				"model":     m.id,
				"input":     "Hello world",
				"ref_audio": refFile,
			})
			resp = sdkSpeech(t, ts, string(bodyNoText))
			e = apiErr{}
			json.NewDecoder(resp.Body).Decode(&e)
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest || e.Error.Code != CodeInvalid || e.Error.Param != "ref_text" || !strings.Contains(e.Error.Message, "ref_text") {
				t.Fatalf("ref_audio without ref_text: status=%d err=%+v", resp.StatusCode, e)
			}

			// 4. Saved voice missing RefText -> 400 invalid_request on ref_text.
			resp = sdkSpeech(t, ts, `{"model":"`+m.id+`","input":"Hello world","voice":"SpeakerNoText"}`)
			e = apiErr{}
			json.NewDecoder(resp.Body).Decode(&e)
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest || e.Error.Code != CodeInvalid || e.Error.Param != "ref_text" {
				t.Fatalf("saved voice without ref_text: status=%d err=%+v", resp.StatusCode, e)
			}

			// 5. ref_audio + ref_text -> 200 WAV and forwards ref_audio & ref_text.
			bodyOK, _ := json.Marshal(map[string]any{
				"model":           m.id,
				"input":           "Hello world",
				"ref_audio":       refFile,
				"ref_text":        "Hello reference",
				"response_format": "wav",
			})
			resp = sdkSpeech(t, ts, string(bodyOK))
			wavBytes, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(wavBytes, []byte("RIFF")) {
				t.Fatalf("ref_audio+ref_text: status=%d len=%d body=%q", resp.StatusCode, len(wavBytes), string(wavBytes))
			}
			f.mu.Lock()
			got := f.generated[len(f.generated)-1]
			f.mu.Unlock()
			if got.Model.ID != m.id || got.RefAudio != wantRef || got.RefText != "Hello reference" {
				t.Fatalf("forwarded SpeakRequest = %+v, want model=%s refAudio=%q refText=%q", got, m.id, wantRef, "Hello reference")
			}

			// 6. Saved voice with RefAudio + RefText -> 200 WAV.
			resp = sdkSpeech(t, ts, `{"model":"`+m.id+`","input":"Hello from saved voice","voice":"SpeakerWithText","response_format":"wav"}`)
			wavBytes, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(wavBytes, []byte("RIFF")) {
				t.Fatalf("saved voice with ref_text: status=%d body=%q", resp.StatusCode, string(wavBytes))
			}
			f.mu.Lock()
			got = f.generated[len(f.generated)-1]
			f.mu.Unlock()
			if got.Voice == nil || got.Voice.ID != "v-with-text" || got.Voice.RefText != "Reference transcript." {
				t.Fatalf("saved voice request = %+v", got)
			}

			// 7. POST /api/generate validation and success forwarding.
			genNoText, _ := json.Marshal(map[string]any{
				"model":     m.id,
				"text":      "Native generate",
				"ref_audio": refFile,
			})
			req, _ := http.NewRequest("POST", ts.URL+"/api/generate", strings.NewReader(string(genNoText)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(HeaderCSRF, "1")
			resp, err = http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			e = apiErr{}
			json.NewDecoder(resp.Body).Decode(&e)
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest || e.Error.Code != CodeInvalid || e.Error.Param != "ref_text" {
				t.Fatalf("/api/generate missing ref_text: status=%d err=%+v", resp.StatusCode, e)
			}

			genOK, _ := json.Marshal(map[string]any{
				"model":     m.id,
				"text":      "Native generate",
				"ref_audio": refFile,
				"ref_text":  "Native reference transcript",
			})
			req, _ = http.NewRequest("POST", ts.URL+"/api/generate", strings.NewReader(string(genOK)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(HeaderCSRF, "1")
			resp, err = http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			bodyBytes, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("/api/generate ok: status=%d body=%s", resp.StatusCode, string(bodyBytes))
			}
			f.mu.Lock()
			got = f.generated[len(f.generated)-1]
			f.mu.Unlock()
			if got.Model.ID != m.id || got.RefAudio != wantRef || got.RefText != "Native reference transcript" {
				t.Fatalf("/api/generate forwarded SpeakRequest = %+v", got)
			}
		})
	}
}

func TestSpeechRefAudioRefusedOverLANPIN(t *testing.T) {
	refFile := filepath.Join(t.TempDir(), "ref.wav")
	if err := os.WriteFile(refFile, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newFake(t)
	s, _ := f.server()
	body, _ := json.Marshal(map[string]any{
		"model":     "soulx-podcast-1.7b-8bit",
		"input":     "Hi",
		"ref_audio": refFile,
		"ref_text":  "Ref",
	})
	req, _ := http.NewRequest("POST", "http://127.0.0.1/v1/audio/speech", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderVia, ViaLAN)
	rec := httptest.NewRecorder()
	s.v1Speech(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("LAN PIN ref_audio: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
