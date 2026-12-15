package music

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ErrFlashMemory means the memory guard stopped or declined a local job.
var ErrFlashMemory = errors.New("ACE Music needs 16 GB of unified memory and more free memory; close other apps and try again")

func flashStage(ctx context.Context, root, dir, stage string, baseline *float64) error {
	if stage == "planning" {
		b, err := exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			return err
		}
		size, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		if err != nil || size < 16<<30 {
			return ErrFlashMemory
		}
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
	if free < 40 || swap-*baseline >= 900 {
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
			if err != nil || pct < 25 || used-*baseline >= 900 {
				_ = cmd.Process.Kill()
				<-done
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err != nil {
					return err
				}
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
