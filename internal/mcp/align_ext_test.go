package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
)

type musicAlignMCPFake struct {
	*musicMCPFake
	gotReq api.MusicRequest
	warn   string
}

func (f *musicAlignMCPFake) GenerateMusic(_ context.Context, req api.MusicRequest) (api.MusicResult, error) {
	f.gotReq = req
	res := api.MusicResult{
		TakeID:     "01JMCPMUSICALIGN",
		Model:      "ace-step-1.5-turbo-gguf",
		File:       f.wavPath,
		AudioURL:   "/api/takes/01JMCPMUSICALIGN/audio",
		Duration:   10.0,
		GenSeconds: 1.8,
		SampleRate: 48000,
	}
	if req.Align {
		if f.warn != "" {
			res.AlignWarning = f.warn
		} else {
			res.Aligned = true
			res.WordCount = 2
			res.Words = []core.Word{
				{Text: "Midnight", Start: 0.3, End: 0.8},
				{Text: "rain", Start: 0.9, End: 1.4},
			}
			if req.SubtitleFormat == "lrc" {
				res.Subtitle = "[00:00.30]Midnight rain\n"
			}
		}
	}
	return res, nil
}

func TestMCPGenerateMusicAlignCompanionAndLANSandbox(t *testing.T) {
	fb := newFake(t)
	wavPath := filepath.Join(t.TempDir(), "song.wav")
	if err := os.WriteFile(wavPath, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	mf := &musicAlignMCPFake{musicMCPFake: &musicMCPFake{fake: fb, wavPath: wavPath}}
	apiSrv := api.New(api.Options{Backend: mf, Sched: fb.sched, Bus: fb.bus, Version: "test"})
	mcpSrv := New(Options{API: apiSrv, Backend: mf, Version: "test"})
	apiSrv.MountMCP(mcpSrv.Handler())
	ts := httptest.NewServer(apiSrv.Handler())
	t.Cleanup(func() {
		ts.Close()
		apiSrv.Close(context.Background())
	})

	cs := connect(t, ts.URL, "claude-code", nil)

	// 1. Default off: align is false.
	r := call(t, cs, "generate_music", map[string]any{"prompt": "dream pop", "lyrics": "[Verse]\nMidnight rain", "output": "inline"})
	if r.IsError {
		t.Fatalf("default generate_music failed: %s", textOf(r))
	}
	if mf.gotReq.Align {
		t.Fatal("default generate_music should keep align: false")
	}

	// 2. Trusted local caller with subtitle_format: "lrc" + output: "file" writes companion .lrc beside WAV.
	r = call(t, cs, "generate_music", map[string]any{
		"prompt":          "dream pop",
		"lyrics":          "[Verse]\nMidnight rain",
		"subtitle_format": "lrc",
		"output":          "file",
		"filename":        "midnight.wav",
	})
	if r.IsError {
		t.Fatalf("aligned generate_music failed: %s", textOf(r))
	}
	var out musicOut
	if err := json.Unmarshal([]byte(textOf(r)), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Aligned || out.WordCount != 2 || len(out.Words) != 2 || !strings.Contains(out.Subtitle, "Midnight rain") {
		t.Fatalf("unexpected aligned musicOut: %+v", out)
	}
	if out.File == "" || out.SubtitleFile == "" || !strings.HasSuffix(out.SubtitleFile, ".lrc") {
		t.Fatalf("expected companion .lrc file, got file=%q subtitle_file=%q", out.File, out.SubtitleFile)
	}
	if data, err := os.ReadFile(out.SubtitleFile); err != nil || !strings.Contains(string(data), "Midnight rain") {
		t.Fatalf("companion .lrc missing or invalid: err=%v data=%q", err, string(data))
	}

	// 3. Invalid subtitle_format fails cleanly.
	r = call(t, cs, "generate_music", map[string]any{"prompt": "dream pop", "subtitle_format": "pdf"})
	if !r.IsError {
		t.Fatalf("invalid subtitle_format should fail, got %s", textOf(r))
	}

	// 4. Graceful degradation propagates align_warning without failing music audio.
	mf.warn = "model_not_downloaded: aligner missing"
	r = call(t, cs, "generate_music", map[string]any{"prompt": "dream pop", "lyrics": "Midnight rain", "align": true, "output": "inline"})
	if r.IsError {
		t.Fatalf("align warning must not fail generate_music: %s", textOf(r))
	}
	var warnOut musicOut
	json.Unmarshal([]byte(textOf(r)), &warnOut)
	if warnOut.Aligned || !strings.Contains(warnOut.AlignWarning, "model_not_downloaded") {
		t.Fatalf("expected align_warning, got %+v", warnOut)
	}
	mf.warn = ""

	// 5. LAN PIN caller: returns inline words/subtitle, NEVER leaks File or SubtitleFile, and rejects file mode.
	lan := lanSession(t, apiSrv)
	if r := call(t, lan, "generate_music", map[string]any{"prompt": "dream pop", "subtitle_format": "lrc", "output": "file"}); !r.IsError || !strings.HasPrefix(textOf(r), api.CodeUnauthorized+":") {
		t.Fatalf("LAN generate_music(file) must be unauthorized, got %s", textOf(r))
	}
	r = call(t, lan, "generate_music", map[string]any{"prompt": "dream pop", "lyrics": "[Verse]\nMidnight rain", "align": true, "subtitle_format": "lrc"})
	if r.IsError {
		t.Fatalf("LAN generate_music inline align failed: %s", textOf(r))
	}
	var lanOut musicOut
	json.Unmarshal([]byte(textOf(r)), &lanOut)
	if lanOut.File != "" || lanOut.SubtitleFile != "" {
		t.Fatalf("LAN generate_music leaked host path: %+v", lanOut)
	}
	if !lanOut.Aligned || lanOut.WordCount != 2 || !strings.Contains(lanOut.Subtitle, "Midnight rain") {
		t.Fatalf("LAN generate_music missing inline alignment: %+v", lanOut)
	}
}
