package music

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFlashRequest(t *testing.T) {
	negative := int64(-1)
	for _, req := range []Request{{Prompt: " "}, {Prompt: "x", Duration: 31}, {Prompt: "x", Duration: math.NaN()}, {Prompt: "x", Seed: &negative}, {Prompt: "x", Lyrics: strings.Repeat("歌", 4096)}, {Prompt: "x", Language: "zh"}, {Prompt: "x", Steps: 1}, {Prompt: "x", ScoreABC: "abc"}} {
		if _, err := flashRequest(req); err == nil {
			t.Error("accepted invalid input")
		}
	}
	input, err := flashRequest(Request{Prompt: " jazz ", Lyrics: "ignore", Instrumental: true, Language: "auto"})
	if err != nil || input.Lyrics != "" || input.Prompt != "jazz" || input.Duration != 30 {
		t.Fatal(input, err)
	}
}

func TestFlashCommandIsolation(t *testing.T) {
	t.Setenv("PYTHONPATH", "/untrusted")
	t.Setenv("DYLD_INSERT_LIBRARIES", "/untrusted")
	dir := t.TempDir()
	root := filepath.Join(dir, "A B", "flash-runtime")
	cmd := flashCommand(t.Context(), root, dir, "planning")
	want := []string{filepath.Join(root, "bin/python3.12"), "-I", "-S", "-B", filepath.Join(root, "worker.py"), "planning"}
	if !slices.Equal(cmd.Args, want) || cmd.Dir != dir || strings.Contains(strings.Join(cmd.Env, " "), "untrusted") || !slices.Contains(cmd.Env, "HF_HUB_OFFLINE=1") {
		t.Fatal(cmd.Args, cmd.Env)
	}
}

func TestFlashStages(t *testing.T) {
	for _, mode := range []string{"success", "cancel", "failed", "tamper", "bad WAV"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			out := filepath.Join(root, "test.wav")
			makeFile := func(path, body string) catalog.File {
				if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
				return catalog.File{Path: path, Size: int64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
			}
			files := []catalog.File{makeFile("config.json", "{}"), makeFile("model.safetensors", "data")}
			makeFile("model.py", "bad")
			if mode == "tamper" {
				makeFile("config.json", "[]")
			}
			var stages []string
			var work string
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r, err := runFlash(ctx, Request{Prompt: "hello", ModelPath: root, OutPath: out}, nil, files, func(_ context.Context, dir, stage string) error {
				work = dir
				stages = append(stages, stage)
				if _, err := os.Stat(filepath.Join(dir, "models", "model.py")); !os.IsNotExist(err) {
					t.Fatal("unlisted asset visible")
				}
				conf, err := os.Lstat(filepath.Join(dir, "models", "config.json"))
				if err != nil || !conf.Mode().IsRegular() {
					t.Fatal("config must be private copy")
				}
				body, err := os.ReadFile(filepath.Join(dir, "request.json"))
				var req flashInput
				if err != nil || json.Unmarshal(body, &req) != nil || req.Prompt != "hello" {
					t.Fatal(string(body), err)
				}
				switch stage {
				case "planning":
					return os.WriteFile(filepath.Join(dir, "plan.json"), []byte(`{"seed":42,"condition":{"bpm":"68","keyscale":"F major"},"abc":"K:F"}`), 0600)
				case "rendering":
					if mode == "cancel" {
						cancel()
					}
					if mode == "failed" {
						return errors.New("render error")
					}
				case "decoding":
					rate := 48000
					if mode == "bad WAV" {
						rate = 44100
					}
					return os.WriteFile(filepath.Join(dir, "result.wav"), testStereoWAV(t, rate, 1), 0600)
				}
				return nil
			})
			if work != "" {
				if _, err := os.Stat(work); !os.IsNotExist(err) {
					t.Fatal("working directory not removed")
				}
			}
			if mode != "success" {
				if err == nil {
					t.Fatal("expected failure")
				}
				if _, err := os.Stat(out); !os.IsNotExist(err) {
					t.Fatal("stale output")
				}
				if mode == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if mode == "tamper" && len(stages) > 0 {
					t.Fatal("ran model with altered config")
				}
				return
			}
			if err != nil || r.Duration != 1 || r.BPM != 68 || r.Key != "F major" || *r.Seed != 42 || r.ScoreABC != "K:F" || !slices.Equal(stages, []string{"planning", "rendering", "decoding"}) {
				t.Fatal(r, err, stages)
			}
		})
	}
}

func TestFlashMemory(t *testing.T) {
	free, swap, err := parseFlashPressure("Pages:\nSystem-wide memory free percentage: 48%\n", "total = 7168.00M  used = 5780.12M  free = 1387.88M  (encrypted)")
	if free != 48 || swap != 5780.12 || err != nil {
		t.Fatal(free, swap, err)
	}
	if _, _, err := parseFlashPressure("", " "); err == nil {
		t.Fatal("invalid telemetry accepted")
	}

	const gb16, gb24 = 16 << 30, 24 << 30
	// 16 GB keeps the strict 40%/25%/900 MiB guard.
	if !flashStageReady(gb16, 40, 899) || flashStageReady(gb16, 39, 0) || flashStageReady(gb16, 60, 900) {
		t.Fatal("16 GB stage readiness mismatch")
	}
	if flashGuardStop(gb16, 25, 899) || !flashGuardStop(gb16, 24, 0) || !flashGuardStop(gb16, 50, 900) {
		t.Fatal("16 GB stop guard mismatch")
	}
	// 24 GB+ tolerates normal idle-page swap while pressure stays healthy,
	// but still stops under real pressure or heavy swap growth.
	if !flashStageReady(gb24, 30, 1500) || flashStageReady(gb24, 29, 0) || flashStageReady(gb24, 60, 2048) {
		t.Fatal("24 GB stage readiness mismatch")
	}
	if flashGuardStop(gb24, 45, 2200) || !flashGuardStop(gb24, 34, 2048) || !flashGuardStop(gb24, 19, 0) || !flashGuardStop(gb24, 50, 3072) {
		t.Fatal("24 GB stop guard mismatch")
	}
}
