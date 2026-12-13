package catalog

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestMusicCatalogEntries(t *testing.T) {
	c := Builtin()

	// TaskMusic has ACE-Step 1.5 Turbo GGUF as default recommended built-in entry.
	music := c.ForTask(TaskMusic)
	if len(music) != 1 || music[0].ID != DefaultMusic {
		t.Fatalf("ForTask(TaskMusic) = %+v, want [%s]", music, DefaultMusic)
	}
	rec, ok := c.RecommendedForTask(TaskMusic)
	if !ok || rec.ID != DefaultMusic {
		t.Fatalf("RecommendedForTask(TaskMusic) = %+v, %v", rec, ok)
	}
	if rec.Repo != "Serveurperso/ACE-Step-1.5-GGUF" || rec.Revision == "" {
		t.Fatalf("acestep repo/revision = %q @ %q", rec.Repo, rec.Revision)
	}
	if len(rec.Files) != 4 {
		t.Fatalf("acestep files = %d, want 4", len(rec.Files))
	}
	var sum int64
	for _, f := range rec.Files {
		if f.Size <= 0 || f.SHA256 == "" {
			t.Errorf("file %s missing size or sha256", f.Path)
		}
		sum += f.Size
	}
	if sum != rec.Size {
		t.Errorf("acestep size %d != sum of files %d", rec.Size, sum)
	}
	if !rec.Licence.Commercial || rec.Licence.RequiresAcceptance || rec.Licence.ID != "mit" {
		t.Errorf("acestep licence = %+v", rec.Licence)
	}
	for _, cap := range []Capability{CapLyrics, CapInstrumental, CapMusicMeta, CapDuration, CapSeed, CapSteps, CapLanguage} {
		if !rec.Has(cap) {
			t.Errorf("acestep missing capability %s", cap)
		}
	}

	// External ACE-Music V1 Flash local connector.
	all := c.AllForTask(TaskMusic)
	if len(all) != 2 {
		t.Fatalf("AllForTask(TaskMusic) = %d entries, want 2", len(all))
	}
	flash, ok := c.ByID("ace-music-v1-flash-local")
	if !ok {
		t.Fatal("ace-music-v1-flash-local not found")
	}
	if !flash.IsExternal() || flash.Runtime != "acemusic" || flash.DefaultURL != "http://127.0.0.1:23765" {
		t.Fatalf("flash external fields: %+v", flash)
	}
	if !flash.Licence.RequiresAcceptance || flash.Licence.AttributionText != "ACE Music" || flash.Licence.AttributionURL != "https://acemusic.ai" {
		t.Fatalf("flash licence = %+v", flash.Licence)
	}
	for _, cap := range []Capability{CapLyrics, CapInstrumental, CapMusicMeta, CapScoreABC, CapDuration, CapSeed, CapStream, CapLanguage} {
		if !flash.Has(cap) {
			t.Errorf("flash missing capability %s", cap)
		}
	}
	if !slices.Contains(flash.Tasks, TaskMusic) {
		t.Errorf("flash tasks = %v", flash.Tasks)
	}

	// Empty attribution fields are omitted in JSON.
	raw, err := json.Marshal(rec.Licence)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "" && (jsonContainsKey(t, raw, "attributionText") || jsonContainsKey(t, raw, "attributionURL")) {
		t.Errorf("empty attribution fields not omitted: %s", raw)
	}
	rawFlash, err := json.Marshal(flash.Licence)
	if err != nil {
		t.Fatal(err)
	}
	if !jsonContainsKey(t, rawFlash, "attributionText") || !jsonContainsKey(t, rawFlash, "attributionURL") {
		t.Errorf("flash attribution fields missing in JSON: %s", rawFlash)
	}
}

func jsonContainsKey(t *testing.T, raw []byte, key string) bool {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	_, ok := m[key]
	return ok
}
