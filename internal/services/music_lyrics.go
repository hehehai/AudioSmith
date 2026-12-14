package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// LyricCheck is a short list of places to listen again, not a score. The
// recognizer hears the mix without seeing the intended words or a glossary.
type LyricCheck struct {
	Differences []LyricDifference
	Truncated   bool
}

type LyricDifference struct {
	Line           int    // one-based, including section headers
	Written, Heard string // empty on insertion/deletion respectively
}

// CheckLyrics requires an explicit user request, a local snapshot and the
// normal GPU lane. It never invokes a hub download, LLM, or remote API.
func (s *Music) CheckLyrics(ctx context.Context, sched jobs.Scheduler, id string, repos []string) (LyricCheck, error) {
	var none LyricCheck
	tk, err := s.sourceTake(ctx, id)
	if err != nil {
		return none, err
	}
	if tk.Music == nil || tk.Music.Instrumental || strings.TrimSpace(tk.Music.Lyrics) == "" {
		return none, core.ErrInvalid
	}
	if s.modelPath == nil || sched == nil {
		return none, core.ErrUnsupported
	}
	var tp proto.TranscribeParams
	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return none, err
		}
		path, err := s.modelPath(ctx, repo)
		if errors.Is(err, core.ErrNotDownloaded) {
			continue
		}
		if err != nil {
			return none, err
		}
		if path == "" || repo == "" {
			continue
		}
		if s.licences != nil {
			if err = s.licences.Check(ctx, repo); err != nil {
				return none, err
			}
		}
		tp = proto.TranscribeParams{Audio: s.AudioPath(tk), Model: repo, ModelPath: path, Language: tk.Language}
		break
	}
	if tp.Model == "" {
		return none, core.ErrNotDownloaded
	}
	params, err := json.Marshal(tp)
	if err != nil {
		return none, err
	}
	job, err := sched.Submit(ctx, jobs.Spec{Kind: proto.MethodSTTTranscribe, Lane: jobs.LaneGPU, Priority: jobs.PriorityInteractive, Owner: "music-lyrics:" + id, Title: i18n.T("Check lyrics locally"), Params: params})
	if err != nil {
		return none, err
	}
	// The scheduler keeps active jobs in memory. Cancel the child even if the
	// request was closed at the exact moment Submit returned.
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		j, err := sched.Get(ctx, job)
		if err != nil || ctx.Err() != nil {
			_ = sched.Cancel(context.Background(), job)
			return none, errors.Join(err, ctx.Err())
		}
		switch j.State {
		case jobs.StateSucceeded:
			var tr proto.TranscribeResult
			if err = json.Unmarshal(j.Result, &tr); err != nil {
				return none, err
			}
			CleanTranscription(tp.Model, &tr)
			return compareLyrics(ctx, tk.Music.Lyrics, tr.Text)
		case jobs.StateCancelled:
			return none, context.Canceled
		case jobs.StateInterrupted, jobs.StateFailed:
			if j.Err != nil {
				return none, j.Err
			}
			return none, core.ErrUnsupported
		}
		select {
		case <-ctx.Done():
			_ = sched.Cancel(context.Background(), job)
			return none, ctx.Err()
		case <-tick.C:
		}
	}
}

type lyricUnit struct {
	text string
	line int
}

const maxLyricUnits = 2048

func lyricUnits(s string) ([]lyricUnit, bool) {
	var out []lyricUnit
	var word strings.Builder
	line := 1
	flush := func() {
		if word.Len() > 0 {
			out = append(out, lyricUnit{word.String(), line})
			word.Reset()
		}
	}
	tag := false
	for off, r := range s {
		if off >= 65536 || len(out) >= maxLyricUnits || word.Len() > 128 {
			return out[:min(len(out), maxLyricUnits)], true
		}
		switch {
		case r == '\n':
			flush()
			tag = false
			line++
		case r == '[' || r == '【':
			flush()
			tag = true
		case r == ']' || r == '】':
			tag = false
		case tag:
			continue
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			flush()
			out = append(out, lyricUnit{string(r), line})
		case unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
			word.WriteRune(unicode.ToLower(r))
		default:
			flush()
		}
	}
	flush()
	return out[:min(len(out), maxLyricUnits)], len(out) > maxLyricUnits
}

// Edit-distance backtrace (at most 2049² bytes for directions + two rows
// of costs). Iterate from the end so the examples read in lyric order.
func compareLyrics(ctx context.Context, lyrics, text string) (LyricCheck, error) {
	x, a := lyricUnits(lyrics)
	y, b := lyricUnits(text)
	r := LyricCheck{Truncated: a || b}
	if len(x) == 0 || len(y) == 0 {
		return r, core.ErrInvalid
	}
	width := len(y) + 1
	dir := make([]byte, width*(len(x)+1))
	next, row := make([]int, width), make([]int, width)
	for j := range y {
		next[j] = len(y) - j
		dir[len(x)*width+j] = '+'
	}
	for i := len(x) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		row[len(y)] = len(x) - i
		dir[i*width+len(y)] = '-'
		for j := len(y) - 1; j >= 0; j-- {
			if x[i].text == y[j].text {
				row[j] = next[j+1]
				continue
			}
			best := min(next[j+1], next[j], row[j+1])
			row[j] = 1 + best
			switch best {
			case next[j+1]:
				dir[i*width+j] = '~'
			case next[j]:
				dir[i*width+j] = '-'
			default:
				dir[i*width+j] = '+'
			}
		}
		row, next = next, row
	}
	for i, j := 0, 0; i < len(x) || j < len(y); {
		d := dir[i*width+j]
		if d == 0 {
			i++
			j++
			continue
		}
		if len(r.Differences) >= 8 {
			r.Truncated = true
			break
		}
		diff := LyricDifference{Line: x[min(i, len(x)-1)].line}
		if d != '+' {
			diff.Written = x[i].text
			i++
		}
		if d != '-' {
			diff.Heard = y[j].text
			j++
		}
		r.Differences = append(r.Differences, diff)
	}
	return r, nil
}
