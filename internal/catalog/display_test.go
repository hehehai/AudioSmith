package catalog

import "testing"

func TestShortLabel(t *testing.T) {
	c := Builtin()
	cases := []struct {
		id   string
		want string
	}{
		{"qwen3-tts-0.6b-base-8bit", "Qwen3-TTS 0.6B Base"},
		{"qwen3-tts-1.7b-base-8bit", "Qwen3-TTS 1.7B Base"},
		{"irodori-tts-v4.1-small-pdd-4step-8bit", "Irodori-TTS v4.1 Small PDD"},
		{"sortformer-4spk-v2.1", "Sortformer"},
		{"qwen3-4b-instruct-2507-4bit", "Qwen3 4B Instruct"},
		{"ace-step-1.5-turbo-gguf", "ACE-Step 1.5 Turbo"},
		{"ace-step-1.5-sft-gguf", "ACE-Step 1.5 SFT Q8"},
		{"ace-music-v1-flash-mlx", "ACE-Music V1 Flash"},
		{"kokoro-82m-bf16", "Kokoro 82M"},
	}
	for _, tc := range cases {
		e, ok := c.ByID(tc.id)
		if !ok {
			t.Fatalf("catalog missing %q", tc.id)
		}
		if got := e.ShortLabel(); got != tc.want {
			t.Errorf("%s: ShortLabel() = %q, want %q", tc.id, got, tc.want)
		}
	}

	// Fallback to ShortRepo when Label is empty, and multiple/edge-case parens.
	edgeCases := []struct {
		entry Entry
		want  string
	}{
		{Entry{Repo: "mlx-community/Kokoro-82M-bf16"}, "Kokoro-82M-bf16"},
		{Entry{Label: "  Demo Model (fast) (MLX)  "}, "Demo Model"},
		{Entry{Label: "(only parens)"}, "(only parens)"},
		{Entry{}, ""},
	}
	for _, tc := range edgeCases {
		if got := tc.entry.ShortLabel(); got != tc.want {
			t.Errorf("%+v: ShortLabel() = %q, want %q", tc.entry, got, tc.want)
		}
	}

	// Every builtin entry produces a non-empty ShortLabel.
	for _, e := range c.Entries {
		if got := e.ShortLabel(); got == "" {
			t.Errorf("%s: empty ShortLabel()", e.ID)
		}
	}
}
