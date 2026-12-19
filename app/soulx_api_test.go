package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

type captureSynth struct {
	mu    sync.Mutex
	calls []proto.SynthesizeParams
}

func (c *captureSynth) Run(_ context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
	var p proto.SynthesizeParams
	if err := json.Unmarshal(job.Params, &p); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.calls = append(c.calls, p)
	c.mu.Unlock()
	buf := dsptest.Sine(24000, 1, 220, -14, 0.3, 0)
	if err := wav.WriteFile(p.Output.Path, buf, wav.Float32, wav.Options{}); err != nil {
		return nil, err
	}
	seed := int64(7)
	return json.Marshal(proto.SynthesizeResult{
		Output: p.Output.Path, Model: p.Model, SampleRate: 24000, Channels: 1,
		Frames: int64(len(buf.Samples)), AudioSeconds: 0.3, Seconds: 0.05, RTF: 6, Seed: &seed,
	})
}

// TestAPIDialogueModelsForwardRefToEngine verifies that SoulX-Podcast and
// MOSS-TTSD requests through /v1/audio/speech and /api/generate pass RefAudio
// and RefText intact to proto.SynthesizeParams (both via inline ref_audio +
// ref_text and via a saved cloned voice).
func TestAPIDialogueModelsForwardRefToEngine(t *testing.T) {
	e := newAPIEnv(t)
	cap := &captureSynth{}
	e.lib.useEngine(func() jobs.Executor { return cap })

	refClip := filepath.Join(t.TempDir(), "ref.wav")
	if err := wav.WriteFile(refClip, dsptest.Sine(24000, 1, 220, -16, 1.5, 0), wav.PCM16, wav.Options{}); err != nil {
		t.Fatal(err)
	}
	wantRef, err := filepath.EvalSymlinks(refClip)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := e.lib.svc.Voices.SaveFiles(context.Background(),
		core.Voice{Name: "SoulXSpeaker", Kind: core.VoiceCloned, RefText: "Saved transcript."},
		core.VoiceFiles{Reference: refClip})
	if err != nil {
		t.Fatal(err)
	}
	wantSavedRef := e.lib.svc.Voices.FilePath(saved, saved.RefAudio)

	for _, tc := range []struct {
		id   string
		repo string
	}{
		{"soulx-podcast-1.7b-8bit", "actnowai/SoulX-Podcast-1.7B-MLX-8bit"},
		{"moss-ttsd-v1.0-8bit", "actnowai/MOSS-TTSD-v1.0-MLX-8bit"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			// Direct ref_audio + ref_text via /v1/audio/speech.
			payload, _ := json.Marshal(map[string]any{
				"model":           tc.id,
				"input":           "Hello single turn",
				"ref_audio":       refClip,
				"ref_text":        "Inline transcript.",
				"response_format": "wav",
			})
			resp, body := e.post(t, "/v1/audio/speech", string(payload))
			if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(body, []byte("RIFF")) {
				t.Fatalf("inline /v1/audio/speech: status=%d body=%s", resp.StatusCode, string(body))
			}
			cap.mu.Lock()
			got := cap.calls[len(cap.calls)-1]
			cap.mu.Unlock()
			if got.Model != tc.repo || got.RefAudio != wantRef || got.RefText != "Inline transcript." {
				t.Fatalf("inline SynthesizeParams = %+v, want model=%q refAudio=%q refText=%q", got, tc.repo, wantRef, "Inline transcript.")
			}

			// Saved voice via /v1/audio/speech.
			payload, _ = json.Marshal(map[string]any{
				"model":           tc.id,
				"input":           "Hello from saved voice",
				"voice":           saved.ID,
				"response_format": "wav",
			})
			resp, body = e.post(t, "/v1/audio/speech", string(payload))
			if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(body, []byte("RIFF")) {
				t.Fatalf("saved voice /v1/audio/speech: status=%d body=%s", resp.StatusCode, string(body))
			}
			cap.mu.Lock()
			got = cap.calls[len(cap.calls)-1]
			cap.mu.Unlock()
			if got.Model != tc.repo || got.RefAudio != wantSavedRef || got.RefText != "Saved transcript." {
				t.Fatalf("saved voice SynthesizeParams = %+v, want model=%q refAudio=%q refText=%q", got, tc.repo, wantSavedRef, "Saved transcript.")
			}

			// Direct ref_audio + ref_text via /api/generate.
			payload, _ = json.Marshal(map[string]any{
				"model":     tc.id,
				"text":      "Hello native",
				"ref_audio": refClip,
				"ref_text":  "Native transcript.",
			})
			resp, body = e.post(t, "/api/generate", string(payload))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("/api/generate: status=%d body=%s", resp.StatusCode, string(body))
			}
			cap.mu.Lock()
			got = cap.calls[len(cap.calls)-1]
			cap.mu.Unlock()
			if got.Model != tc.repo || got.RefAudio != wantRef || got.RefText != "Native transcript." {
				t.Fatalf("/api/generate SynthesizeParams = %+v, want model=%q refAudio=%q refText=%q", got, tc.repo, wantRef, "Native transcript.")
			}
		})
	}
	if _, err := os.Stat(wantSavedRef); err != nil {
		t.Fatalf("saved reference missing: %v", err)
	}
}
