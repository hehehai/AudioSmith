package neutts

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// TestReviewHelperProcess is a secondary fake daemon for edge-case lifecycle,
// error mapping, streaming backpressure, and handshake-close tests.
func TestReviewHelperProcess(t *testing.T) {
	if os.Getenv("FAKE_NEUTTS_REVIEW") != "1" {
		return
	}
	mode := os.Getenv("FAKE_NEUTTS_REVIEW_MODE")
	recFile := os.Getenv("FAKE_NEUTTS_REVIEW_RECORD")
	writeLine := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			os.Exit(2)
		}
		_, _ = os.Stdout.Write(append(b, '\n'))
	}
	record := func(v any) {
		if recFile == "" {
			return
		}
		f, err := os.OpenFile(recFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		defer f.Close()
		b, _ := json.Marshal(v)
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
			if mode == "hang_hello" {
				time.Sleep(30 * time.Second)
				return
			}
			writeLine(map[string]any{
				"id": req.ID,
				"result": HelloResult{
					Version:          "0.1.0-review",
					SampleRate:       24000,
					TelemetryEnabled: false,
					TelemetryURL:     "",
				},
			})
		case methodSynthesize:
			var p synthesizeParams
			_ = json.Unmarshal(req.Params, &p)
			record(p)

			switch {
			case mode == "flood_chunks":
				payload := base64.StdEncoding.EncodeToString(make([]byte, 64))
				for i := 0; i < 200; i++ {
					writeLine(map[string]any{
						"event": "chunk", "id": req.ID,
						"pcm16le": payload, "sampleRate": 24000, "channels": 1,
					})
				}
				time.Sleep(30 * time.Second)
				return
			case mode == "block_synth":
				time.Sleep(30 * time.Second)
				return
			case strings.HasPrefix(p.Text, "ERR:"):
				code := strings.TrimPrefix(p.Text, "ERR:")
				if code == "null_id" {
					writeLine(map[string]any{
						"id":    nil,
						"error": map[string]any{"code": "invalid_json", "message": "malformed json"},
					})
					continue
				}
				writeLine(map[string]any{
					"id":    req.ID,
					"error": map[string]any{"code": code, "message": "boom " + code},
				})
				continue
			}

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
					CutShort:     mode == "cut_short",
				},
			})
		case methodShutdown:
			writeLine(map[string]any{"id": req.ID, "result": map[string]any{}})
			os.Exit(0)
		}
	}
	os.Exit(0)
}

func reviewHelperManager(t *testing.T, mode string, extra func(*Options)) (*Manager, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rec := filepath.Join(dir, "rec.jsonl")
	dataDir := filepath.Join(dir, "neutts-data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Bin:       exe,
		DataDir:   dataDir,
		CacheDir:  filepath.Join(dir, "cache"),
		ExtraArgs: []string{"-test.run=^TestReviewHelperProcess$"},
		ExtraEnv: []string{
			"FAKE_NEUTTS_REVIEW=1",
			"FAKE_NEUTTS_REVIEW_MODE=" + mode,
			"FAKE_NEUTTS_REVIEW_RECORD=" + rec,
		},
		ModelPath: func(context.Context, string) (string, error) {
			return filepath.Join(dir, "model"), nil
		},
		IdleTimeout:  30 * time.Second,
		HelloTimeout: 10 * time.Second,
	}
	if extra != nil {
		extra(&opts)
	}
	m := New(opts)
	t.Cleanup(func() { _ = m.Close() })
	return m, rec
}

func TestMapWireErrorAndNullIDError(t *testing.T) {
	m, _ := reviewHelperManager(t, "", nil)
	dir := t.TempDir()
	cases := []struct {
		wire string
		want string
	}{
		{"invalid_arg", proto.CodeBadRequest},
		{"voice_error", proto.CodeBadRequest},
		{"unsupported_language", proto.CodeUnsupported},
		{"model_error", proto.CodeModelLoadFailed},
		{"synth_error", proto.CodeInternal},
		{"io_error", proto.CodeInternal},
		{"null_id", proto.CodeInternal},
	}
	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, err := runExec(t, ctx, m.Executor(), proto.SynthesizeParams{
			Model:  "actnowai/NeuTTS-Mini-1",
			Text:   "ERR:" + tc.wire,
			Output: proto.Output{Path: filepath.Join(dir, tc.wire+".wav")},
		}, nil)
		cancel()
		var je *jobs.Error
		if !errors.As(err, &je) || je.Code != tc.want {
			t.Errorf("wire %q: got err=%v, want jobs.Error code %q", tc.wire, err, tc.want)
		}
	}
}

func TestCloseDuringHelloHandshakeDoesNotBlock(t *testing.T) {
	m, _ := reviewHelperManager(t, "hang_hello", nil)
	dir := t.TempDir()
	errCh := make(chan error, 1)
	go func() {
		_, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
			Model:  "actnowai/NeuTTS-Mini-1",
			Text:   "hello",
			Output: proto.Output{Path: filepath.Join(dir, "out.wav")},
		}, nil)
		errCh <- err
	}()

	time.Sleep(100 * time.Millisecond)
	t0 := time.Now()
	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	elapsed := time.Since(t0)
	if elapsed > 3*time.Second {
		t.Fatalf("Close blocked for %v during hello handshake (expected prompt cancel)", elapsed)
	}
	select {
	case err := <-errCh:
		var je *jobs.Error
		if !errors.As(err, &je) || je.Code != CodeUnavailable {
			t.Fatalf("expected CodeUnavailable after Close, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Synthesize did not unblock after Close")
	}
}

func TestQueuedCallerHonorsContextCancel(t *testing.T) {
	m, _ := reviewHelperManager(t, "block_synth", nil)
	dir := t.TempDir()

	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	done1 := make(chan error, 1)
	go func() {
		_, err := runExec(t, ctx1, m.Executor(), proto.SynthesizeParams{
			Model:  "actnowai/NeuTTS-Mini-1",
			Text:   "first",
			Output: proto.Output{Path: filepath.Join(dir, "1.wav")},
		}, nil)
		done1 <- err
	}()

	// Wait until call 1 has acquired opSem and started the helper.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if m.Running() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !m.Running() {
		t.Fatal("first call did not start helper")
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel2()
	t0 := time.Now()
	_, err2 := runExec(t, ctx2, m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "second",
		Output: proto.Output{Path: filepath.Join(dir, "2.wav")},
	}, nil)
	if !errors.Is(err2, context.DeadlineExceeded) {
		t.Fatalf("queued call: got %v, want DeadlineExceeded", err2)
	}
	if d := time.Since(t0); d > 2*time.Second {
		t.Fatalf("queued call waited too long (%v) instead of honoring ctx.Done()", d)
	}
	cancel1()
	<-done1
}

func TestStreamingCancelNoGoroutineLeak(t *testing.T) {
	m, _ := reviewHelperManager(t, "flood_chunks", nil)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gotChunk := 0
	_, err := runExec(t, ctx, m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "stream flood",
		Stream: true,
		Output: proto.Output{Path: filepath.Join(dir, "stream.wav")},
	}, func(proto.ChunkParams) {
		gotChunk++
		if gotChunk == 2 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if m.Running() {
		t.Fatal("helper should be terminated after stream cancel")
	}
}

func TestRefLanguageInferenceAndNonWAVTranscode(t *testing.T) {
	dir := t.TempDir()
	fakeBinDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(fakeBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Fake afconvert that writes a minimal RIFF/WAVE header to its last argument.
	fakeAfconvert := filepath.Join(fakeBinDir, "afconvert")
	script := "#!/bin/sh\nfor last; do :; done\nprintf 'RIFF\\044\\000\\000\\000WAVEfmt ' > \"$last\"\n"
	if err := os.WriteFile(fakeAfconvert, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	m, rec := reviewHelperManager(t, "", nil)
	nonWav := filepath.Join(dir, "ref.ogg")
	if err := os.WriteFile(nonWav, []byte("OggS\x00\x02not-a-wav-file"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:    "actnowai/NeuTTS-Mini-1",
		RefAudio: nonWav,
		RefText:  "这是一段中文参考音频。",
		Language: "en",
		Text:     "Hello in English.",
		Output:   proto.Output{Path: filepath.Join(dir, "out.wav")},
	}, nil)
	if err != nil {
		t.Fatalf("cross-lingual non-wav clone failed: %v", err)
	}

	recs := readRecords(t, rec)
	if len(recs) == 0 {
		t.Fatal("no synthesize record written")
	}
	last := recs[len(recs)-1]
	if last["refLanguage"] != "zh" || last["language"] != "en" {
		t.Fatalf("expected refLanguage=zh, language=en; got %+v", last)
	}
	tmpWAV, _ := last["refAudio"].(string)
	if tmpWAV == "" || tmpWAV == nonWav {
		t.Fatalf("expected transcoded temp WAV path, got %q", tmpWAV)
	}
	if _, err := os.Stat(tmpWAV); !os.IsNotExist(err) {
		t.Fatalf("expected temp WAV %q to be removed after synthesis, stat err=%v", tmpWAV, err)
	}

	// Failed transcode must return proto.CodeBadRequest.
	failScript := "#!/bin/sh\necho bad audio >&2\nexit 1\n"
	if err := os.WriteFile(fakeAfconvert, []byte(failScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBinDir) // hide host ffmpeg too
	_, err = runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:    "actnowai/NeuTTS-Mini-1",
		RefAudio: nonWav,
		RefText:  "Hello",
		Text:     "Hello",
		Output:   proto.Output{Path: filepath.Join(dir, "fail.wav")},
	}, nil)
	var je *jobs.Error
	if !errors.As(err, &je) || je.Code != proto.CodeBadRequest {
		t.Fatalf("expected CodeBadRequest on transcode failure, got %v", err)
	}
}

func TestUnsupportedExplicitLanguageRejected(t *testing.T) {
	m, _ := reviewHelperManager(t, "", nil)
	_, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:    "actnowai/NeuTTS-Mini-1",
		Language: "ru",
		Text:     "Привет мир",
		Output:   proto.Output{Path: filepath.Join(t.TempDir(), "ru.wav")},
	}, nil)
	var je *jobs.Error
	if !errors.As(err, &je) || je.Code != proto.CodeUnsupported {
		t.Fatalf("expected CodeUnsupported for explicit ru, got %v", err)
	}
	if m.Running() {
		t.Fatal("helper should not even start for unsupported explicit language")
	}
}

func TestStreamGatedByChunkAndCutShortLogged(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	m, rec := reviewHelperManager(t, "cut_short", func(o *Options) {
		o.Logf = func(format string, args ...any) {
			mu.Lock()
			logs = append(logs, format)
			mu.Unlock()
		}
	})
	_, err := runExec(t, context.Background(), m.Executor(), proto.SynthesizeParams{
		Model:  "actnowai/NeuTTS-Mini-1",
		Text:   "Hello",
		Stream: true, // chunk callback is nil below -> helper must receive stream=false
		Output: proto.Output{Path: filepath.Join(t.TempDir(), "out.wav")},
	}, nil)
	if err != nil {
		t.Fatalf("synth failed: %v", err)
	}
	recs := readRecords(t, rec)
	if recs[0]["stream"] != false {
		t.Fatalf("expected stream=false when chunk callback is nil, got %+v", recs[0]["stream"])
	}
	mu.Lock()
	loggedCutShort := false
	for _, l := range logs {
		if strings.Contains(l, "cut short") {
			loggedCutShort = true
		}
	}
	mu.Unlock()
	if !loggedCutShort {
		t.Fatalf("expected cutShort warning in logs, got %v", logs)
	}
}

func TestVoiceCacheLRUPrune(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	mk := func(name string, size int, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		ts := now.Add(-age)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
		return p
	}
	oldest := mk("a.mtv", 60, 3*time.Hour)
	middle := mk("b.mtv", 60, 2*time.Hour)
	newest := mk("c.mtv", 60, 1*time.Hour)
	keep := mk("notes.txt", 200, 4*time.Hour)

	pruneVoiceCache(dir, 120)
	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Fatalf("oldest .mtv should have been pruned")
	}
	for _, p := range []string{middle, newest, keep} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected %s to remain: %v", p, err)
		}
	}
}

func TestStderrSlidingBuffer(t *testing.T) {
	p := &helperProc{}
	p.appendStderr(strings.Repeat("A", 5000))
	p.appendStderr("FINAL_FATAL_LINE\n")
	hint := p.stderrHint()
	if !strings.Contains(hint, "FINAL_FATAL_LINE") {
		t.Fatalf("expected sliding stderr buffer to retain tail, got %q", hint)
	}
}

func TestFindBundleAndExecutableBitsAndHelloInfoDone(t *testing.T) {
	if !isBundleExecutable("/Applications/AudioSmith.app/Contents/MacOS/AudioSmith") {
		t.Error("expected .app/Contents/MacOS path to be detected as bundle")
	}
	if isBundleExecutable("/Users/dev/AudioSmith/app/audiosmith") {
		t.Error("dev binary should not be detected as bundle")
	}
	dir := t.TempDir()
	nonExec := filepath.Join(dir, BinName)
	if err := os.WriteFile(nonExec, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := existingFile(nonExec); got != "" {
		t.Fatalf("expected non-executable file to be rejected, got %q", got)
	}
	if got := existingFile(dir); got != "" {
		t.Fatalf("expected directory to be rejected, got %q", got)
	}

	// HelloInfo must return false once p.done is closed.
	done := make(chan struct{})
	close(done)
	m := New(Options{})
	m.proc = &helperProc{done: done, hello: HelloResult{Version: "1.0"}}
	if _, ok := m.HelloInfo(); ok {
		t.Fatal("HelloInfo should return false when p.done is closed")
	}
}
