package catalog

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestMusicCatalogEntries(t *testing.T) {
	c := Builtin()

	// TaskMusic has ACE-Step 1.5 Turbo GGUF (recommended default) and SFT Q8 (clear vocals).
	music := c.ForTask(TaskMusic)
	if len(music) != 3 || music[0].ID != DefaultMusic || music[1].ID != "ace-step-1.5-sft-gguf" {
		t.Fatalf("ForTask(TaskMusic) = %+v, want [%s, ace-step-1.5-sft-gguf, ace-music-v1-flash-mlx]", music, DefaultMusic)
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

	// Verify SFT clear-vocals tier shares the same HF repo/revision and pins acestep-v15-sft-Q8_0.gguf.
	sft := music[1]
	if sft.Repo != rec.Repo || sft.Revision != rec.Revision {
		t.Fatalf("sft repo/rev = %q@%q, want %q@%q", sft.Repo, sft.Revision, rec.Repo, rec.Revision)
	}
	if len(sft.Files) != 4 {
		t.Fatalf("sft files = %d, want 4", len(sft.Files))
	}
	var sftSum int64
	hasSFTDiT := false
	for _, f := range sft.Files {
		if f.Size <= 0 || f.SHA256 == "" {
			t.Errorf("sft file %s missing size or sha256", f.Path)
		}
		if f.Path == "acestep-v15-sft-Q8_0.gguf" {
			hasSFTDiT = true
		}
		sftSum += f.Size
	}
	if !hasSFTDiT {
		t.Errorf("sft entry missing acestep-v15-sft-Q8_0.gguf")
	}
	if sftSum != sft.Size {
		t.Errorf("sft size %d != sum of files %d", sft.Size, sftSum)
	}
	if !sft.Has(CapGuidance) || !sft.Has(CapSteps) {
		t.Errorf("sft missing guidance or steps capability: %v", sft.Capabilities)
	}

	// External ACE-Music V1 Flash local connector.
	all := c.AllForTask(TaskMusic)
	if len(all) != 4 {
		t.Fatalf("AllForTask(TaskMusic) = %d entries, want 4", len(all))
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

func TestFlashMLX(t *testing.T) {
	c := Builtin()
	f := c.ForTask(TaskMusic)[2]
	ext, _ := c.ByID("ace-music-v1-flash-local")
	if f.ID != "ace-music-v1-flash-mlx" || f.Repo != ext.Repo || f.IsExternal() || f.Revision != "24af681c6be59f85cca8213a898de2e0b854ea04" || f.MinMemoryGB != 16 {
		t.Fatalf("unexpected local flash entry: %+v", f)
	}
	if !f.Licence.RequiresAcceptance || f.Licence.ID != ext.Licence.ID || f.Licence.AttributionURL != "https://acemusic.ai" || f.Licence.AttributionText != "ACE Music" {
		t.Fatal(f.Licence)
	}
	if !slices.Equal(f.Capabilities, []Capability{CapLyrics, CapInstrumental, CapDuration, CapSeed}) {
		t.Fatal(f.Capabilities)
	}
	var size int64
	files := make(map[string]bool)
	for _, item := range f.Files {
		if item.Size <= 0 || len(item.SHA256) != 64 || files[item.Path] {
			t.Fatal(item)
		}
		files[item.Path] = true
		size += item.Size
	}
	if size != 7754577771 || size != f.Size || len(files) != 18 || !files["lm-mlx-4bit/model.safetensors"] || !files["dit/weights.safetensors"] || !files["decoder/weights.safetensors"] {
		t.Fatal(size, files)
	}
	copy := Catalog{Version: c.Version, Entries: []Entry{f}, External: []Entry{ext}}
	copy.External[0].Licence.RequiresAcceptance = false
	if copy.Validate() == nil {
		t.Fatal("connector bypassed shared acceptance")
	}
}
