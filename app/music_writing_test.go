package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/llm"
)

func TestMusicWriterPreview(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	tt.Resize(610, 570)
	a.navigate("/music")
	a.musicPrompt = "Piano"
	a.musicLyrics = "雨の日  \n"
	a.musicLang = "ja"
	before := a.composition()
	engine := a.localLLMEntry()
	a.setLocal(engine, hub.Local{State: hub.Downloaded}, nil)
	var requests []llm.GenerateParams
	a.localLLMHook = func(_ context.Context, method string, params any, _ func(string, json.RawMessage)) (json.RawMessage, error) {
		q := params.(llm.GenerateParams)
		if q.Model != engine.Repo || method != llm.MethodGenerate {
			t.Fatal("unexpected model or method")
		}
		requests = append(requests, q)
		return json.RawMessage(`{"text":"[Verse]\n街の音","finishReason":"stop"}`), nil
	}
	a.bump()
	tt.Frame()
	click := func(s string) { t.Helper(); musicClick(t, tt, s) }
	click("Local AI")
	click("Next section")
	click("Song idea")
	tt.Type("quiet city")
	tt.Frame()
	if len(requests) != 0 {
		t.Fatal("ran before explicit action")
	}
	click("Create draft")
	if len(requests) != 1 || !strings.Contains(requests[0].Messages[0].Content, "ja") || !strings.Contains(requests[0].Messages[1].Content, "quiet city") || !tt.HasText("Append lyrics") || a.composition() != before {
		t.Fatalf("preview: %+v %q", requests, tt.Texts())
	}
	click("Preview")
	tt.Type("EDIT")
	tt.Frame()
	draft := a.musicWriter.drafts[writeSection].text
	if !strings.Contains(draft, "EDIT") {
		t.Fatalf("preview edit lost: %q", draft)
	}
	click("Find rhymes")
	click("Next section")
	click("Append lyrics")
	if a.musicLyrics != before.lyrics+"\n\n"+draft || a.musicPrompt != before.Prompt || a.musicWriter.open {
		t.Fatalf("accepted: %+v", a.composition())
	}
	click("Undo suggestion")
	if a.composition() != before {
		t.Fatal("lyrics not restored")
	}
	click("Instrumental")
	click("Local AI")
	if tt.HasText("Write lyrics") {
		t.Fatal("instrumental showed lyrics")
	}
	click("Suggest instruments")
	click("Create draft")
	if strings.Contains(requests[1].Messages[1].Content, before.lyrics) {
		t.Fatal("sent hidden lyrics")
	}
	click("Add to prompt")
	if a.musicPrompt != "Piano, [Verse]\n街の音" || a.musicLyrics != before.lyrics {
		t.Fatal("arrangement target")
	}
}

func TestMusicWriterCancellationAndLateReply(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/music")
	a.setLocal(a.localLLMEntry(), hub.Local{State: hub.Downloaded}, nil)
	a.musicPrompt = "Piano"
	cloud := &fakeLLM{answer: func(llm.Request) (string, error) { t.Fatal("contacted cloud provider"); return "", nil }}
	useFakeLLM(a, cloud)
	var calls int
	a.localLLMHook = func(_ context.Context, _ string, _ any, _ func(string, json.RawMessage)) (json.RawMessage, error) {
		calls++
		if calls == 3 {
			return nil, errors.New("private error")
		}
		return json.RawMessage(`{"text":"Result"}`), nil
	}
	a.bump()
	tt.Frame()
	click := func(s string) { t.Helper(); musicClick(t, tt, s) }
	click("Local AI")
	click("Refine prompt")
	var pending []func()
	a.postQueue = func(fn func()) { pending = append(pending, fn) }
	flush := func() {
		for _, f := range pending {
			f()
		}
		pending = nil
		tt.Frame()
	}
	click("Create draft")
	a.startMusicDraft()
	if calls != 1 {
		t.Fatal("duplicate request")
	}
	click("Cancel")
	click("Create draft")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	flush()
	if a.musicWriter.open || a.musicWriter.cancel != nil || a.musicWriter.drafts[refineStyle].ready || a.musicPrompt != "Piano" {
		t.Fatal("stale reply accepted")
	}
	click("Local AI")
	click("Create draft")
	flush()
	if a.musicWriter.err == "" || strings.Contains(a.musicWriter.err, "private") {
		t.Fatal("error not reported safely")
	}
	click("Create draft")
	a.musicPrompt = "my revision"
	flush()
	if a.musicWriter.drafts[refineStyle].ready || a.musicPrompt != "my revision" {
		t.Fatal("stale edits")
	}
	click("Create draft")
	flush()
	click("Replace prompt")
	if a.musicPrompt != "Result" {
		t.Fatal("retry failed")
	}
}

func TestMusicWriterMissingModel(t *testing.T) {
	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/music")
	a.setLocal(a.localLLMEntry(), hub.Local{State: hub.Partial}, nil)
	a.localLLMHook = func(context.Context, string, any, func(string, json.RawMessage)) (json.RawMessage, error) {
		t.Fatal("called missing model")
		return nil, nil
	}
	a.bump()
	tt.Frame()
	musicClick(t, tt, "Local AI")
	if tt.HasText("Create draft") || !tt.HasText("Writing help") || a.model(a.localLLMEntry()).downloading {
		t.Fatal("model guidance")
	}
	musicClick(t, tt, "Writing help")
	if a.musicWriter.open || !tt.HasText("On this Mac (AudioSmith)") {
		t.Fatalf("missing settings: %q", tt.Texts())
	}
}
