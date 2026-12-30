package neutts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// TestHelperProcess is not a real unit test; it acts as a deterministic fake
// audiosmith-neutts daemon when spawned with FAKE_NEUTTS_HELPER=1.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("FAKE_NEUTTS_HELPER") != "1" {
		return
	}
	mode := os.Getenv("FAKE_NEUTTS_MODE")
	recordFile := os.Getenv("FAKE_NEUTTS_RECORD")
	shutdownMarker := os.Getenv("FAKE_NEUTTS_SHUTDOWN_MARKER")
	pid := os.Getpid()

	writeLine := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			os.Exit(2)
		}
		_, _ = os.Stdout.Write(append(b, '\n'))
	}
	appendRecord := func(entry map[string]any) {
		if recordFile == "" {
			return
		}
		f, err := os.OpenFile(recordFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		defer f.Close()
		b, _ := json.Marshal(entry)
		_, _ = f.Write(append(b, '\n'))
	}

	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var req struct {
			ID     string          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}
		switch req.Method {
		case methodHello:
			appendRecord(map[string]any{
				"method":           "hello",
				"pid":              pid,
				"NEUTTS_TELEMETRY": os.Getenv("NEUTTS_TELEMETRY"),
				"DO_NOT_TRACK":     os.Getenv("DO_NOT_TRACK"),
			})
			res := HelloResult{
				Version:          "0.1.0-test",
				SampleRate:       24000,
				TelemetryEnabled: false,
				TelemetryURL:     "",
			}
			switch mode {
			case "telemetry_enabled":
				res.TelemetryEnabled = true
			case "telemetry_url":
				res.TelemetryURL = "https://telemetry.example.invalid/v1"
			}
			writeLine(map[string]any{"id": req.ID, "result": res})

		case methodSynthesize:
			var p synthesizeParams
			_ = json.Unmarshal(req.Params, &p)
			appendRecord(map[string]any{
				"method": "synthesize",
				"pid":    pid,
				"params": p,
			})

			if mode == "hang_once" && strings.Contains(p.Text, "BLOCK") {
				// Hang until killed by context cancellation (time.Sleep avoids
				// Go's runtime deadlock detector under CGO_ENABLED=0).
				time.Sleep(time.Minute)
				return
			}
			if strings.Contains(p.Text, "FAIL_BAD_REQUEST") {
				writeLine(map[string]any{
					"id": req.ID,
					"error": map[string]any{
						"code":    proto.CodeBadRequest,
						"message": "bad voice",
					},
				})
				continue
			}

			if p.Stream {
				chunk1 := base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 4})
				chunk2 := base64.StdEncoding.EncodeToString([]byte{5, 6, 7, 8})
				writeLine(map[string]any{
					"event": "chunk", "id": req.ID,
					"pcm16le": chunk1, "sampleRate": 24000, "channels": 1,
				})
				writeLine(map[string]any{
					"event": "chunk", "id": req.ID,
					"pcm16le": chunk2, "sampleRate": 24000, "channels": 1,
				})
			}

			// Write a tiny valid marker file to p.Output.
			_ = os.WriteFile(p.Output, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644)
			writeLine(map[string]any{
				"id": req.ID,
				"result": wireSynthesizeResult{
					Output:       p.Output,
					SampleRate:   24000,
					Channels:     1,
					Frames:       24000,
					AudioSeconds: 1.0,
					Seconds:      0.04,
					RTF:          25.0,
					Compute:      "neural_engine",
					CutShort:     false,
					Words: []wireWord{
						{Text: "你好", Start: 0.0, End: 0.35},
						{Text: "世界", Start: 0.35, End: 0.85},
					},
				},
			})

		case methodUnload:
			appendRecord(map[string]any{"method": "unload", "pid": pid})
			writeLine(map[string]any{"id": req.ID, "result": map[string]any{"ok": true}})

		case methodShutdown:
			appendRecord(map[string]any{"method": "shutdown", "pid": pid})
			if shutdownMarker != "" {
				_ = os.WriteFile(shutdownMarker, []byte(fmt.Sprintf("%d", pid)), 0o644)
			}
			writeLine(map[string]any{"id": req.ID, "result": map[string]any{"ok": true}})
			os.Exit(0)
		}
	}
	os.Exit(0)
}

func fakeHelperManager(t *testing.T, mode string, extra func(*Options)) (*Manager, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rec := filepath.Join(dir, "records.jsonl")
	dataDir := filepath.Join(dir, "neutts-data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Bin:       exe,
		DataDir:   dataDir,
		CacheDir:  filepath.Join(dir, "neutts-voices"),
		ExtraArgs: []string{"-test.run=^TestHelperProcess$"},
		ExtraEnv: []string{
			"FAKE_NEUTTS_HELPER=1",
			"FAKE_NEUTTS_MODE=" + mode,
			"FAKE_NEUTTS_RECORD=" + rec,
		},
		ModelPath: func(context.Context, string) (string, error) {
			return filepath.Join(dir, "model-snapshot"), nil
		},
		IdleTimeout:  30 * time.Second,
		HelloTimeout: 5 * time.Second,
	}
	if extra != nil {
		extra(&opts)
	}
	m := New(opts)
	t.Cleanup(func() { _ = m.Close() })
	return m, rec
}

func readRecords(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read records %s: %v", path, err)
	}
	var out []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("unmarshal record %q: %v", string(line), err)
		}
		out = append(out, m)
	}
	return out
}

func runExec(t *testing.T, ctx context.Context, ex jobs.Executor, p proto.SynthesizeParams, onChunk func(proto.ChunkParams)) (proto.SynthesizeResult, error) {
	t.Helper()
	rawParams, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var chunkFn func(json.RawMessage)
	if onChunk != nil {
		chunkFn = func(raw json.RawMessage) {
			var c proto.ChunkParams
			if err := json.Unmarshal(raw, &c); err == nil {
				onChunk(c)
			}
		}
	}
	raw, err := ex.Run(ctx, jobs.Job{
		ID:   "job-1",
		Spec: jobs.Spec{Kind: proto.MethodTTSSynthesize, Params: rawParams},
	}, func(jobs.Progress) {}, chunkFn)
	if err != nil {
		return proto.SynthesizeResult{}, err
	}
	var res proto.SynthesizeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	return res, nil
}

func TestHandshakeTelemetryEnvAndStreamingWords(t *testing.T) {
	// Deliberately poison parent env to verify NEUTTS_TELEMETRY=0 and DO_NOT_TRACK=1 override it.
	t.Setenv("NEUTTS_TELEMETRY", "1")
	t.Setenv("DO_NOT_TRACK", "0")

	m, rec := fakeHelperManager(t, "", func(o *Options) {
		o.ExtraEnv = append(o.ExtraEnv, "NEUTTS_TELEMETRY=1", "DO_NOT_TRACK=0")
	})

	outPath := filepath.Join(t.TempDir(), "out.wav")
	seed := int64(42)
	var chunks []proto.ChunkParams
	res, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:    "actnowai/NeuTTS-Mini-1",
		Voice:    "lin",
		Language: "Chinese",
		Text:     "你好世界",
		Seed:     &seed,
		Stream:   true,
		Output:   proto.Output{Path: outPath},
	}, func(c proto.ChunkParams) {
		chunks = append(chunks, c)
	})
	if err != nil {
		t.Fatalf("synthesize failed: %v", err)
	}

	if !m.Running() {
		t.Error("expected daemon to remain running after synthesis")
	}
	if h, ok := m.HelloInfo(); !ok || h.TelemetryEnabled || h.TelemetryURL != "" || h.SampleRate != 24000 {
		t.Fatalf("unexpected hello info: ok=%v %+v", ok, h)
	}

	// Verify result metadata & native words.
	if res.Output != outPath || res.SampleRate != 24000 || res.Channels != 1 || res.Frames != 24000 || res.RTF != 25.0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Seed == nil || *res.Seed != 42 {
		t.Fatalf("seed lost: %v", res.Seed)
	}
	if len(res.Words) != 2 || res.Words[0].Text != "你好" || res.Words[0].End != 0.35 || res.Words[1].Text != "世界" {
		t.Fatalf("unexpected native words: %+v", res.Words)
	}

	// Verify streamed chunks (2 data chunks + 1 final marker).
	if len(chunks) != 3 {
		t.Fatalf("got %d chunks, want 3: %+v", len(chunks), chunks)
	}
	if chunks[0].Seq != 0 || !bytes.Equal(chunks[0].Data, []byte{1, 2, 3, 4}) || chunks[0].Final {
		t.Errorf("chunk[0] = %+v", chunks[0])
	}
	if chunks[1].Seq != 1 || !bytes.Equal(chunks[1].Data, []byte{5, 6, 7, 8}) || chunks[1].Final {
		t.Errorf("chunk[1] = %+v", chunks[1])
	}
	if chunks[2].Seq != 2 || !chunks[2].Final || chunks[2].Encoding != "pcm16le" {
		t.Errorf("chunk[2] = %+v", chunks[2])
	}

	// Verify helper env & params recorded on disk.
	recs := readRecords(t, rec)
	if len(recs) < 2 {
		t.Fatalf("expected >= 2 records, got %d", len(recs))
	}
	if recs[0]["NEUTTS_TELEMETRY"] != "0" || recs[0]["DO_NOT_TRACK"] != "1" {
		t.Fatalf("telemetry env violation: %+v", recs[0])
	}
	pMap := recs[1]["params"].(map[string]any)
	if pMap["language"] != "zh" || pMap["voice"] != "lin" || pMap["words"] != true || pMap["stream"] != true {
		t.Fatalf("unexpected synth params: %+v", pMap)
	}
}

func TestTelemetryRejection(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
	}{
		{"telemetry_enabled", "telemetry_enabled"},
		{"telemetry_url", "telemetry_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := fakeHelperManager(t, tc.mode, nil)
			_, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
				Model:  "actnowai/NeuTTS-Mini-1",
				Text:   "Hello",
				Output: proto.Output{Path: filepath.Join(t.TempDir(), "out.wav")},
			}, nil)
			var je *jobs.Error
			if !errors.As(err, &je) || je.Code != CodeTelemetryViolation {
				t.Fatalf("expected %s error, got %v", CodeTelemetryViolation, err)
			}
			if m.Running() {
				t.Error("helper process must be terminated when telemetry check fails")
			}
		})
	}
}

func TestVoiceCloningParams(t *testing.T) {
	m, rec := fakeHelperManager(t, "", nil)
	dir := t.TempDir()
	refAudio := filepath.Join(dir, "ref.wav")
	if err := os.WriteFile(refAudio, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "clone.wav")
	seed := int64(7)

	_, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:    "actnowai/NeuTTS-Mini-1",
		Voice:    "arthur", // should be cleared when refAudio is present
		RefAudio: refAudio,
		RefText:  "Reference transcript here.",
		Language: "en-US",
		Text:     "Cloned speech.",
		Seed:     &seed,
		Output:   proto.Output{Path: outPath},
	}, nil)
	if err != nil {
		t.Fatalf("clone synth failed: %v", err)
	}

	recs := readRecords(t, rec)
	pMap := recs[len(recs)-1]["params"].(map[string]any)
	if pMap["refAudio"] != refAudio || pMap["refText"] != "Reference transcript here." || pMap["refLanguage"] != "en" {
		t.Fatalf("ref params not forwarded: %+v", pMap)
	}
	if v, _ := pMap["voice"].(string); v != "" {
		t.Errorf("voice should be omitted when refAudio is set, got %q", v)
	}
	if pMap["language"] != "en" || pMap["seed"] != float64(7) {
		t.Fatalf("language/seed mismatch: %+v", pMap)
	}
	if pMap["cacheDir"] != m.o.CacheDir || pMap["dataDir"] != m.DataDir() {
		t.Fatalf("cacheDir/dataDir mismatch: %+v", pMap)
	}
}

func TestContextCancelAndAutoRestart(t *testing.T) {
	m, rec := fakeHelperManager(t, "hang_once", nil)
	dir := t.TempDir()

	// Warm up the first helper process so the 150 ms cancellation timeout below
	// cancels an in-flight synthesize call rather than process startup on slow hosts.
	if _, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "Warmup",
		Output: proto.Output{Path: filepath.Join(dir, "warm.wav")},
	}, nil); err != nil {
		t.Fatalf("warmup synthesis failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err := runExec(t, ctx, m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "BLOCK forever",
		Output: proto.Output{Path: filepath.Join(dir, "cancelled.wav")},
	}, nil)
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	if m.Running() {
		t.Fatal("helper should be killed after context cancellation")
	}

	// Next call must automatically respawn a fresh helper and succeed.
	res, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "Recovered speech",
		Output: proto.Output{Path: filepath.Join(dir, "ok.wav")},
	}, nil)
	if err != nil {
		t.Fatalf("recovery synthesis failed: %v", err)
	}
	if res.Frames != 24000 {
		t.Fatalf("unexpected recovery result: %+v", res)
	}

	recs := readRecords(t, rec)
	var helloPIDs []float64
	for _, r := range recs {
		if r["method"] == "hello" {
			helloPIDs = append(helloPIDs, r["pid"].(float64))
		}
	}
	if len(helloPIDs) != 2 || helloPIDs[0] == helloPIDs[1] {
		t.Fatalf("expected 2 distinct helper PIDs across restart, got %v", helloPIDs)
	}
}

func TestIdleAutoShutdownAndRestart(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "shutdown.pid")
	m, _ := fakeHelperManager(t, "", func(o *Options) {
		o.IdleTimeout = 150 * time.Millisecond
		o.ExtraEnv = append(o.ExtraEnv, "FAKE_NEUTTS_SHUTDOWN_MARKER="+marker)
	})

	out1 := filepath.Join(t.TempDir(), "one.wav")
	if _, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "First",
		Output: proto.Output{Path: out1},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if !m.Running() {
		t.Fatal("expected daemon running right after synthesis")
	}

	// Wait for idle timeout to trigger graceful shutdown.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !m.Running() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if m.Running() {
		t.Fatal("daemon did not shut down after IdleTimeout")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("expected graceful shutdown RPC marker file, got %v", err)
	}

	// Subsequent call lazily starts the helper again.
	out2 := filepath.Join(t.TempDir(), "two.wav")
	if _, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "Second",
		Output: proto.Output{Path: out2},
	}, nil); err != nil {
		t.Fatalf("lazy restart after idle shutdown failed: %v", err)
	}
}

func TestBusinessErrorKeepsDaemonAliveAndUnload(t *testing.T) {
	m, rec := fakeHelperManager(t, "", nil)
	dir := t.TempDir()

	_, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "FAIL_BAD_REQUEST",
		Output: proto.Output{Path: filepath.Join(dir, "fail.wav")},
	}, nil)
	var je *jobs.Error
	if !errors.As(err, &je) || je.Code != proto.CodeBadRequest {
		t.Fatalf("expected bad_request job error, got %v", err)
	}
	if !m.Running() {
		t.Fatal("daemon should stay alive after a request-level error")
	}
	if err := m.Unload(context.Background()); err != nil {
		t.Fatalf("unload failed: %v", err)
	}
	recs := readRecords(t, rec)
	hasUnload := slices.ContainsFunc(recs, func(r map[string]any) bool { return r["method"] == "unload" })
	if !hasUnload {
		t.Fatalf("unload RPC not recorded: %+v", recs)
	}
}

func TestMissingModelAndBinaryErrors(t *testing.T) {
	m, _ := fakeHelperManager(t, "", func(o *Options) {
		o.ModelPath = func(context.Context, string) (string, error) {
			return "", fmt.Errorf("missing: %w", core.ErrNotDownloaded)
		}
	})
	_, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "Hi",
		Output: proto.Output{Path: filepath.Join(t.TempDir(), "a.wav")},
	}, nil)
	var je *jobs.Error
	if !errors.As(err, &je) || je.Code != proto.CodeModelNotDownloaded {
		t.Fatalf("expected model_not_downloaded, got %v", err)
	}

	mMissing := New(Options{Bin: filepath.Join(t.TempDir(), "nonexistent-neutts")})
	defer mMissing.Close()
	if mMissing.Available() {
		t.Fatal("expected Available() == false for missing binary")
	}
	_, err = runExec(t, context.Background(), mMissing.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "Hi",
		Output: proto.Output{Path: filepath.Join(t.TempDir(), "b.wav")},
	}, nil)
	if !errors.As(err, &je) || je.Code != CodeUnavailable {
		t.Fatalf("expected %s, got %v", CodeUnavailable, err)
	}
}

func TestNormalizeLanguage(t *testing.T) {
	cases := map[string]string{
		"":           "",
		"auto":       "",
		"AUTO":       "",
		"en":         "en",
		"en-US":      "en",
		"en_GB":      "en",
		"English":    "en",
		"zh":         "zh",
		"zh-Hans":    "zh",
		"zh-CN":      "zh",
		"zh_TW":      "zh",
		"Chinese":    "zh",
		"Mandarin":   "zh",
		"中文":         "zh",
		"ja":         "ja",
		"ja-JP":      "ja",
		"Japanese":   "ja",
		"ko":         "ko",
		"ko-KR":      "ko",
		"Korean":     "ko",
		"fr":         "fr",
		"fr-FR":      "fr",
		"French":     "fr",
		"de":         "de",
		"de-DE":      "de",
		"German":     "de",
		"es":         "es",
		"es-MX":      "es",
		"Spanish":    "es",
		"pt":         "pt",
		"pt-BR":      "pt",
		"Portuguese": "pt",
		"it":         "it",
		"it-IT":      "it",
		"Italian":    "it",
		"ru":         "",
		"unknown":    "",
	}
	for in, want := range cases {
		if got := NormalizeLanguage(in); got != want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFindPriorityAndDataDir(t *testing.T) {
	root := t.TempDir()
	resDir := filepath.Join(root, "Resources")
	packagedDir := filepath.Join(resDir, "neutts")
	devDir := filepath.Join(resDir, runtime.GOOS+"-"+runtime.GOARCH, "neutts")
	envDir := filepath.Join(root, "override")
	for _, d := range []string{packagedDir, devDir, envDir, filepath.Join(packagedDir, DataDirName), filepath.Join(envDir, DataDirName)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	devBin := filepath.Join(devDir, BinName)
	packagedBin := filepath.Join(packagedDir, BinName)
	envBin := filepath.Join(envDir, BinName)

	// 1. Dev resources/<os>-<arch>/neutts/audiosmith-neutts when packaged absent.
	if err := os.WriteFile(devBin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvBin, "")
	if got := Find(resDir); got != devBin {
		t.Fatalf("dev fallback: got %q, want %q", got, devBin)
	}

	// 2. Packaged Contents/Resources/neutts/audiosmith-neutts beats dev.
	if err := os.WriteFile(packagedBin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	loc := Locate(resDir)
	if loc.Bin != packagedBin || loc.DataDir != filepath.Join(packagedDir, DataDirName) {
		t.Fatalf("packaged locate: %+v", loc)
	}

	// 3. AUDIOSMITH_NEUTTS_BIN beats everything.
	if err := os.WriteFile(envBin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvBin, envBin)
	loc = Locate(resDir)
	if loc.Bin != envBin || loc.DataDir != filepath.Join(envDir, DataDirName) {
		t.Fatalf("env locate: %+v", loc)
	}
	if !Available(resDir) {
		t.Error("expected Available == true")
	}
}

func TestWireSynthesizeResultMatchesHelperJSON(t *testing.T) {
	// Exact payload shape emitted by neutts-helper/main.cpp handle_synthesize
	// (RTF = audioSeconds / seconds = 3.0 / 0.12 = 25.0, consistent with the rest of AudioSmith).
	raw := `{"id":"2","result":{"output":"/tmp/out.wav","sampleRate":24000,"channels":1,"frames":72000,"audioSeconds":3.0,"seconds":0.12,"rtf":25.0,"compute":"neural_engine","cutShort":false,"words":[{"text":"你好","start":0.0,"end":0.42}]}}`
	var msg wireMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		t.Fatalf("unmarshal wireMessage: %v", err)
	}
	var res wireSynthesizeResult
	if err := json.Unmarshal(msg.Result, &res); err != nil {
		t.Fatalf("unmarshal wireSynthesizeResult: %v", err)
	}
	if res.Compute != "neural_engine" || res.CutShort || res.Frames != 72000 || res.RTF != 25.0 || len(res.Words) != 1 || res.Words[0].Text != "你好" {
		t.Fatalf("unexpected decoded result: %+v", res)
	}
}

func TestResolveLanguage(t *testing.T) {
	cases := []struct {
		raw, text, voice, want string
		wantOK                 bool
	}{
		// Explicit supported language always wins.
		{"en", "欢迎使用 AudioSmith。", "lin", "en", true},
		{"zh-Hans", "Hello world", "arthur", "zh", true},
		{"Spanish", "Hello world", "arthur", "es", true},
		// Explicit unsupported language fails instead of silently falling back to "en".
		{"ru", "Привет мир", "arthur", "ru", false},
		{"klingon", "Hello", "arthur", "klingon", false},
		// Auto-detect from script (including mixed Chinese + English).
		{"", "欢迎使用 AudioSmith。这段声音在你的 Mac 上生成，没有任何数据离开它。", "arthur", "zh", true},
		{"auto", "欢迎使用 AudioSmith。", "lin", "zh", true},
		{"", "こんにちは、AudioSmithです。", "arthur", "ja", true},
		{"", "안녕하세요, AudioSmith입니다.", "arthur", "ko", true},
		// Pure Latin text: English for CJK/English voices, voice's native language for European Latin voices.
		{"", "Welcome to AudioSmith on your Mac.", "arthur", "en", true},
		{"", "Welcome to AudioSmith on your Mac.", "lin", "en", true},
		{"", "Bonjour, bienvenue sur AudioSmith.", "camille", "fr", true},
		{"", "Hallo und willkommen.", "jonas", "de", true},
		{"", "Hola, bienvenido.", "javier", "es", true},
		{"", "Ciao a tutti.", "giulia", "it", true},
		{"", "Olá, bem-vindo.", "rafael", "pt", true},
	}
	for _, tc := range cases {
		got, ok := ResolveLanguage(tc.raw, tc.text, tc.voice)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("ResolveLanguage(%q, %q, %q) = (%q, %v), want (%q, %v)", tc.raw, tc.text, tc.voice, got, ok, tc.want, tc.wantOK)
		}
	}
}
