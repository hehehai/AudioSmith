package music

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ErrFlashMemory means the memory guard stopped or declined a local job.
var ErrFlashMemory = errors.New("ACE Music needs 16 GB of unified memory and more free memory; close other apps and try again")

const (
	flashMinMemory  = 16 << 30
	flashHighMemory = 24 << 30
	flashSettleWait = 5 * time.Second
)

type flashLimits struct {
	startFree int
	stopFree  int
	startSwap float64
	stopSwap  float64
	softSwap  float64
	softFree  int
}

func flashMemoryLimits(memBytes uint64) flashLimits {
	if memBytes >= flashHighMemory {
		// On 24 GB+ Macs, loading the 5.88 GB DiT can page out 1–2 GB of
		// idle background apps while system memory pressure stays healthy.
		return flashLimits{
			startFree: 30,
			stopFree:  20,
			startSwap: 2048,
			softSwap:  2048,
			softFree:  35,
			stopSwap:  3072,
		}
	}
	return flashLimits{
		startFree: 40,
		stopFree:  25,
		startSwap: 900,
		softSwap:  900,
		softFree:  101, // always stop at 900 MiB on 16 GB machines
		stopSwap:  900,
	}
}

func flashStageReady(memBytes uint64, free int, swapDelta float64) bool {
	lim := flashMemoryLimits(memBytes)
	return free >= lim.startFree && swapDelta < lim.startSwap
}

func flashGuardStop(memBytes uint64, free int, swapDelta float64) bool {
	lim := flashMemoryLimits(memBytes)
	if free < lim.stopFree || swapDelta >= lim.stopSwap {
		return true
	}
	return swapDelta >= lim.softSwap && free < lim.softFree
}

func flashStage(ctx context.Context, root, dir, stage string, memBytes *uint64, baseline *float64) error {
	if stage == "planning" {
		b, err := exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			return err
		}
		size, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		if err != nil || size < flashMinMemory {
			log.Printf("music: flash memory guard (planning): hw.memsize=%d (<16GiB)", size)
			return ErrFlashMemory
		}
		*memBytes = size
	}
	// Check before loading each large model and stop if pressure rises during
	// inference. Commands are fixed system paths, never searched in user PATH.
	free, swap, err := flashPressure(ctx)
	if err != nil {
		return err
	}
	if stage == "planning" {
		*baseline = swap
	}
	// Between stages, give macOS a brief window to reclaim Metal buffers from
	// the exited worker before declining the next stage.
	if stage != "planning" && !flashStageReady(*memBytes, free, swap-*baseline) {
		lim := flashMemoryLimits(*memBytes)
		deadline := time.Now().Add(flashSettleWait)
		for free >= lim.stopFree && swap-*baseline < lim.startSwap && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
			free, swap, err = flashPressure(ctx)
			if err != nil {
				return err
			}
			if flashStageReady(*memBytes, free, swap-*baseline) {
				break
			}
		}
	}
	if !flashStageReady(*memBytes, free, swap-*baseline) {
		log.Printf("music: flash memory guard (before %s): mem=%dGiB free=%d%% swap=+%.0fMiB", stage, *memBytes>>30, free, swap-*baseline)
		return ErrFlashMemory
	}
	cmd := flashCommand(ctx, root, dir, stage)
	if err = cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		case <-tick.C:
			pct, used, err := flashPressure(ctx)
			if err != nil || flashGuardStop(*memBytes, pct, used-*baseline) {
				_ = cmd.Process.Kill()
				<-done
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err != nil {
					return err
				}
				log.Printf("music: flash memory guard (during %s): mem=%dGiB free=%d%% swap=+%.0fMiB", stage, *memBytes>>30, pct, used-*baseline)
				return ErrFlashMemory
			}
		}
	}
}

func flashPressure(ctx context.Context) (int, float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	pressure, err := exec.CommandContext(ctx, "/usr/bin/memory_pressure").Output()
	if err != nil {
		return 0, 0, err
	}
	swap, err := exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "vm.swapusage").Output()
	if err != nil {
		return 0, 0, err
	}
	return parseFlashPressure(string(pressure), string(swap))
}

func parseFlashPressure(pressure, swap string) (int, float64, error) {
	var free int
	var used float64
	_, tail, _ := strings.Cut(pressure, "System-wide memory free percentage:")
	_, usage, _ := strings.Cut(swap, "used =")
	if _, err := fmt.Sscanf(strings.TrimSpace(tail), "%d%%", &free); err != nil || free < 0 || free > 100 {
		return 0, 0, errors.New("could not read memory pressure")
	}
	if _, err := fmt.Sscanf(strings.TrimSpace(usage), "%fM", &used); err != nil {
		return 0, 0, errors.New("could not read swap usage")
	}
	return free, used, nil
}
