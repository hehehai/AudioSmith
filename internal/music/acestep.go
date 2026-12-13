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
	"runtime"
	"strings"
	"time"
)

// EnvMusicBinDir overrides where AceStepRunner looks for ace-lm and ace-synth.
const EnvMusicBinDir = "AUDIOSMITH_MUSIC_BIN_DIR"

// AceStepRunner executes native acestep.cpp binaries (ace-lm + ace-synth)
// to render 48 kHz stereo WAV files with zero Python dependencies.
type AceStepRunner struct {
	// BinDir optionally pins the directory containing ace-lm and ace-synth
	// (primarily for tests; production falls back to AUDIOSMITH_MUSIC_BIN_DIR,
	// app-adjacent music/, and PATH).
	BinDir string
}

var _ Runner = (*AceStepRunner)(nil)

// aceRequest matches ServeurpersoCom/acestep.cpp's AceRequest JSON schema.
type aceRequest struct {
	Caption        string  `json:"caption"`
	Lyrics         string  `json:"lyrics,omitempty"`
	Duration       float64 `json:"duration,omitempty"`
	BPM            int     `json:"bpm,omitempty"`
	KeyScale       string  `json:"keyscale,omitempty"`
	TimeSignature  string  `json:"timesignature,omitempty"`
	VocalLanguage  string  `json:"vocal_language,omitempty"`
	Seed           int64   `json:"seed"`
	InferenceSteps int     `json:"inference_steps,omitempty"`
	GuidanceScale  float64 `json:"guidance_scale,omitempty"`
	Shift          float64 `json:"shift,omitempty"`
	OutputFormat   string  `json:"output_format"`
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
	emit := func(p Progress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	workDir, err := os.MkdirTemp("", "audiosmith-acestep-*")
	if err != nil {
		return Result{}, fmt.Errorf("acestep: temp dir: %w", err)
	}
	defer os.RemoveAll(workDir)

	ar := aceRequest{
		Caption:        req.Prompt,
		Lyrics:         req.Lyrics,
		Duration:       req.Duration,
		BPM:            req.BPM,
		KeyScale:       req.Key,
		TimeSignature:  req.TimeSignature,
		VocalLanguage:  req.Language,
		Seed:           -1,
		InferenceSteps: req.Steps,
		GuidanceScale:  req.Guidance,
		Shift:          3.0,
		OutputFormat:   "wav16",
	}
	if req.Instrumental {
		ar.Lyrics = "[Instrumental]"
	}
	if req.Seed != nil {
		ar.Seed = *req.Seed
	}
	if ar.InferenceSteps <= 0 {
		ar.InferenceSteps = 8 // ACE-Step 1.5 Turbo default
	}

	reqPath := filepath.Join(workDir, "request.json")
	rawReq, err := json.MarshalIndent(ar, "", "  ")
	if err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(reqPath, rawReq, 0o600); err != nil {
		return Result{}, err
	}

	// Stage 1: ace-lm (caption/lyrics -> enriched request0.json + audio codes).
	emit(Progress{Stage: "planning", Fraction: 0.05, Message: "Composing song structure and audio codes"})
	if err := runCommand(ctx, lmBin, []string{"--models", req.ModelPath, "--request", reqPath}, workDir, func(line string) {
		emit(Progress{Stage: "planning", Fraction: -1, Message: line})
	}); err != nil {
		return Result{}, fmt.Errorf("acestep ace-lm: %w", err)
	}

	enrichedPath := filepath.Join(workDir, "request0.json")
	if _, err := os.Stat(enrichedPath); err != nil {
		return Result{}, fmt.Errorf("acestep ace-lm did not produce request0.json: %w", err)
	}

	// Parse enriched metadata (resolved seed, bpm, keyscale, duration).
	var enriched aceRequest
	if data, err := os.ReadFile(enrichedPath); err == nil {
		_ = json.Unmarshal(data, &enriched)
	}

	// Stage 2: ace-synth (DiT + VAE -> request00.wav).
	emit(Progress{Stage: "rendering", Fraction: 0.45, Message: "Synthesizing audio with DiT and VAE"})
	if err := runCommand(ctx, synthBin, []string{"--models", req.ModelPath, "--request", enrichedPath}, workDir, func(line string) {
		stage := "rendering"
		if strings.Contains(strings.ToLower(line), "vae") || strings.Contains(strings.ToLower(line), "decod") {
			stage = "decoding"
		}
		emit(Progress{Stage: stage, Fraction: -1, Message: line})
	}); err != nil {
		return Result{}, fmt.Errorf("acestep ace-synth: %w", err)
	}

	emit(Progress{Stage: "finalizing", Fraction: 0.95, Message: "Writing WAV output"})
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
		// Fall back to standard ACE-Step 1.5 format if probe fails on unusual header.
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

	var tail []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			tail = append(tail, line)
			if len(tail) > 12 {
				tail = tail[1:]
			}
			if onLine != nil {
				onLine(line)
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
