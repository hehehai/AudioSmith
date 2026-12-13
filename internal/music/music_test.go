package music

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
)

func testStereoWAV(t *testing.T, rate int, seconds float64) []byte {
	t.Helper()
	n := int(float64(rate) * seconds)
	buf := dsp.Buffer{
		Rate:     rate,
		Channels: 2,
		Samples:  make([]float32, n*2),
	}
	var out bytes.Buffer
	if err := wav.Encode(&out, buf, wav.PCM16); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateLoopbackURL(t *testing.T) {
	u, err := ValidateLoopbackURL("", false)
	if err != nil || u != DefaultACEMusicURL {
		t.Fatalf("default = %q, %v", u, err)
	}
	if _, err := ValidateLoopbackURL("http://localhost:23765/", false); err != nil {
		t.Fatalf("localhost rejected: %v", err)
	}
	if _, err := ValidateLoopbackURL("http://192.168.1.5:23765", false); !errors.Is(err, ErrRemoteURLNotAllowed) {
		t.Fatalf("remote should be rejected, got %v", err)
	}
	if u, err := ValidateLoopbackURL("http://192.168.1.5:23765", true); err != nil || u != "http://192.168.1.5:23765" {
		t.Fatalf("allowRemote = %q, %v", u, err)
	}
}

func TestAceStepRunnerMissingBinaries(t *testing.T) {
	t.Setenv(EnvMusicBinDir, t.TempDir())
	t.Setenv("PATH", t.TempDir())
	r := &AceStepRunner{BinDir: t.TempDir()}
	_, err := r.Generate(context.Background(), Request{
		Prompt:    "Lo-Fi piano",
		ModelPath: t.TempDir(),
		OutPath:   filepath.Join(t.TempDir(), "out.wav"),
	}, nil)
	if !errors.Is(err, ErrBinariesMissing) {
		t.Fatalf("want ErrBinariesMissing, got %v", err)
	}
}

func TestAceStepRunnerHappyPathAndInstrumental(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake binaries")
	}
	binDir := t.TempDir()
	wavPath := filepath.Join(binDir, "sample.wav")
	if err := os.WriteFile(wavPath, testStereoWAV(t, 48000, 0.25), 0o644); err != nil {
		t.Fatal(err)
	}

	writeScript(t, binDir, "ace-lm", `#!/bin/sh
set -e
req=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --request) req="$2"; shift 2 ;;
    *) shift ;;
  esac
done
dir=$(dirname "$req")
echo "[Store] Load LM: 500 ms" >&2
echo "[LM-Phase2] Step 50, 1 active, 51 total codes, 29.8 tok/s" >&2
echo "[Ace-LM] Total 1200ms | N=1 seed=42" >&2
cp "$req" "$dir/request0.json"
`)
	writeScript(t, binDir, "ace-synth", `#!/bin/sh
set -e
req=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --request) req="$2"; shift 2 ;;
    *) shift ;;
  esac
done
dir=$(dirname "$req")
echo "[Store] Load TextEnc: 400 ms" >&2
echo "[DiT] Step 4/8 t=0.650" >&2
echo "[DiT] Step 8/8 t=0.300" >&2
echo "[Store] Load VAE-Dec: 300 ms" >&2
echo "[VAE] Decoded: T_latent=6 -> T_audio=12000 (0.25s @ 48kHz)" >&2
echo "[Ace-Synth] All done" >&2
cp "`+wavPath+`" "$dir/request00.wav"
`)

	var stages []string
	seed := int64(42)
	outPath := filepath.Join(t.TempDir(), "song.wav")
	r := &AceStepRunner{BinDir: binDir}
	res, err := r.Generate(context.Background(), Request{
		Prompt:       "Warm acoustic folk",
		Instrumental: true,
		BPM:          96,
		Key:          "C major",
		Seed:         &seed,
		ModelPath:    t.TempDir(),
		OutPath:      outPath,
	}, func(p Progress) {
		stages = append(stages, p.Stage)
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.SampleRate != 48000 || res.Channels != 2 || res.Duration < 0.24 || res.Duration > 0.26 {
		t.Fatalf("unexpected wav result: %+v", res)
	}
	if res.Seed == nil || *res.Seed != 42 || res.BPM != 96 || res.Key != "C major" {
		t.Fatalf("metadata mismatch: %+v", res)
	}
	joined := strings.Join(stages, ",")
	for _, want := range []string{"loading", "planning", "rendering", "decoding", "finalizing"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing stage %q in %q", want, joined)
		}
	}
}

func TestAceStepDarwinArm64HybridArgs(t *testing.T) {
	r := &AceStepRunner{goos: "darwin", goarch: "arm64"}
	lm := strings.Join(r.lmArgs("/models", "/tmp/req.json", 60), " ")
	if lm != "--models /models --device CPU --max-seq 2048 --request /tmp/req.json" {
		t.Fatalf("darwin/arm64 lmArgs = %q", lm)
	}
	lmLong := strings.Join(r.lmArgs("/models", "/tmp/req.json", 300), " ")
	if !strings.Contains(lmLong, "--max-seq 4096") {
		t.Fatalf("long song lmArgs = %q, want --max-seq 4096", lmLong)
	}
	synth := strings.Join(r.synthArgs("/models", "/tmp/req0.json", false), " ")
	if synth != "--models /models --device MTL0 --request /tmp/req0.json" {
		t.Fatalf("darwin/arm64 synthArgs = %q", synth)
	}
	synthCFG := strings.Join(r.synthArgs("/models", "/tmp/req0.json", true), " ")
	if synthCFG != "--models /models --device MTL0 --no-batch-cfg --request /tmp/req0.json" {
		t.Fatalf("darwin/arm64 synthArgs(noBatchCFG) = %q", synthCFG)
	}

	// Verify real stderr progress parsing fractions.
	pLM := parseLMProgress("[LM-Phase2] Step 50, 1 active, 51 total codes, 29.8 tok/s", 100)
	if pLM.Stage != "planning" || pLM.Fraction < 0.24 || pLM.Fraction > 0.25 {
		t.Fatalf("parseLMProgress = %+v", pLM)
	}
	pDiT := parseSynthProgress("[DiT] Step 4/8 t=0.650")
	if pDiT.Stage != "rendering" || pDiT.Fraction < 0.62 || pDiT.Fraction > 0.63 {
		t.Fatalf("parseSynthProgress DiT = %+v", pDiT)
	}
	pVAE := parseSynthProgress("[Store] Load VAE-Dec: 584 ms")
	if pVAE.Stage != "decoding" || pVAE.Fraction != 0.82 {
		t.Fatalf("parseSynthProgress VAE = %+v", pVAE)
	}
}

func TestAceStepRunnerCancelAndError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake binaries")
	}
	binDir := t.TempDir()
	writeScript(t, binDir, "ace-lm", "#!/bin/sh\nexec sleep 5\n")
	writeScript(t, binDir, "ace-synth", "#!/bin/sh\nexit 0\n")

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	r := &AceStepRunner{BinDir: binDir}
	_, err := r.Generate(ctx, Request{
		Prompt:    "Ambient pad",
		ModelPath: t.TempDir(),
		OutPath:   filepath.Join(t.TempDir(), "cancel.wav"),
	}, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want context.DeadlineExceeded, got %v", err)
	}

	// Non-zero exit code surfaces stderr message.
	writeScript(t, binDir, "ace-lm", "#!/bin/sh\necho 'out of vram' >&2\nexit 1\n")
	_, err = r.Generate(context.Background(), Request{
		Prompt:    "Ambient pad",
		ModelPath: t.TempDir(),
		OutPath:   filepath.Join(t.TempDir(), "fail.wav"),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "out of vram") {
		t.Fatalf("expected stderr in error, got %v", err)
	}
}

func TestACEMusicRunnerHealthAndGenerate(t *testing.T) {
	wavBytes := testStereoWAV(t, 48000, 0.5)
	var polls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/identity":
			_ = json.NewEncoder(w).Encode(map[string]any{"service": "acemusic", "version": "0.1.0"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"readiness": "ready", "busy": false, "lm_backend": "mlx"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/sessions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["caption"] == "" {
				http.Error(w, "missing caption", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "sess-1",
				"status":  "running",
				"options": map[string]any{"seed": 7, "duration": 30.0},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/sess-1/events":
			n := polls.Add(1)
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status": "running",
					"events": []map[string]any{
						{"seq": 1, "event": "metadata", "metadata": map[string]any{"bpm": 118, "keyscale": "A major", "duration": 30.0}},
						{"seq": 2, "event": "lm_progress", "stage": "plan"},
						{"seq": 3, "event": "abc_final", "text": "X:1\nK:A\nABCD|"},
						{"seq": 4, "event": "dit", "start": 0, "end": 250},
						{"seq": 5, "event": "audio", "start": 0, "end": 24000, "sample_rate": 48000},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "complete",
				"events": []map[string]any{},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/sess-1/wav":
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(wavBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	runner := &ACEMusicRunner{BaseURL: srv.URL, PollInterval: 5 * time.Millisecond}
	st, err := runner.Health(context.Background())
	if err != nil || !st.Reachable || !st.Ready || st.Version != "0.1.0" || st.Backend != "mlx" {
		t.Fatalf("Health = %+v, %v", st, err)
	}

	var stages []string
	outPath := filepath.Join(t.TempDir(), "flash.wav")
	res, err := runner.Generate(context.Background(), Request{
		Prompt:   "Synth pop, bright female vocal",
		Lyrics:   "[Verse]\nNeon lights",
		Duration: 30,
		OutPath:  outPath,
	}, func(p Progress) {
		stages = append(stages, p.Stage)
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.SampleRate != 48000 || res.Channels != 2 || res.BPM != 118 || res.Key != "A major" || res.ScoreABC != "X:1\nK:A\nABCD|" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Seed == nil || *res.Seed != 7 {
		t.Fatalf("expected seed 7, got %+v", res.Seed)
	}
	if len(stages) < 4 {
		t.Fatalf("expected progress callbacks, got %v", stages)
	}
}

func TestACEMusicRunnerCancelAndFailure(t *testing.T) {
	var stopped atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sess-2", "status": "running"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/sess-2/events":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "running", "events": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/sessions/sess-2/stop":
			stopped.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sess-2", "status": "stopped"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	runner := &ACEMusicRunner{BaseURL: srv.URL, PollInterval: 10 * time.Millisecond}
	_, err := runner.Generate(ctx, Request{Prompt: "Jazz trio", OutPath: filepath.Join(t.TempDir(), "c.wav")}, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want DeadlineExceeded, got %v", err)
	}
	if !stopped.Load() {
		t.Error("expected best-effort POST /stop on cancellation")
	}

	// Failure event.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sess-err", "status": "running"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/sess-err/events":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "failed",
				"events": []map[string]any{{"seq": 1, "event": "error", "message": "model not loaded"}},
			})
		}
	}))
	defer failSrv.Close()
	failRunner := &ACEMusicRunner{BaseURL: failSrv.URL, PollInterval: 5 * time.Millisecond}
	_, err = failRunner.Generate(context.Background(), Request{Prompt: "Jazz trio", OutPath: filepath.Join(t.TempDir(), "e.wav")}, nil)
	if err == nil || !strings.Contains(err.Error(), "model not loaded") {
		t.Fatalf("expected failure message, got %v", err)
	}
}
