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
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type musicMCPFake struct {
	*fake
	wavPath    string
	gotPolish  api.MusicPolishRequest
	gotWriting api.MusicWritingRequest
	gotStyleQ  api.MusicStyleQuery
}

func (f *musicMCPFake) GenerateMusic(_ context.Context, req api.MusicRequest) (api.MusicResult, error) {
	return api.MusicResult{
		TakeID:     "01JMCPMUSIC",
		Model:      "ace-music-v1-flash-mlx",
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
	return []api.MusicModelJSON{
		{ID: "ace-step-1.5-turbo-gguf", Label: "ACE-Step 1.5 Turbo (GGUF)", DisplayName: "ACE-Step 1.5 Turbo", Downloaded: true, Ready: true, Recommended: true, MaxDuration: 240},
		{ID: "ace-music-v1-flash-mlx", Label: "ACE-Music V1 Flash (MLX)", DisplayName: "ACE-Music Flash", Downloaded: false, Ready: false, MaxDuration: 30, AttributionText: "ACE Music"},
	}, nil
}

func (f *musicMCPFake) MusicStyles(_ context.Context, q api.MusicStyleQuery) ([]api.MusicStyleJSON, error) {
	f.gotStyleQ = q
	all := []api.MusicStyleJSON{
		{ID: "lofi", Name: "Lo-fi guitar BGM", Prompt: "Warm lo-fi guitar", Instrumental: true, BPM: 82, Tags: []string{"Study", "Lo-fi"}, Starred: true},
		{ID: "pop", Name: "Acoustic pop vocal", Prompt: "Gentle acoustic pop", Instrumental: false, BPM: 78, Tags: []string{"Evening", "Pop"}},
	}
	var out []api.MusicStyleJSON
	for _, s := range all {
		if q.Instrumental != nil && s.Instrumental != *q.Instrumental {
			continue
		}
		if q.Search != "" && !strings.Contains(strings.ToLower(s.ID+" "+s.Name+" "+s.Prompt), strings.ToLower(q.Search)) {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

func (f *musicMCPFake) PolishMusic(_ context.Context, req api.MusicPolishRequest) (api.MusicPolishResult, error) {
	f.gotPolish = req
	res := api.MusicPolishResult{
		SourceTakeID:   req.TakeID,
		Preset:         req.Preset,
		Normalized:     req.Normalize,
		File:           f.wavPath,
		BeforeLUFS:     -19.45,
		BeforeTruePeak: -2.1,
		AfterLUFS:      -16.02,
		AfterTruePeak:  -1.5,
		Duration:       12.34,
		Credit:         "ACE Music (https://acemusic.ai)",
	}
	if req.TakeID != "" && (req.Save == nil || *req.Save) {
		res.TakeID = "01JMCPPOLISHED"
		res.AudioURL = "/api/takes/01JMCPPOLISHED/audio"
	}
	return res, nil
}

func (f *musicMCPFake) AssistMusicWriting(_ context.Context, req api.MusicWritingRequest) (api.MusicWritingResult, error) {
	f.gotWriting = req
	return api.MusicWritingResult{
		Mode:  req.Mode,
		Text:  "[Verse]\nRain on the windowpane\n[Chorus]\nStay with me tonight",
		Model: "qwen3-4b-4bit",
	}, nil
}

func serveMusicMCP(t *testing.T) (*musicMCPFake, *Server, *sdk.ClientSession) {
	t.Helper()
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
	return mf, mcpSrv, connect(t, ts.URL, "claude-code", nil)
}

func TestGenerateMusicTool(t *testing.T) {
	_, _, cs := serveMusicMCP(t)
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

func TestMusicToolsMCP(t *testing.T) {
	mf, mcpSrv, cs := serveMusicMCP(t)

	// 1. list_music_models
	res := call(t, cs, "list_music_models", nil)
	if res.IsError {
		t.Fatalf("list_music_models error: %s", textOf(res))
	}
	var modelsOut struct {
		Count  int                  `json:"count"`
		Models []api.MusicModelJSON `json:"models"`
	}
	if err := json.Unmarshal([]byte(textOf(res)), &modelsOut); err != nil {
		t.Fatal(err)
	}
	if modelsOut.Count != 2 || modelsOut.Models[0].MaxDuration != 240 || !modelsOut.Models[0].Recommended {
		t.Fatalf("list_music_models = %+v", modelsOut)
	}

	// 2. list_music_styles with filter
	res = call(t, cs, "list_music_styles", map[string]any{"search": "lofi", "instrumental": true})
	if res.IsError {
		t.Fatalf("list_music_styles error: %s", textOf(res))
	}
	var stylesOut struct {
		Count  int                  `json:"count"`
		Styles []api.MusicStyleJSON `json:"styles"`
	}
	if err := json.Unmarshal([]byte(textOf(res)), &stylesOut); err != nil {
		t.Fatal(err)
	}
	if stylesOut.Count != 1 || stylesOut.Styles[0].ID != "lofi" || !stylesOut.Styles[0].Starred {
		t.Fatalf("list_music_styles = %+v", stylesOut)
	}

	// 3. polish_music by take_id
	res = call(t, cs, "polish_music", map[string]any{
		"take_id":   "01JMCPMUSIC",
		"preset":    "standard",
		"normalize": true,
		"filename":  "polished.wav",
	})
	if res.IsError {
		t.Fatalf("polish_music(take_id) error: %s", textOf(res))
	}
	var pout polishMusicOut
	if err := json.Unmarshal([]byte(textOf(res)), &pout); err != nil {
		t.Fatal(err)
	}
	if pout.TakeID != "01JMCPPOLISHED" || pout.BeforeLUFS != -19.45 || pout.AfterLUFS != -16.02 || !pout.Normalized || pout.AudioURL == "" {
		t.Fatalf("polishMusicOut = %+v", pout)
	}
	if _, err := os.Stat(pout.File); err != nil {
		t.Fatalf("polished file missing: %v", err)
	}

	// 4. polish_music by sandbox filename
	sandboxWAV := filepath.Join(mcpSrv.Sandbox(), "clip.wav")
	if err := os.MkdirAll(mcpSrv.Sandbox(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sandboxWAV, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	res = call(t, cs, "polish_music", map[string]any{"path": "clip.wav", "preset": "vocals"})
	if res.IsError {
		t.Fatalf("polish_music(sandbox path) error: %s", textOf(res))
	}
	if mf.gotPolish.Path == "" || mf.gotPolish.Preset != "vocals" {
		t.Fatalf("backend got polish req %+v", mf.gotPolish)
	}

	// 5. polish_music rejects path outside sandbox
	res = call(t, cs, "polish_music", map[string]any{"path": mf.wavPath})
	if !res.IsError || !strings.HasPrefix(textOf(res), api.CodePathNotAllowed+":") {
		t.Fatalf("expected path_not_allowed for outside sandbox, got: %s", textOf(res))
	}

	// 6. assist_music_writing
	res = call(t, cs, "assist_music_writing", map[string]any{
		"mode":     "write_lyrics",
		"idea":     "rainy night",
		"prompt":   "Acoustic ballad",
		"language": "en",
	})
	if res.IsError {
		t.Fatalf("assist_music_writing error: %s", textOf(res))
	}
	var wout api.MusicWritingResult
	if err := json.Unmarshal([]byte(textOf(res)), &wout); err != nil {
		t.Fatal(err)
	}
	if wout.Mode != "write_lyrics" || !strings.Contains(wout.Text, "[Verse]") || wout.Model != "qwen3-4b-4bit" {
		t.Fatalf("assist_music_writing = %+v", wout)
	}
}
