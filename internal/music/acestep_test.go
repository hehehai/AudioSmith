package music

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDetectVocalLanguage(t *testing.T) {
	cases := []struct {
		name   string
		lyrics string
		want   string
	}{
		{
			name:   "mandarin_with_english_section_tags",
			lyrics: "[Verse]\n晚风吹过街角的灯火\n细雨落在安静的窗前\n[Chorus]\n陪我看完这一场星光",
			want:   "zh",
		},
		{
			name:   "japanese_kana_and_kanji",
			lyrics: "[Verse]\n夕暮れの街に灯る光\n静かな風が窓を揺らす",
			want:   "ja",
		},
		{
			name:   "japanese_katakana_only",
			lyrics: "[Chorus]\nメロディを歌う",
			want:   "ja",
		},
		{
			name:   "korean_hangul_with_tags",
			lyrics: "[Verse 1]\n밤하늘 별빛 아래서\n[Chorus]\n함께 노래해요",
			want:   "ko",
		},
		{
			name:   "russian_cyrillic",
			lyrics: "[Verse]\nТихий вечер за окном",
			want:   "ru",
		},
		{
			name:   "english_latin",
			lyrics: "[Verse]\nStreetlights flicker in the evening rain\n[Bridge]\nHold this melody",
			want:   "en",
		},
		{
			name:   "mixed_chinese_and_english_prefers_zh",
			lyrics: "[Verse]\n晚风吹过 neon lights\n[Chorus]\n陪我看完星光",
			want:   "zh",
		},
		{
			name:   "tags_only_empty",
			lyrics: "[Verse]\n[Chorus]\n[Bridge]",
			want:   "",
		},
		{
			name:   "empty_and_punctuation",
			lyrics: "   \n... !!! 123 ",
			want:   "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectVocalLanguage(tc.lyrics); got != tc.want {
				t.Fatalf("detectVocalLanguage(%q) = %q, want %q", tc.lyrics, got, tc.want)
			}
		})
	}
}

func TestResolveSynthModelSharedSnapshot(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"acestep-5Hz-lm-1.7B-Q8_0.gguf",
		"acestep-v15-turbo-Q4_K_M.gguf",
		"acestep-v15-sft-Q8_0.gguf",
		"Qwen3-Embedding-0.6B-Q8_0.gguf",
		"vae-BF16.gguf",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("gguf"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if got := resolveSynthModel(dir, "ace-step-1.5-sft-gguf"); got != "acestep-v15-sft-Q8_0.gguf" {
		t.Fatalf("resolveSynthModel(sft) = %q, want acestep-v15-sft-Q8_0.gguf", got)
	}
	if got := resolveSynthModel(dir, "ace-step-1.5-turbo-gguf"); got != "acestep-v15-turbo-Q4_K_M.gguf" {
		t.Fatalf("resolveSynthModel(turbo) = %q, want acestep-v15-turbo-Q4_K_M.gguf", got)
	}
	if got := resolveSynthModel(dir, ""); got != "acestep-v15-turbo-Q4_K_M.gguf" {
		t.Fatalf("resolveSynthModel(empty) = %q, want acestep-v15-turbo-Q4_K_M.gguf", got)
	}

	// Fallback when an alternate SFT quantization file is present.
	altDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(altDir, "acestep-v15-sft-Q4_K_M.gguf"), []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveSynthModel(altDir, "ace-step-1.5-sft-gguf"); got != "acestep-v15-sft-Q4_K_M.gguf" {
		t.Fatalf("resolveSynthModel(alt sft) = %q, want acestep-v15-sft-Q4_K_M.gguf", got)
	}

	// Empty directory falls back to "" (registry default).
	if got := resolveSynthModel(t.TempDir(), "ace-step-1.5-sft-gguf"); got != "" {
		t.Fatalf("resolveSynthModel(empty dir) = %q, want empty", got)
	}
}

func TestAceStepRunnerSFTAndLanguageInference(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake binaries")
	}
	binDir := t.TempDir()
	wavPath := filepath.Join(binDir, "sample.wav")
	if err := os.WriteFile(wavPath, testStereoWAV(t, 48000, 0.25), 0o644); err != nil {
		t.Fatal(err)
	}
	captureDir := t.TempDir()
	reqCapture := filepath.Join(captureDir, "captured_request.json")
	synthArgsCapture := filepath.Join(captureDir, "captured_synth_args.txt")

	writeScript(t, binDir, "ace-lm", `#!/bin/sh
set -e
req=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --request) req="$2"; shift 2 ;;
    *) shift ;;
  esac
done
dir=$(dirname "$req")
cp "$req" "`+reqCapture+`"
cp "$req" "$dir/request0.json"
`)
	writeScript(t, binDir, "ace-synth", `#!/bin/sh
set -e
printf '%s\n' "$*" > "`+synthArgsCapture+`"
req=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --request) req="$2"; shift 2 ;;
    *) shift ;;
  esac
done
dir=$(dirname "$req")
cp "`+wavPath+`" "$dir/request00.wav"
`)

	// Shared snapshot directory with BOTH Turbo and SFT DiT GGUFs.
	modelDir := t.TempDir()
	for _, f := range []string{"acestep-v15-turbo-Q4_K_M.gguf", "acestep-v15-sft-Q8_0.gguf"} {
		if err := os.WriteFile(filepath.Join(modelDir, f), []byte("gguf"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	r := &AceStepRunner{BinDir: binDir, goos: "darwin", goarch: "arm64"}

	// 1. SFT model + Mandarin lyrics with empty Language -> zh, 32 steps, shift 1.0, cfg 5.0, sft GGUF, --no-batch-cfg.
	if _, err := r.Generate(context.Background(), Request{
		Model:     "ace-step-1.5-sft-gguf",
		ModelPath: modelDir,
		Prompt:    "Gentle Mandopop acoustic ballad",
		Lyrics:    "[Verse]\n晚风吹过街角的灯火\n[Chorus]\n陪我看完这一场星光",
		OutPath:   filepath.Join(t.TempDir(), "sft.wav"),
	}, nil); err != nil {
		t.Fatalf("Generate SFT: %v", err)
	}
	var gotSFT aceRequest
	raw, err := os.ReadFile(reqCapture)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &gotSFT); err != nil {
		t.Fatal(err)
	}
	if gotSFT.VocalLanguage != "zh" {
		t.Errorf("SFT VocalLanguage = %q, want zh", gotSFT.VocalLanguage)
	}
	if gotSFT.SynthModel != "acestep-v15-sft-Q8_0.gguf" {
		t.Errorf("SFT SynthModel = %q, want acestep-v15-sft-Q8_0.gguf", gotSFT.SynthModel)
	}
	if gotSFT.InferenceSteps != 32 || gotSFT.Shift != 1.0 || gotSFT.GuidanceScale != 5.0 {
		t.Errorf("SFT params = steps:%d shift:%v cfg:%v, want 32 / 1.0 / 5.0",
			gotSFT.InferenceSteps, gotSFT.Shift, gotSFT.GuidanceScale)
	}
	synthArgsRaw, _ := os.ReadFile(synthArgsCapture)
	if !strings.Contains(string(synthArgsRaw), "--no-batch-cfg") {
		t.Errorf("SFT ace-synth args = %q, want --no-batch-cfg", string(synthArgsRaw))
	}

	// 2. Explicit language override ("yue") is preserved, and Turbo keeps 8 steps / shift 3.0 / cfg 1.0 / no --no-batch-cfg.
	if _, err := r.Generate(context.Background(), Request{
		Model:     "ace-step-1.5-turbo-gguf",
		ModelPath: modelDir,
		Prompt:    "Cantopop ballad",
		Lyrics:    "[Verse]\n晚风吹过街角的灯火",
		Language:  "yue",
		OutPath:   filepath.Join(t.TempDir(), "turbo.wav"),
	}, nil); err != nil {
		t.Fatalf("Generate Turbo: %v", err)
	}
	var gotTurbo aceRequest
	raw, _ = os.ReadFile(reqCapture)
	if err := json.Unmarshal(raw, &gotTurbo); err != nil {
		t.Fatal(err)
	}
	if gotTurbo.VocalLanguage != "yue" {
		t.Errorf("explicit VocalLanguage = %q, want yue", gotTurbo.VocalLanguage)
	}
	if gotTurbo.SynthModel != "acestep-v15-turbo-Q4_K_M.gguf" {
		t.Errorf("Turbo SynthModel = %q, want acestep-v15-turbo-Q4_K_M.gguf", gotTurbo.SynthModel)
	}
	if gotTurbo.InferenceSteps != 8 || gotTurbo.Shift != 3.0 || gotTurbo.GuidanceScale != 1.0 {
		t.Errorf("Turbo params = steps:%d shift:%v cfg:%v, want 8 / 3.0 / 1.0",
			gotTurbo.InferenceSteps, gotTurbo.Shift, gotTurbo.GuidanceScale)
	}
	synthArgsRaw, _ = os.ReadFile(synthArgsCapture)
	if strings.Contains(string(synthArgsRaw), "--no-batch-cfg") {
		t.Errorf("Turbo ace-synth args = %q, should not include --no-batch-cfg", string(synthArgsRaw))
	}

	// 3. Instrumental stays "unknown" even if lyrics were left in the request.
	if _, err := r.Generate(context.Background(), Request{
		Model:        "ace-step-1.5-turbo-gguf",
		ModelPath:    modelDir,
		Prompt:       "Acoustic guitar BGM",
		Lyrics:       "晚风吹过街角的灯火",
		Instrumental: true,
		OutPath:      filepath.Join(t.TempDir(), "inst.wav"),
	}, nil); err != nil {
		t.Fatalf("Generate Instrumental: %v", err)
	}
	var gotInst aceRequest
	raw, _ = os.ReadFile(reqCapture)
	if err := json.Unmarshal(raw, &gotInst); err != nil {
		t.Fatal(err)
	}
	if gotInst.VocalLanguage != "unknown" || gotInst.Lyrics != "[Instrumental]" {
		t.Errorf("Instrumental = lang:%q lyrics:%q, want unknown / [Instrumental]", gotInst.VocalLanguage, gotInst.Lyrics)
	}
}
