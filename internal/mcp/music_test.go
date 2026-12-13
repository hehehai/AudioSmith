package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/hehehai/AudioSmith/internal/api"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type musicMCPFake struct {
	*fake
	wavPath string
}

func (f *musicMCPFake) GenerateMusic(_ context.Context, req api.MusicRequest) (api.MusicResult, error) {
	return api.MusicResult{
		TakeID:     "01JMCPMUSIC",
		Model:      "ace-music-v1-flash-local",
		File:       f.wavPath,
		AudioURL:   "/api/takes/01JMCPMUSIC/audio",
		Duration:   12.34,
		GenSeconds: 2.5,
		SampleRate: 48000,
		BPM:        120,
		Key:        "D minor",
		Credit:     "ACE Music (https://acemusic.ai)",
	}, nil
}

func (f *musicMCPFake) MusicModels(_ context.Context) ([]api.MusicModelJSON, error) {
	return []api.MusicModelJSON{{ID: "ace-music-v1-flash-local", Label: "ACE-Music V1 Flash (Local)"}}, nil
}

func TestGenerateMusicTool(t *testing.T) {
	fb := newFake(t)
	wavPath := filepath.Join(t.TempDir(), "src.wav")
	if err := os.WriteFile(wavPath, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	mf := &musicMCPFake{fake: fb, wavPath: wavPath}
	apiSrv := api.New(api.Options{Backend: mf, Sched: fb.sched, Bus: fb.bus, Version: "test"})
	mcpSrv := New(Options{API: apiSrv, Backend: mf, Version: "test"})
	apiSrv.MountMCP(mcpSrv.Handler())
	ts := httptest.NewServer(apiSrv.Handler())
	t.Cleanup(ts.Close)

	cs := connect(t, ts.URL, "claude-code", nil)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{
		Name: "generate_music",
		Arguments: map[string]any{
			"prompt":       "Lo-Fi rain piano",
			"instrumental": true,
			"duration":     15,
			"output":       "file",
			"filename":     "rain.wav",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("CallTool generate_music: err=%v res=%+v", err, res)
	}
	var out musicOut
	if err := json.Unmarshal([]byte(res.Content[0].(*sdk.TextContent).Text), &out); err != nil {
		t.Fatal(err)
	}
	if out.TakeID != "01JMCPMUSIC" || out.AudioURL != "/api/takes/01JMCPMUSIC/audio" || out.Credit != "ACE Music (https://acemusic.ai)" {
		t.Fatalf("musicOut = %+v", out)
	}
	if out.File == "" {
		t.Fatal("expected output file path in file mode")
	}
	if _, err := os.Stat(out.File); err != nil {
		t.Fatalf("written file missing: %v", err)
	}
}
