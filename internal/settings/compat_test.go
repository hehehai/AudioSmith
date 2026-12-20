package settings

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestLegacySettingsSavedWithoutKitSchemaChanges(t *testing.T) {
	// A version-2 AudioSmith document with a few unknown kit fields. Opening
	// it must not rewrite it, and the next ordinary save must keep the local
	// schema and AudioSmith's normalization rules.
	const legacy = `{
  "version": 2,
  "appearance": {"theme":" DARK ","color_theme":"paper","colorTheme":"pine","accent":"custom","scale":1.12,"reduceMotion":true,"rail":true,"sidebarWidth":120,"closedSections":[" studio ","studio"],"advanced":["export"]},
  "models": {"cacheDir":" /tmp/AudioSmith models ","endpoints":[" https://example.invalid/hf/ ","https://example.invalid/hf","official"],"proxy":" legacy-proxy ","autoUnload":0},
  "updates": {"autoCheck":false,"autoInstall":true,"lastCheck":"2026-10-17T02:00:00Z","beta":false,"seenNotes":"discard"},
  "family": {"follow":{"network.proxy":false,"general.language":true},"sharedMigrated":true,"otherValue":{"models.root":true,"general.language":false},"conflictShown":{"dictation|example.app|transcribe":true},"keyFingerprints":{"huggingface":"saved"},"conflicts":{"models.root":"discard"}},
  "recording": {"echoCancellation":true},
  "dictation": {"enabled":true,"shortcut":"Cmd+Alt+D","mode":"hold","cleanup":true,"output":"copy","sounds":true,"startSound":"none","soundVolume":25,"device":"mic-1","enabledAt":"2026-10-17T02:00:00Z"},
  "export": {"audio":{"take":{"format":"flac","bits":24,"sampleRate":48000,"stereo":true,"extras":["script"]}}},
  "music": {"model":"ace-music","aceMusicURL":"http://127.0.0.1:23000","styleStars":["lofi"],"recipes":[{"id":"saved","name":"夜","prompt":"Bossa nova","duration":45}]}
}`
	ctx := t.Context()
	docs := &memDocs{m: map[string][]byte{Key: []byte(legacy)}}
	s, err := Open(ctx, docs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if data := docs.m[Key]; !bytes.Equal(data, []byte(legacy)) {
		t.Fatalf("opening version-2 preferences rewrote them: %s", data)
	}
	got := s.Get()
	if got.Updates.AutoCheckOn() || got.Family.Follows("network.proxy") || !got.Family.Follows("general.language") {
		t.Fatalf("legacy update/follow choices changed: %+v, %+v", got.Updates, got.Family)
	}
	if err := s.Update(ctx, func(s *Settings) { s.General.Language = "zh-Hans" }); err != nil {
		t.Fatal(err)
	}

	decode := func(data []byte) map[string]any {
		t.Helper()
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		return fields
	}
	want := decode([]byte(legacy))
	// Only normalized sections differ from the fixture; the audio settings
	// and schema version must survive verbatim as JSON values.
	for key, value := range decode([]byte(`{
  "appearance": {"theme":"system","color_theme":"paper","scale":1.1,"reduceMotion":true,"rail":true,"sidebarWidth":170,"closedSections":["studio"],"advanced":["export"]},
  "models": {"cacheDir":"/tmp/AudioSmith models","endpoints":["https://example.invalid/hf","official"],"proxy":"legacy-proxy","autoUnload":0},
  "updates": {"autoCheck":false,"autoInstall":true,"lastCheck":"2026-10-17T02:00:00Z","beta":false},
  "family": {"follow":{"network.proxy":false},"sharedMigrated":true,"otherValue":{"models.root":true},"conflictShown":{"dictation|example.app|transcribe":true},"keyFingerprints":{"huggingface":"saved"}}
}`)) {
		want[key] = value
	}
	saved := decode(docs.m[Key])
	for key, value := range want {
		if !reflect.DeepEqual(saved[key], value) {
			t.Errorf("saved %s = %#v; want %#v", key, saved[key], value)
		}
	}
	reopened, err := Open(ctx, docs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reopened.Get(), s.Get()) {
		t.Fatal("reopening the saved preferences changed them")
	}
}
