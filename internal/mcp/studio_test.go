package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// TestStudioToolsBasics: over a backend without the app's modules, the
// module tools answer unsupported; get_job follows a queue job to its
// file (wait_seconds); delete_item needs confirm; export_transcript
// checks its id. The app's own tests (api_studio_test.go) run the
// modules for real.
func TestStudioToolsBasics(t *testing.T) {
	f := newFake(t)
	_, _, ts := serve(t, f)
	cs := connect(t, ts.URL, "claude-code", nil)

	for _, name := range []string{"list_projects", "list_workflows", "list_batch", "search_voices"} {
		res := call(t, cs, name, nil)
		if !res.IsError || !strings.HasPrefix(textOf(res), api.CodeUnsupported+":") {
			t.Errorf("%s: %s", name, textOf(res))
		}
	}
	res := call(t, cs, "delete_item", map[string]any{"kind": "take", "id": "t1"})
	if !res.IsError || !strings.HasPrefix(textOf(res), api.CodeConfirmRequired+":") {
		t.Fatalf("delete without confirm: %s", textOf(res))
	}
	res = call(t, cs, "delete_item", map[string]any{"kind": "take", "id": "t1", "confirm": true})
	if res.IsError || !strings.Contains(textOf(res), `"deleted": true`) {
		t.Fatalf("delete: %s", textOf(res))
	}
	res = call(t, cs, "delete_item", map[string]any{"kind": "nothing", "id": "x", "confirm": true})
	if !res.IsError || !strings.HasPrefix(textOf(res), api.CodeInvalid+":") {
		t.Fatalf("delete kind: %s", textOf(res))
	}

	// A take's job, followed by get_job to its file.
	res = call(t, cs, "generate_speech", map[string]any{"text": "A job to follow.", "output": "file"})
	if res.IsError {
		t.Fatal(textOf(res))
	}
	f.mu.Lock()
	var take string
	for id := range f.takes {
		take = id
	}
	f.mu.Unlock()
	js, _ := f.sched.List(t.Context(), jobs.Filter{Owner: "take:" + take, States: []jobs.State{jobs.StateSucceeded}})
	if len(js) != 1 {
		t.Fatalf("jobs %v", js)
	}
	res = call(t, cs, "get_job", map[string]any{"job_id": js[0].ID, "wait_seconds": 5})
	var j jobOut
	json.Unmarshal([]byte(textOf(res)), &j)
	if res.IsError || !j.Done || j.State != "succeeded" || len(j.Files) != 1 || !strings.HasSuffix(j.Files[0], take+".wav") {
		t.Fatalf("get_job: %s", textOf(res))
	}
	res = call(t, cs, "get_job", map[string]any{"job_id": "nope"})
	if !res.IsError || !strings.HasPrefix(textOf(res), api.CodeNotFound+":") {
		t.Fatalf("missing job: %s", textOf(res))
	}
	res = call(t, cs, "cancel_job", map[string]any{"job_id": "longform:x"})
	if !res.IsError || !strings.HasPrefix(textOf(res), api.CodeUnsupported+":") {
		t.Fatalf("group job without studio: %s", textOf(res))
	}
	res = call(t, cs, "export_transcript", map[string]any{"transcript_id": "missing"})
	if !res.IsError || !strings.HasPrefix(textOf(res), api.CodeNotFound+":") {
		t.Fatalf("export_transcript: %s", textOf(res))
	}
}

func TestListTakesKindAndMusicMeta(t *testing.T) {
	f := newFake(t)
	now := time.Now()
	f.mu.Lock()
	f.takes["sp1"] = core.Take{ID: "sp1", File: "sp1.wav", CreatedAt: now.Add(-time.Minute), Text: "Hello speech", Model: "kokoro", Origin: core.TakeStudio, AudioSeconds: 2.5}
	f.takes["mu1"] = core.Take{
		ID: "mu1", File: "mu1.wav", CreatedAt: now, Text: "Rainy lo-fi", Model: "repo/ace",
		Origin: core.TakeMusic, AudioSeconds: 30, Credit: "ACE Music",
		Music: &core.TakeMusicMeta{
			ModelID: "ace-step-1.5-turbo-gguf", Prompt: "Rainy lo-fi guitar", Lyrics: "[Verse]\nSoft rain",
			Instrumental: false, BPM: 84, Key: "C major", TimeSignature: "4/4",
		},
	}
	f.mu.Unlock()
	_, _, ts := serve(t, f)
	cs := connect(t, ts.URL, "claude-code", nil)

	// kind=music returns only music takes with metadata
	res := call(t, cs, "list_takes", map[string]any{"kind": "music"})
	if res.IsError {
		t.Fatalf("list_takes(music): %s", textOf(res))
	}
	var out struct {
		Count int       `json:"count"`
		Takes []takeOut `json:"takes"`
	}
	if err := json.Unmarshal([]byte(textOf(res)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 1 || out.Takes[0].ID != "mu1" || out.Takes[0].Kind != "music" || out.Takes[0].Prompt != "Rainy lo-fi guitar" || out.Takes[0].BPM != 84 || out.Takes[0].Key != "C major" || out.Takes[0].Credit != "ACE Music" || out.Takes[0].Model != "ace-step-1.5-turbo-gguf" {
		t.Fatalf("music takes = %+v", out)
	}

	// kind=speech returns only speech takes
	res = call(t, cs, "list_takes", map[string]any{"kind": "speech"})
	if res.IsError {
		t.Fatalf("list_takes(speech): %s", textOf(res))
	}
	out = struct {
		Count int       `json:"count"`
		Takes []takeOut `json:"takes"`
	}{}
	if err := json.Unmarshal([]byte(textOf(res)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 1 || out.Takes[0].ID != "sp1" || out.Takes[0].Kind != "speech" {
		t.Fatalf("speech takes = %+v", out)
	}

	// invalid kind rejected
	res = call(t, cs, "list_takes", map[string]any{"kind": "video"})
	if !res.IsError || !strings.HasPrefix(textOf(res), api.CodeInvalid+":") {
		t.Fatalf("invalid kind: %s", textOf(res))
	}
}
