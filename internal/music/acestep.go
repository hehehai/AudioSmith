package music

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// EnvMusicBinDir overrides where AceStepRunner looks for ace-lm and ace-synth
// (built from https://github.com/ServeurpersoCom/acestep.cpp).
const EnvMusicBinDir = "AUDIOSMITH_MUSIC_BIN_DIR"

var (
	reLMPhase2Step     = regexp.MustCompile(`\[LM-Phase2\]\s+Step\s+(\d+)`)
	reDiTStep          = regexp.MustCompile(`\[DiT\]\s+Step\s+(\d+)/(\d+)`)
	reLyricsSectionTag = regexp.MustCompile(`\[[^\]]*\]`)
)

// isSFTModel reports whether model names an ACE-Step SFT (non-Turbo) DiT variant.
func isSFTModel(model string) bool {
	return strings.Contains(strings.ToLower(model), "sft")
}

// detectVocalLanguage infers an ACE-Step vocal_language code from lyrics when
// the user left Language on Auto (""). Stripping [Verse]/[Chorus]/[Bridge]
// section tags first avoids mistaking English structural tags in CJK lyrics.
//
// Precedence:
//   - Hiragana/Katakana -> "ja" (Japanese mixes Kanji with Kana)
//   - Hangul -> "ko" (Korean may contain Hanja)
//   - Han (CJK Unified Ideographs) -> "zh" (prevents ace-lm defaulting to "yue")
//   - Cyrillic -> "ru"
//   - Latin -> "en"
func detectVocalLanguage(lyrics string) string {
	cleaned := reLyricsSectionTag.ReplaceAllString(lyrics, " ")
	var hasHan, hasCyrillic, hasLatin bool
	for _, r := range cleaned {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			return "ja"
		case unicode.Is(unicode.Hangul, r):
			return "ko"
		case unicode.Is(unicode.Han, r):
			hasHan = true
		case unicode.Is(unicode.Cyrillic, r):
			hasCyrillic = true
		case unicode.Is(unicode.Latin, r):
			hasLatin = true
		}
	}
	switch {
	case hasHan:
		return "zh"
	case hasCyrillic:
		return "ru"
	case hasLatin:
		return "en"
	default:
		return ""
	}
}

// resolveSynthModel picks the exact DiT GGUF filename inside modelPath when
// multiple DiT weights (e.g. turbo-Q4_K_M and sft-Q8_0) coexist in the same
// shared Hugging Face snapshot directory. Returns "" when no matching GGUF is
// found on disk so ace-synth falls back to its registry default.
func resolveSynthModel(modelPath, modelID string) string {
	if modelPath == "" {
		return ""
	}
	sft := isSFTModel(modelID)
	preferred := "acestep-v15-turbo-Q4_K_M.gguf"
	needle := "turbo"
	if sft {
		preferred = "acestep-v15-sft-Q8_0.gguf"
		needle = "sft"
	}
	if info, err := os.Stat(filepath.Join(modelPath, preferred)); err == nil && !info.IsDir() {
		return preferred
	}
	entries, err := os.ReadDir(modelPath)
	if err != nil {
		return ""
	}
	var matches []string
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		lower := strings.ToLower(name)
		if strings.HasSuffix(lower, ".gguf") && strings.Contains(lower, needle) {
			matches = append(matches, name)
		}
	}
	sort.Strings(matches)
	if len(matches) > 0 {
		return matches[0]
	}
	return ""
}

// AceStepRunner executes native acestep.cpp binaries (ace-lm + ace-synth)
// from https://github.com/ServeurpersoCom/acestep.cpp to render 48 kHz
// stereo WAV files with zero Python dependencies.
//
// On Apple Silicon (darwin/arm64), ace-lm runs with --device CPU --max-seq 2048
// (avoiding M4 Metal premature-EOS while keeping LM peak footprint ~2.6 GiB)
// and ace-synth runs with --device MTL0 (achieving ~1.25x RT on M4 16 GB).
type AceStepRunner struct {
	// BinDir optionally pins the directory containing ace-lm and ace-synth
	// (primarily for tests; production falls back to AUDIOSMITH_MUSIC_BIN_DIR,
	// app-adjacent music/, and PATH).
	BinDir string
	// Optional overrides for target OS/arch in tests; "" uses runtime.GOOS/GOARCH.
	goos   string
	goarch string
}

var _ Runner = (*AceStepRunner)(nil)

// aceRequest matches ServeurpersoCom/acestep.cpp's AceRequest JSON schema (src/request.h).
type aceRequest struct {
	LMModel        string  `json:"lm_model,omitempty"`
	SynthModel     string  `json:"synth_model,omitempty"`
	Caption        string  `json:"caption"`
	Lyrics         string  `json:"lyrics,omitempty"`
	Duration       float64 `json:"duration,omitempty"`
	BPM            int     `json:"bpm,omitempty"`
	KeyScale       string  `json:"keyscale,omitempty"`
	TimeSignature  string  `json:"timesignature,omitempty"`
	VocalLanguage  string  `json:"vocal_language,omitempty"`
	Seed           int64   `json:"seed"`
	LMSeed         *int64  `json:"lm_seed,omitempty"`
	InferenceSteps int     `json:"inference_steps,omitempty"`
	GuidanceScale  float64 `json:"guidance_scale,omitempty"`
	Shift          float64 `json:"shift,omitempty"`
	OutputFormat   string  `json:"output_format"`
}

func (r *AceStepRunner) targetOS() string {
	if r.goos != "" {
		return r.goos
	}
	return runtime.GOOS
}

func (r *AceStepRunner) targetArch() string {
	if r.goarch != "" {
		return r.goarch
	}
	return runtime.GOARCH
}

// lmArgs builds the CLI flags for ace-lm. On darwin/arm64 it selects
// --device CPU --max-seq 2048 (or 4096 for tracks > 240 s) to work around
// Apple M4 Metal premature EOS while staying within 16 GB memory limits.
func (r *AceStepRunner) lmArgs(modelPath, reqPath string, duration float64) []string {
	args := []string{"--models", modelPath}
	if r.targetOS() == "darwin" && r.targetArch() == "arm64" {
		maxSeq := 2048
		if duration > 240 {
			maxSeq = 4096
		}
		args = append(args, "--device", "CPU", "--max-seq", strconv.Itoa(maxSeq))
	}
	return append(args, "--request", reqPath)
}

// synthArgs builds the CLI flags for ace-synth. On darwin/arm64 it explicitly
// selects --device MTL0 for Metal-accelerated DiT + VAE synthesis. When
// noBatchCFG is true (e.g. SFT models with guidance_scale > 1.0), it passes
// --no-batch-cfg to split CFG into two sequential forwards and keep peak VRAM
// comfortable on 16 GB Apple Silicon machines.
func (r *AceStepRunner) synthArgs(modelPath, enrichedPath string, noBatchCFG bool) []string {
	args := []string{"--models", modelPath}
	if r.targetOS() == "darwin" && r.targetArch() == "arm64" {
		args = append(args, "--device", "MTL0")
	}
	if noBatchCFG {
		args = append(args, "--no-batch-cfg")
	}
	return append(args, "--request", enrichedPath)
}

// FindBinaries locates ace-lm and ace-synth in priority order:
//  1. r.BinDir (if set)
//  2. $AUDIOSMITH_MUSIC_BIN_DIR
//  3. <exe dir>/music (and ../Resources/music on macOS app bundles)
//  4. PATH
func (r *AceStepRunner) FindBinaries() (lmPath, synthPath string, err error) {
	lmName, synthName := "ace-lm", "ace-synth"
	if runtime.GOOS == "windows" {
		lmName += ".exe"
		synthName += ".exe"
	}

	var dirs []string
	if r.BinDir != "" {
		dirs = append(dirs, r.BinDir)
	}
	if env := strings.TrimSpace(os.Getenv(EnvMusicBinDir)); env != "" {
		dirs = append(dirs, env)
	}
	if exe, e := os.Executable(); e == nil {
		exeDir := filepath.Dir(exe)
		dirs = append(dirs, filepath.Join(exeDir, "music"))
		if runtime.GOOS == "darwin" {
			dirs = append(dirs, filepath.Join(exeDir, "..", "Resources", "music"))
		}
	}

	for _, dir := range dirs {
		lm := filepath.Join(dir, lmName)
		synth := filepath.Join(dir, synthName)
		if isExecutable(lm) && isExecutable(synth) {
			return lm, synth, nil
		}
	}

	lm, errLM := exec.LookPath(lmName)
	synth, errSynth := exec.LookPath(synthName)
	if errLM == nil && errSynth == nil {
		return lm, synth, nil
	}

	return "", "", fmt.Errorf("%w: set %s or place %s and %s in the music/ folder or PATH",
		ErrBinariesMissing, EnvMusicBinDir, lmName, synthName)
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

// Generate runs ace-lm followed by ace-synth and writes a 48 kHz stereo WAV
// to req.OutPath.
func (r *AceStepRunner) Generate(ctx context.Context, req Request, onProgress func(Progress)) (Result, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return Result{}, fmt.Errorf("acestep: prompt is required")
	}
	if req.ModelPath == "" {
		return Result{}, fmt.Errorf("acestep: modelPath is required")
	}
	if req.OutPath == "" {
		return Result{}, fmt.Errorf("acestep: outPath is required")
	}

	lmBin, synthBin, err := r.FindBinaries()
	if err != nil {
		return Result{}, err
	}

	start := time.Now()
	const progressThrottle = 150 * time.Millisecond
	var lastEmit time.Time
	var lastStage string
	emit := func(p Progress) {
		if onProgress == nil {
			return
		}
		now := time.Now()
		if p.Stage == lastStage && p.Fraction < 0.95 && !lastEmit.IsZero() && now.Sub(lastEmit) < progressThrottle {
			return
		}
		lastEmit, lastStage = now, p.Stage
		onProgress(p)
	}

	workDir, err := os.MkdirTemp("", "audiosmith-acestep-*")
	if err != nil {
		return Result{}, fmt.Errorf("acestep: temp dir: %w", err)
	}
	defer os.RemoveAll(workDir)

	sft := isSFTModel(req.Model)
	shift := 3.0
	if sft {
		shift = 1.0
	}
	vocalLang := strings.TrimSpace(req.Language)
	ar := aceRequest{
		SynthModel:     resolveSynthModel(req.ModelPath, req.Model),
		Caption:        req.Prompt,
		Lyrics:         req.Lyrics,
		Duration:       req.Duration,
		BPM:            req.BPM,
		KeyScale:       req.Key,
		TimeSignature:  normalizeAceTimeSig(req.TimeSignature),
		VocalLanguage:  vocalLang,
		Seed:           -1,
		InferenceSteps: req.Steps,
		GuidanceScale:  req.Guidance,
		Shift:          shift,
		OutputFormat:   "wav16",
	}
	if req.Instrumental {
		ar.Lyrics = "[Instrumental]"
		if ar.VocalLanguage == "" {
			ar.VocalLanguage = "unknown"
		}
	} else if ar.VocalLanguage == "" {
		ar.VocalLanguage = detectVocalLanguage(req.Lyrics)
	}
	if req.Seed != nil {
		ar.Seed = *req.Seed
		s := *req.Seed
		ar.LMSeed = &s
	}
	if ar.InferenceSteps <= 0 {
		if sft {
			ar.InferenceSteps = 32 // ACE-Step 1.5 SFT default
		} else {
			ar.InferenceSteps = 8 // ACE-Step 1.5 Turbo default
		}
	}
	if ar.GuidanceScale <= 0 {
		if sft {
			ar.GuidanceScale = 5.0 // ACE-Step 1.5 SFT APG CFG default
		} else {
			ar.GuidanceScale = 1.0
		}
	}

	reqPath := filepath.Join(workDir, "request.json")
	rawReq, err := json.MarshalIndent(ar, "", "  ")
	if err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(reqPath, rawReq, 0o600); err != nil {
		return Result{}, err
	}

	// Stage 1: ace-lm (0%–35%: load LM + Phase 1/2 5 Hz audio code generation).
	targetCodes := req.Duration * 5.0
	if targetCodes <= 0 {
		targetCodes = 150
	}
	emit(Progress{Stage: "loading", Fraction: 0.02, Message: "Loading ACE-Step LM"})
	if err := runCommand(ctx, lmBin, r.lmArgs(req.ModelPath, reqPath, req.Duration), workDir, func(line string) {
		emit(parseLMProgress(line, targetCodes))
	}); err != nil {
		return Result{}, fmt.Errorf("acestep ace-lm: %w", err)
	}

	enrichedPath := filepath.Join(workDir, "request0.json")
	if _, err := os.Stat(enrichedPath); err != nil {
		return Result{}, fmt.Errorf("acestep ace-lm did not produce request0.json: %w", err)
	}

	var enriched aceRequest
	if data, err := os.ReadFile(enrichedPath); err == nil {
		_ = json.Unmarshal(data, &enriched)
	}

	// Stage 2: ace-synth (35%–95%: TextEnc/CondEnc/FSQ-Detok -> DiT steps -> VAE decode).
	noBatchCFG := sft || ar.GuidanceScale > 1.0
	emit(Progress{Stage: "rendering", Fraction: 0.36, Message: "Synthesizing audio with DiT and VAE"})
	if err := runCommand(ctx, synthBin, r.synthArgs(req.ModelPath, enrichedPath, noBatchCFG), workDir, func(line string) {
		emit(parseSynthProgress(line))
	}); err != nil {
		return Result{}, fmt.Errorf("acestep ace-synth: %w", err)
	}

	emit(Progress{Stage: "finalizing", Fraction: 0.96, Message: "Writing WAV output"})
	wavSrc, err := findOutputWAV(workDir)
	if err != nil {
		return Result{}, err
	}
	wavData, err := os.ReadFile(wavSrc)
	if err != nil {
		return Result{}, fmt.Errorf("acestep: read output wav: %w", err)
	}
	if err := writeFileAtomic(req.OutPath, wavData); err != nil {
		return Result{}, fmt.Errorf("acestep: write output wav: %w", err)
	}

	sr, ch, dur, err := probeWAV(req.OutPath)
	if err != nil {
		sr, ch = 48000, 2
		dur = enriched.Duration
		if dur <= 0 {
			dur = req.Duration
		}
	}

	res := Result{
		OutPath:    req.OutPath,
		SampleRate: sr,
		Channels:   ch,
		Duration:   dur,
		BPM:        enriched.BPM,
		Key:        enriched.KeyScale,
		GenSeconds: time.Since(start).Seconds(),
	}
	if res.BPM == 0 {
		res.BPM = req.BPM
	}
	if res.Key == "" {
		res.Key = req.Key
	}
	if req.Seed != nil {
		s := *req.Seed
		res.Seed = &s
	} else if enriched.Seed >= 0 {
		s := enriched.Seed
		res.Seed = &s
	}

	emit(Progress{Stage: "finalizing", Fraction: 1.0, AudioSeconds: res.Duration, Message: "Done"})
	return res, nil
}

// normalizeAceTimeSig maps "4/4" -> "4" to match acestep.cpp's timesignature format.
func normalizeAceTimeSig(ts string) string {
	ts = strings.TrimSpace(ts)
	if ts == "" {
		return ""
	}
	if beats, _, ok := strings.Cut(ts, "/"); ok {
		return strings.TrimSpace(beats)
	}
	return ts
}

// parseLMProgress maps ace-lm stderr lines to 0.05–0.35 progress.
func parseLMProgress(line string, targetCodes float64) Progress {
	if strings.Contains(line, "[Store] Load LM") {
		return Progress{Stage: "loading", Fraction: 0.08, Message: line}
	}
	if m := reLMPhase2Step.FindStringSubmatch(line); len(m) == 2 {
		if step, err := strconv.Atoi(m[1]); err == nil && targetCodes > 0 {
			f := min(1.0, float64(step)/targetCodes)
			return Progress{Stage: "planning", Fraction: 0.15 + 0.19*f, Message: line}
		}
	}
	if strings.Contains(line, "[Ace-LM] Total") {
		return Progress{Stage: "planning", Fraction: 0.35, Message: line}
	}
	return Progress{Stage: "planning", Fraction: -1, Message: line}
}

// parseSynthProgress maps ace-synth stderr lines to 0.38–0.95 progress.
func parseSynthProgress(line string) Progress {
	if m := reDiTStep.FindStringSubmatch(line); len(m) == 3 {
		step, err1 := strconv.Atoi(m[1])
		total, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil && total > 0 {
			f := min(1.0, float64(step)/float64(total))
			return Progress{Stage: "rendering", Fraction: 0.45 + 0.35*f, Message: line}
		}
	}
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(line, "[Store] Load VAE-Dec"):
		return Progress{Stage: "decoding", Fraction: 0.82, Message: line}
	case strings.Contains(lower, "[vae]") || strings.Contains(lower, "vae-decode") || strings.Contains(lower, "decod"):
		return Progress{Stage: "decoding", Fraction: 0.92, Message: line}
	case strings.Contains(line, "[Ace-Synth] All done") || strings.Contains(line, "[WAV] Wrote"):
		return Progress{Stage: "finalizing", Fraction: 0.95, Message: line}
	case strings.Contains(line, "[Store] Load TextEnc") || strings.Contains(line, "[Store] Load CondEnc") || strings.Contains(line, "[Build-Context"):
		return Progress{Stage: "rendering", Fraction: 0.40, Message: line}
	}
	return Progress{Stage: "rendering", Fraction: -1, Message: line}
}

func findOutputWAV(workDir string) (string, error) {
	preferred := filepath.Join(workDir, "request00.wav")
	if _, err := os.Stat(preferred); err == nil {
		return preferred, nil
	}
	matches, _ := filepath.Glob(filepath.Join(workDir, "*.wav"))
	if len(matches) > 0 {
		return matches[0], nil
	}
	return "", fmt.Errorf("acestep ace-synth produced no WAV file in %s", workDir)
}

func runCommand(ctx context.Context, bin string, args []string, dir string, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		return err
	}

	const maxLineBytes = 256 * 1024
	var tail []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _, _ = io.Copy(io.Discard, pr) }()
		br := bufio.NewReaderSize(pr, 16*1024)
		var buf []byte
		for {
			chunk, isPrefix, err := br.ReadLine()
			if len(chunk) > 0 && len(buf) < maxLineBytes {
				take := min(len(chunk), maxLineBytes-len(buf))
				buf = append(buf, chunk[:take]...)
			}
			if !isPrefix && (len(buf) > 0 || err == nil) {
				if line := strings.TrimSpace(string(buf)); line != "" {
					tail = append(tail, line)
					if len(tail) > 12 {
						tail = tail[1:]
					}
					if onLine != nil {
						onLine(line)
					}
				}
				buf = buf[:0]
			}
			if err != nil {
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	pw.Close()
	<-done
	pr.Close()

	if waitErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(tail) > 0 {
			return fmt.Errorf("%w: %s", waitErr, strings.Join(tail, " | "))
		}
		return waitErr
	}
	return nil
}
