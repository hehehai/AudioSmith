package catalog

import (
	"slices"
	"testing"
)

// TestHighAccuracyASRModels verifies the three optional high-accuracy MLX
// ASR models added for Issue #27 while keeping DefaultSTT unchanged.
func TestHighAccuracyASRModels(t *testing.T) {
	c := Builtin()
	if DefaultSTT != "qwen3-asr-0.6b-4bit" {
		t.Fatalf("DefaultSTT changed to %q", DefaultSTT)
	}
	if def := c.STTFor("zh", false); def.ID != DefaultSTT {
		t.Fatalf("STTFor(zh) = %q, want %q", def.ID, DefaultSTT)
	}

	cases := []struct {
		id         string
		repo       string
		family     string
		licenceID  string
		minLangs   int
		wantSizeLo int64
		wantAux    bool
	}{
		{
			id:         "qwen3-asr-1.7b-4bit",
			repo:       "mlx-community/Qwen3-ASR-1.7B-4bit",
			family:     "qwen3_asr",
			licenceID:  "apache-2.0",
			minLangs:   30,
			wantSizeLo: 1_500_000_000,
		},
		{
			id:         "whisper-large-v3-4bit",
			repo:       "mlx-community/whisper-large-v3-mlx-4bit",
			family:     "whisper",
			licenceID:  "mit",
			minLangs:   0, // 99 languages via Whisper
			wantSizeLo: 900_000_000,
			wantAux:    true,
		},
		{
			id:         "parakeet-tdt-0.6b-v3",
			repo:       "mlx-community/parakeet-tdt-0.6b-v3",
			family:     "parakeet",
			licenceID:  "cc-by-4.0",
			minLangs:   25,
			wantSizeLo: 2_000_000_000,
		},
	}

	for _, tc := range cases {
		e, ok := c.ByID(tc.id)
		if !ok {
			t.Fatalf("missing catalog entry %q", tc.id)
		}
		if e.Hidden {
			t.Errorf("%s should be visible in pickers", tc.id)
		}
		if e.Repo != tc.repo {
			t.Errorf("%s repo = %q, want %q", tc.id, e.Repo, tc.repo)
		}
		if len(e.Revision) != 40 {
			t.Errorf("%s revision = %q, want 40-char commit SHA", tc.id, e.Revision)
		}
		if e.Family != tc.family {
			t.Errorf("%s family = %q, want %q", tc.id, e.Family, tc.family)
		}
		if !slices.Contains(e.Tasks, TaskSTT) {
			t.Errorf("%s tasks = %v, want TaskSTT", tc.id, e.Tasks)
		}
		if e.Licence.ID != tc.licenceID || !e.Licence.Commercial || !e.Licence.Verified {
			t.Errorf("%s licence = %+v", tc.id, e.Licence)
		}
		if len(e.Languages) < tc.minLangs {
			t.Errorf("%s languages = %d, want >= %d", tc.id, len(e.Languages), tc.minLangs)
		}
		if e.Size < tc.wantSizeLo {
			t.Errorf("%s size = %d, want >= %d", tc.id, e.Size, tc.wantSizeLo)
		}
		if tc.wantAux && len(e.Aux) == 0 {
			t.Errorf("%s expected aux tokenizer repo", tc.id)
		}
		if e.DisplayName() == "" {
			t.Errorf("%s empty DisplayName", tc.id)
		}
	}
}
