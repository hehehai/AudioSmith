package music

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hehehai/AudioSmith/internal/catalog"
)

// FlashModelID is the opt-in MLX model, not the HTTP service on the same repo.
const FlashModelID = "ace-music-v1-flash-mlx"

var ErrFlashUnavailable = errors.New("ACE Music needs Apple silicon and an AudioSmith build with the Flash runtime")

// FlashAvailable is a cheap presence check for pickers; never starts a process.
func FlashAvailable() bool {
	_, err := flashRuntime()
	return err == nil
}

func flashRuntime() (string, error) {
	exe, err := os.Executable()
	if err != nil || runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return "", ErrFlashUnavailable
	}
	root := filepath.Join(filepath.Dir(exe), "..", "Resources", "flash-runtime")
	for _, name := range []string{"bin/python3.12", "worker.py", "packages/acemusic/lm/flash_loop.py"} {
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil || !info.Mode().IsRegular() || name == "bin/python3.12" && info.Mode()&0111 == 0 {
			return "", ErrFlashUnavailable
		}
	}
	return root, nil
}

// FlashRunner uses the embedded MLX distribution only. Every stage exits before
// the next model is loaded, releasing all Metal buffers even after cancellation.
type FlashRunner struct{}

func (FlashRunner) Generate(ctx context.Context, req Request, progress func(Progress)) (Result, error) {
	root, err := flashRuntime()
	if err != nil {
		return Result{}, err
	}
	entry, ok := catalog.Builtin().ByID(FlashModelID)
	if !ok || len(entry.Files) == 0 {
		return Result{}, ErrFlashUnavailable
	}
	var baseline float64
	var memBytes uint64
	return runFlash(ctx, req, progress, entry.Files, func(ctx context.Context, dir, stage string) error {
		return flashStage(ctx, root, dir, stage, &memBytes, &baseline)
	})
}

type flashInput struct {
	Prompt   string  `json:"caption"`
	Lyrics   string  `json:"lyrics"`
	Duration float64 `json:"duration"`
	Seed     *int64  `json:"seed"`
}

func flashRequest(req Request) (flashInput, error) {
	in := flashInput{strings.TrimSpace(req.Prompt), strings.TrimSpace(req.Lyrics), req.Duration, req.Seed}
	if req.Instrumental {
		in.Lyrics = ""
	}
	if in.Prompt == "" || utf8.RuneCountInString(in.Prompt)+utf8.RuneCountInString(in.Lyrics) > 4096 {
		return in, errors.New("ACE Music needs a prompt and at most 4096 characters including lyrics")
	}
	if in.Duration == 0 {
		in.Duration = 30
	}
	if math.IsNaN(in.Duration) || in.Duration < 1 || in.Duration > 30 {
		return in, errors.New("ACE Music on device supports 1–30 seconds")
	}
	if in.Seed != nil && (*in.Seed < 0 || *in.Seed > math.MaxUint32) {
		return in, errors.New("ACE Music seeds must be in 0–4294967295")
	}
	if req.Language != "" && req.Language != "auto" || req.Steps != 0 || req.Guidance != 0 || req.BPM != 0 || req.Key != "" || req.TimeSignature != "" || req.ScoreABC != "" {
		return in, errors.New("ACE Music on device sets language, tempo, key, meter, score, steps and guidance automatically")
	}
	return in, nil
}

type flashExecutor func(context.Context, string, string) error

func runFlash(ctx context.Context, req Request, progress func(Progress), files []catalog.File, execStage flashExecutor) (Result, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	input, err := flashRequest(req)
	if err != nil {
		return Result{}, err
	}
	if req.ModelPath == "" || req.OutPath == "" {
		return Result{}, errors.New("ACE Music needs model and output paths")
	}
	dir, err := os.MkdirTemp("", "audiosmith-flash-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	report := func(stage string, fraction float64) {
		if progress != nil {
			progress(Progress{Stage: stage, Fraction: fraction})
		}
	}
	report("loading", 0)
	for _, f := range files {
		if err := flashAsset(ctx, req.ModelPath, filepath.Join(dir, "models"), f); err != nil {
			return Result{}, fmt.Errorf("ACE Music: verify %s: %w", f.Path, err)
		}
	}
	data, err := json.Marshal(input)
	if err != nil {
		return Result{}, err
	}
	if err = os.WriteFile(filepath.Join(dir, "request.json"), data, 0600); err != nil {
		return Result{}, err
	}
	for _, p := range []Progress{{Stage: "planning", Fraction: .08}, {Stage: "rendering", Fraction: .48}, {Stage: "decoding", Fraction: .76}} {
		report(p.Stage, p.Fraction)
		if err = ctx.Err(); err != nil {
			return Result{}, err
		}
		if err = execStage(ctx, dir, p.Stage); err != nil {
			return Result{}, fmt.Errorf("ACE Music %s: %w", p.Stage, err)
		}
	}
	report("finalizing", .98)
	result, err := flashResult(dir, req.OutPath, input.Duration)
	if err != nil {
		return Result{}, err
	}
	pcm, err := os.ReadFile(filepath.Join(dir, "result.wav"))
	if err != nil {
		return Result{}, err
	}
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	if err = writeFileAtomic(req.OutPath, pcm); err != nil {
		return Result{}, err
	}
	result.GenSeconds = time.Since(start).Seconds()
	report("finalizing", 1)
	return result, nil
}

func flashResult(dir, out string, duration float64) (Result, error) {
	var plan struct {
		Seed      *int64
		ABC       string
		Condition struct {
			BPM any
			Key string `json:"keyscale"`
		}
	}
	meta, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if err != nil {
		return Result{}, err
	}
	if err = json.Unmarshal(meta, &plan); err != nil {
		return Result{}, err
	}
	rate, ch, seconds, err := probeWAV(filepath.Join(dir, "result.wav"))
	if err != nil {
		return Result{}, err
	}
	if rate != 48000 || ch != 2 || seconds <= 0 || seconds > duration+.001 || plan.Seed == nil {
		return Result{}, errors.New("invalid ACE Music output")
	}
	bpm, _ := strconv.Atoi(fmt.Sprint(plan.Condition.BPM))
	return Result{OutPath: out, SampleRate: rate, Channels: ch, Duration: seconds, Seed: plan.Seed, BPM: bpm, Key: plan.Condition.Key, ScoreABC: plan.ABC}, nil
}

// Build an allowlisted view: loader globs, optional JSON overrides and custom
// Python modules must not see other files in the user's shared HF cache. Keep
// private copies of configuration and tokenizer files; link only tensor data.
func flashAsset(ctx context.Context, src, dst string, f catalog.File) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !filepath.IsLocal(f.Path) || f.Size < 1 || len(f.SHA256) != 64 {
		return errors.New("invalid manifest")
	}
	name, err := filepath.EvalSymlinks(filepath.Join(src, f.Path))
	if err != nil {
		return err
	}
	name, err = filepath.Abs(name)
	if err != nil {
		return err
	}
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != f.Size {
		return errors.New("incorrect model file size")
	}
	r, err := os.Open(name)
	if err != nil {
		return err
	}
	defer r.Close()
	target := filepath.Join(dst, f.Path)
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	h := sha256.New()
	var writer io.Writer = h
	tensor := strings.HasSuffix(f.Path, ".safetensors")
	if !tensor {
		w, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		defer w.Close()
		writer = io.MultiWriter(h, w)
	}
	for remaining := f.Size; remaining > 0; {
		if err = ctx.Err(); err != nil {
			return err
		}
		n, err := io.CopyN(writer, r, min(remaining, 16<<20))
		if err != nil {
			return err
		}
		remaining -= n
	}
	if hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return errors.New("SHA-256 mismatch; download the model again")
	}
	if tensor {
		return os.Symlink(name, target)
	}
	return nil
}

func flashCommand(ctx context.Context, root, dir, stage string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, filepath.Join(root, "bin/python3.12"), "-I", "-S", "-B", filepath.Join(root, "worker.py"), stage)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "HF_HOME=" + dir, "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "HF_HUB_DISABLE_TELEMETRY=1", "TOKENIZERS_PARALLELISM=false", "MLX_CONV_WINOGRAD=0"}
	return cmd
}
