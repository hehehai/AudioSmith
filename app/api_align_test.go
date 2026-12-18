package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// fakeAlignExecutor implements stt.align for end-to-end tests over the real
// services.Align and services.Takes render pipeline.
type fakeAlignExecutor struct {
	calls atomic.Int32
	fail  atomic.Bool
}

func (a *fakeAlignExecutor) Run(_ context.Context, job jobs.Job, _ func(jobs.Progress), _ func(json.RawMessage)) (json.RawMessage, error) {
	a.calls.Add(1)
	if a.fail.Load() {
		return nil, &jobs.Error{Code: proto.CodeModelNotDownloaded, Message: "aligner model missing"}
	}
	var p proto.AlignParams
	if err := json.Unmarshal(job.Params, &p); err != nil {
		return nil, err
	}
	dur := 1.6
	if buf, _, err := wav.ReadFile(p.Audio); err == nil && buf.Seconds() > 0 {
		dur = buf.Seconds()
	}
	parts := strings.Fields(p.Text)
	if len(parts) == 0 {
		parts = []string{"word"}
	}
	step := dur / float64(len(parts))
	words := make([]proto.Word, len(parts))
	for i, w := range parts {
		words[i] = proto.Word{Text: w, Start: float64(i) * step, End: float64(i+1) * step}
	}
	return json.Marshal(proto.AlignResult{Model: p.Model, Words: words, AudioSeconds: dur, Seconds: 0.02})
}

func wireAlignEngine(e *studioEnv) *fakeAlignExecutor {
	al := &fakeAlignExecutor{}
	e.lib.useEngineFor(func(method string) jobs.Executor {
		if method == proto.MethodSTTAlign {
			return al
		}
		return e.fe.Executor(method)
	})
	return al
}

// TestAPIAlignEndToEnd exercises the full alignment, speech-with-timestamps,
// companion export, and standalone subtitle export pipeline through real app
// services, SQLite store, job scheduler, REST API, and MCP server.
func TestAPIAlignEndToEnd(t *testing.T) {
	e := newStudioEnv(t)
	al := wireAlignEngine(e)

	// 1. MCP generate_speech(align: true, subtitle_format: "srt", output: "file")
	var sp struct {
		TakeID       string      `json:"take_id"`
		File         string      `json:"file"`
		Aligned      bool        `json:"aligned"`
		WordCount    int         `json:"word_count"`
		Words        []core.Word `json:"words"`
		Subtitle     string      `json:"subtitle"`
		SubtitleFile string      `json:"subtitle_file"`
		AlignWarning string      `json:"align_warning"`
	}
	e.must(t, "generate_speech", map[string]any{
		"text":            "Hello aligned world. AudioSmith makes subtitles.",
		"output":          "file",
		"filename":        "intro",
		"align":           true,
		"subtitle_format": "srt",
	}, &sp)
	if sp.TakeID == "" || !sp.Aligned || sp.WordCount < 4 || len(sp.Words) != sp.WordCount {
		t.Fatalf("generate_speech align = %+v", sp)
	}
	if !strings.Contains(sp.Subtitle, "-->") || !strings.Contains(sp.Subtitle, "AudioSmith") {
		t.Fatalf("subtitle = %q", sp.Subtitle)
	}
	if filepath.Base(sp.File) != "intro.wav" || filepath.Base(sp.SubtitleFile) != "intro.srt" {
		t.Fatalf("files wav=%q srt=%q", sp.File, sp.SubtitleFile)
	}
	if data, err := os.ReadFile(sp.SubtitleFile); err != nil || !strings.Contains(string(data), "-->") {
		t.Fatalf("companion srt unreadable: %v %q", err, string(data))
	}
	callsAfterGen := al.calls.Load()
	if callsAfterGen != 1 {
		t.Fatalf("expected 1 stt.align call during render, got %d", callsAfterGen)
	}

	// 2. MCP list_takes & HTTP GET /v1/takes/{id} report aligned=true and word_count
	var takesOut struct {
		Takes []struct {
			ID        string `json:"take_id"`
			Aligned   bool   `json:"aligned"`
			WordCount int    `json:"word_count"`
		} `json:"takes"`
	}
	e.must(t, "list_takes", map[string]any{"take_id": sp.TakeID}, &takesOut)
	if len(takesOut.Takes) != 1 || !takesOut.Takes[0].Aligned || takesOut.Takes[0].WordCount != sp.WordCount {
		t.Fatalf("list_takes = %+v", takesOut)
	}
	status, raw := e.rest(t, "GET", "/v1/takes/"+sp.TakeID, nil)
	var tk api.TakeJSON
	json.Unmarshal(raw, &tk)
	if status != http.StatusOK || !tk.Aligned || tk.WordCount != sp.WordCount {
		t.Fatalf("GET /v1/takes/%s: %d %+v", sp.TakeID, status, tk)
	}

	// 3. MCP get_take_timestamps & HTTP GET /v1/takes/{id}/timestamps reuse stored words
	var tsOut struct {
		TakeID    string      `json:"take_id"`
		WordCount int         `json:"word_count"`
		Words     []core.Word `json:"words"`
		Formatted string      `json:"formatted"`
		File      string      `json:"file"`
	}
	e.must(t, "get_take_timestamps", map[string]any{
		"take_id": sp.TakeID,
		"format":  "vtt",
		"save":    true,
	}, &tsOut)
	if tsOut.WordCount != sp.WordCount || !strings.Contains(tsOut.Formatted, "WEBVTT") || filepath.Ext(tsOut.File) != ".vtt" {
		t.Fatalf("get_take_timestamps = %+v", tsOut)
	}
	if _, err := os.Stat(tsOut.File); err != nil {
		t.Fatalf("saved vtt missing: %v", err)
	}
	status, raw = e.rest(t, "GET", "/v1/takes/"+sp.TakeID+"/timestamps?format=lrc", nil)
	if status != http.StatusOK || !strings.Contains(string(raw), "[00:00.00]") {
		t.Fatalf("GET /v1/takes/%s/timestamps?format=lrc: %d %s", sp.TakeID, status, raw)
	}
	if al.calls.Load() != callsAfterGen {
		t.Fatalf("get_take_timestamps triggered unexpected align calls: %d -> %d", callsAfterGen, al.calls.Load())
	}

	// 4. MCP export_audio with also_save writes audio + all companion files & returns extra_files
	var exp api.ExportJSON
	e.must(t, "export_audio", map[string]any{
		"take_id":   sp.TakeID,
		"format":    "wav",
		"trim":      true,
		"filename":  "ep01",
		"also_save": []string{"srt", "vtt", "ass", "lrc", "json", "txt"},
	}, &exp)
	if len(exp.ExtraFiles) != 6 || len(exp.Files) != 7 {
		t.Fatalf("export_audio also_save: files=%v extra=%v", exp.Files, exp.ExtraFiles)
	}
	for _, p := range exp.Files {
		info, err := os.Stat(p)
		if err != nil || info.Size() == 0 {
			t.Fatalf("exported file missing/empty %s: %v", p, err)
		}
	}
	jsonBytes, _ := os.ReadFile(filepath.Join(e.out, "ep01.json"))
	if !strings.Contains(string(jsonBytes), `"words"`) || !strings.Contains(string(jsonBytes), `"segments"`) {
		t.Fatalf("companion json = %s", jsonBytes)
	}

	// 5. Standalone subtitle/timestamp exports via MCP export_audio & HTTP POST /v1/takes/{id}/export
	exp = api.ExportJSON{}
	e.must(t, "export_audio", map[string]any{"take_id": sp.TakeID, "format": "ass", "filename": "ep01-sub"}, &exp)
	if len(exp.Files) != 1 || filepath.Base(exp.Files[0]) != "ep01-sub.ass" {
		t.Fatalf("standalone ass export = %+v", exp)
	}
	if data, _ := os.ReadFile(exp.Files[0]); !strings.Contains(string(data), "[Events]") {
		t.Fatalf("ass content = %s", data)
	}

	status, raw = e.rest(t, "POST", "/v1/takes/"+sp.TakeID+"/export", map[string]any{"format": "timestamps_json", "filename": "ep01-ts"})
	exp = api.ExportJSON{}
	json.Unmarshal(raw, &exp)
	if status != http.StatusOK || len(exp.Files) != 1 || filepath.Base(exp.Files[0]) != "ep01-ts.json" {
		t.Fatalf("POST /v1/takes/%s/export timestamps_json: %d %s", sp.TakeID, status, raw)
	}

	// 6. MCP align_audio on a local WAV file and force re-align on take_id
	var alOut struct {
		TakeID    string `json:"take_id"`
		WordCount int    `json:"word_count"`
		Cached    bool   `json:"cached"`
		Formatted string `json:"formatted"`
		File      string `json:"file"`
	}
	e.must(t, "align_audio", map[string]any{
		"file":   sp.File,
		"text":   "Custom alignment transcript.",
		"format": "md",
		"save":   true,
	}, &alOut)
	if alOut.WordCount != 3 || !strings.Contains(alOut.Formatted, "Custom alignment transcript.") || filepath.Ext(alOut.File) != ".md" {
		t.Fatalf("align_audio(file) = %+v", alOut)
	}

	// Cached hit without force
	beforeCached := al.calls.Load()
	alOut = struct {
		TakeID    string `json:"take_id"`
		WordCount int    `json:"word_count"`
		Cached    bool   `json:"cached"`
		Formatted string `json:"formatted"`
		File      string `json:"file"`
	}{}
	e.must(t, "align_audio", map[string]any{"take_id": sp.TakeID}, &alOut)
	if !alOut.Cached || al.calls.Load() != beforeCached {
		t.Fatalf("align_audio(take_id) should hit cache: %+v calls=%d", alOut, al.calls.Load())
	}

	// Force re-run on take_id
	alOut = struct {
		TakeID    string `json:"take_id"`
		WordCount int    `json:"word_count"`
		Cached    bool   `json:"cached"`
		Formatted string `json:"formatted"`
		File      string `json:"file"`
	}{}
	e.must(t, "align_audio", map[string]any{"take_id": sp.TakeID, "force": true}, &alOut)
	if alOut.Cached || al.calls.Load() != beforeCached+1 {
		t.Fatalf("align_audio(force) should re-run: %+v calls=%d", alOut, al.calls.Load())
	}

	// 7. HTTP POST /v1/audio/speech with align: true -> headers -> GET /v1/takes/{id}/timestamps
	req, _ := http.NewRequest("POST", e.ts.URL+"/v1/audio/speech", strings.NewReader(`{"model":"tts-1","voice":"alloy","input":"Speech HTTP align test.","align":true}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	audio, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	httpTakeID := resp.Header.Get("X-AudioSmith-Take-Id")
	if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(audio, []byte("RIFF")) || httpTakeID == "" {
		t.Fatalf("POST /v1/audio/speech align: status=%d take=%q bytes=%d", resp.StatusCode, httpTakeID, len(audio))
	}
	if resp.Header.Get("X-AudioSmith-Aligned") != "true" || resp.Header.Get("X-AudioSmith-Word-Count") != "4" {
		t.Fatalf("speech align headers: aligned=%q words=%q", resp.Header.Get("X-AudioSmith-Aligned"), resp.Header.Get("X-AudioSmith-Word-Count"))
	}
	status, raw = e.rest(t, "GET", "/v1/takes/"+httpTakeID+"/timestamps?format=srt", nil)
	if status != http.StatusOK || !strings.Contains(string(raw), "Speech HTTP align test.") {
		t.Fatalf("GET timestamps after HTTP speech: %d %s", status, raw)
	}

	// 8. HTTP POST /v1/audio/align multipart upload
	var mb bytes.Buffer
	mw := multipart.NewWriter(&mb)
	fw, _ := mw.CreateFormFile("file", "upload.wav")
	fw.Write(audio)
	mw.WriteField("text", "Speech HTTP align test.")
	mw.WriteField("response_format", "vtt")
	mw.Close()
	req, _ = http.NewRequest("POST", e.ts.URL+"/v1/audio/align", &mb)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	vtt, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(vtt), "WEBVTT") {
		t.Fatalf("multipart /v1/audio/align: %d %s", resp.StatusCode, vtt)
	}

	// 9. Resilience: when stt.align fails during generate_speech(align:true),
	// audio still succeeds and align_warning is returned.
	al.fail.Store(true)
	spFail := struct {
		TakeID       string `json:"take_id"`
		File         string `json:"file"`
		Aligned      bool   `json:"aligned"`
		AlignWarning string `json:"align_warning"`
	}{}
	e.must(t, "generate_speech", map[string]any{
		"text":   "Audio still saves on align failure.",
		"output": "file",
		"align":  true,
	}, &spFail)
	if spFail.TakeID == "" || spFail.File == "" || spFail.Aligned || spFail.AlignWarning == "" {
		t.Fatalf("expected non-fatal align_warning, got %+v", spFail)
	}
}
