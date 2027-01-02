package services

// Per-turn incremental reroll for multi-turn dialogue models such as
// SoulX-Podcast: when most turns of a segment are already cached with
// their acoustic codes, re-synthesise only the missing / rerolled turns
// via continuation (reusing turns 0..k-1 codes as context) instead of
// regenerating the whole segment.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/hehehai/AudioSmith/internal/jobs"
)

// dialogueRerollTemps rotates SoulX-Podcast sampling temperature within a
// gentle, natural range (well below 0.75) so successive rerolls explore
// varied laughter and intonation without high-temperature hallucinations.
var dialogueRerollTemps = [...]float64{0.64, 0.58, 0.66, 0.62}

// dialogueRerollParams returns the sampling seed and optional temperature
// for turn k at the given reroll count (0 = default take, nil temperature).
func dialogueRerollParams(baseSeed int64, k, reroll int) (int64, *float64) {
	if reroll <= 0 {
		return baseSeed, nil
	}
	seed := dialogueRedoSeed(baseSeed, k, reroll)
	t := dialogueRerollTemps[(reroll-1)%len(dialogueRerollTemps)]
	return seed, &t
}

// rerollAt returns the reroll count for turn k (0 when unset).
func (j *dialogueJob) rerollAt(k int) int {
	if k >= 0 && k < len(j.rerolls) && j.rerolls[k] > 0 {
		return j.rerolls[k]
	}
	return 0
}

// tryIncremental synthesises only the missing turns of a per-turn dialogue
// segment (!j.oneTrack) by continuation when every preceding cached turn has
// its acoustic codes on disk and at most half the turns are missing (or a
// single-turn segment is explicitly rerolled). It returns handled=false when
// the caller should fall back to full-segment synthesis.
func (dr dialogueRunner) tryIncremental(ctx context.Context, j *dialogueJob, out *dialogueOutcome) (bool, error) {
	n := len(j.paths)
	if j.oneTrack || n == 0 {
		return false, nil
	}
	ctxCodes := make([][]int, n)
	cachedFail := map[int]error{}
	isMissing := make([]bool, n)
	var missing []int
	allReroll := true
	for k, p := range j.paths {
		if b, err := os.ReadFile(p + ".fail"); err == nil {
			cachedFail[k] = errors.New(strings.TrimSpace(string(b)))
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.Size() > 44 {
			ctxCodes[k] = dialogueCodes(p)
			continue
		}
		isMissing[k] = true
		missing = append(missing, k)
		if j.rerollAt(k) == 0 {
			allReroll = false
		}
	}
	if len(missing) == 0 {
		for k, err := range cachedFail {
			out.failed[k] = err
		}
		return true, nil
	}
	singleExplicitReroll := allReroll && len(missing) == 1
	if !singleExplicitReroll && (len(missing) == n || len(missing)*2 > n) {
		return false, nil
	}
	maxMissing := missing[len(missing)-1]
	for i := range maxMissing {
		if !isMissing[i] && len(ctxCodes[i]) == 0 {
			return false, nil
		}
	}
	for k, err := range cachedFail {
		out.failed[k] = err
	}
	speakers, err := dr.references(ctx, j)
	if err != nil {
		return true, err
	}
	dir := dr.tmp + "-" + j.key + "-inc"
	defer os.RemoveAll(dir)
	total := float64(len(missing))
	for idx, k := range missing {
		if err := ctx.Err(); err != nil {
			return true, err
		}
		done := float64(idx)
		var turnReport func(jobs.Progress)
		if j.report != nil {
			turnReport = func(pr jobs.Progress) {
				stage := pr.Stage
				if stage == "" {
					stage = "generating"
				}
				frac := min((done+max(pr.Fraction, 0))/total, 1)
				j.report(jobs.Progress{Stage: stage, Fraction: frac, AudioSeconds: pr.AudioSeconds})
			}
			j.report(jobs.Progress{Stage: "generating", Fraction: done / total})
		}
		rr := j.rerollAt(k)
		seed, temp := dialogueRerollParams(j.seed, k, rr)
		f, c, err := dr.continueLineReport(ctx, j, speakers, k, ctxCodes[:k], seed, temp, fmt.Sprintf("%s/turn-%d", dir, k), turnReport)
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		if err != nil {
			if isEngineGone(err) {
				return true, err
			}
			if idx < len(missing)-1 {
				return true, err
			}
			if kerr := dr.keep(j, k, "", nil, err, out); kerr != nil {
				return true, kerr
			}
			continue
		}
		checkErr := dr.checkLine(ctx, j, k, f)
		if errors.Is(checkErr, errRunawayLaugh) && ctx.Err() == nil {
			dr.log("dialogue line %d: %v; soft-retrying with warmer temperature", k+1, checkErr)
			out.redone++
			rt := runawayLaughTemp
			if temp != nil && *temp == runawayLaughTemp {
				rt = 0.62
			}
			f2, c2, err2 := dr.continueLineReport(ctx, j, speakers, k, ctxCodes[:k], dialogueRedoSeed(j.seed, k, rr+100), &rt, fmt.Sprintf("%s/turn-%d-soft", dir, k), turnReport)
			if err2 == nil && ctx.Err() == nil {
				if err3 := dr.checkLine(ctx, j, k, f2); err3 == nil {
					f, c = f2, c2
				} else if ctx.Err() == nil {
					dr.log("dialogue line %d: soft retry %v; keeping original take", k+1, err3)
				}
			} else if err2 != nil && ctx.Err() == nil {
				dr.log("dialogue line %d: soft retry %v; keeping original take", k+1, err2)
			}
			checkErr = nil
		} else if checkErr != nil && ctx.Err() == nil {
			dr.log("dialogue line %d: %v; making it again", k+1, checkErr)
			out.redone++
			f2, c2, err2 := dr.continueLineReport(ctx, j, speakers, k, ctxCodes[:k], dialogueRedoSeed(j.seed, k, rr+100), temp, fmt.Sprintf("%s/turn-%d-retry", dir, k), turnReport)
			if err2 == nil {
				f, c = f2, c2
				checkErr = dr.checkLine(ctx, j, k, f)
			} else if !errors.Is(err2, errNoLine) {
				checkErr = err2
			}
		}
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		if kerr := dr.keep(j, k, f, c, checkErr, out); kerr != nil {
			return true, kerr
		}
		if checkErr == nil && len(c) > 0 {
			ctxCodes[k] = c
		}
	}
	if j.report != nil {
		j.report(jobs.Progress{Stage: "generating", Fraction: 1})
	}
	return true, nil
}
