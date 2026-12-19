package services

// Forced word-level lyric alignment for generated vocal music tracks.
// Strips section structure tags ([Verse], [Chorus], [Bridge], etc.), aligns
// sung lyrics against the generated audio, persists Words & Aligner via
// Takes.SaveAlignment, and falls back to NoticeAlignSkipped on non-cancel errors.

import (
	"context"
	"regexp"
	"strings"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/music"
)

// musicSectionTagRE matches common structural lyric tags such as [Verse],
// [Verse 1], [Pre-Chorus], [Chorus], [Bridge], [Outro], [Intro], [Hook], etc.
var musicSectionTagRE = regexp.MustCompile(`(?i)\[\s*(?:pre[\s-]*chorus|post[\s-]*chorus|verse|chorus|bridge|outro|intro|hook|interlude|instrumental|refrain|drop|breakdown|coda|solo|ad[\s-]*lib|spoken|fade[\s-]*out|主歌|副歌|桥段|前奏|尾奏|间奏|尾声)(?:[^\]\n]*)?\]`)

// StripMusicLyricsTags removes structural section tags ([Verse], [Chorus],
// [Bridge], [Pre-Chorus], [Outro], [Intro], [Hook], and standalone bracketed
// section lines) from music lyrics while preserving the sung text and line breaks.
func StripMusicLyricsTags(lyrics string) string {
	if strings.TrimSpace(lyrics) == "" {
		return ""
	}
	normalized := strings.ReplaceAll(lyrics, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		// Drop standalone bracketed section headers like "[Guitar Solo]" or "[Verse 2]".
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") && !strings.Contains(trimmed[1:len(trimmed)-1], "]") {
			continue
		}
		cleaned := musicSectionTagRE.ReplaceAllString(trimmed, " ")
		cleaned = collapseSpaces(cleaned)
		if cleaned == "" {
			continue
		}
		out = append(out, cleaned)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// alignMusicTake aligns cleaned vocal lyrics against outPath and persists
// either the resulting word timestamps or a non-fatal NoticeAlignSkipped
// warning on take. Only context cancellation returns a non-nil error.
func (s *Music) alignMusicTake(ctx context.Context, take core.Take, outPath, rawLyrics, language string, onProgress func(music.Progress)) (core.Take, error) {
	if err := ctx.Err(); err != nil {
		return take, err
	}
	lyrics := StripMusicLyricsTags(rawLyrics)
	if lyrics == "" {
		return take, nil
	}
	if onProgress != nil {
		onProgress(music.Progress{Stage: "aligning", Fraction: 0.95})
	}
	if s.align == nil {
		return s.appendMusicNotice(ctx, take, *alignSkipNotice(core.ErrUnsupported)), nil
	}
	out, err := s.align.Run(ctx, AlignRequest{
		Audio:    outPath,
		Text:     lyrics,
		Language: language,
		TakeID:   take.ID,
	}, func(p jobs.Progress) {
		if onProgress != nil {
			frac := 0.95
			if p.Fraction >= 0 {
				frac = 0.95 + 0.05*min(max(p.Fraction, 0), 1)
			}
			onProgress(music.Progress{Stage: "aligning", Fraction: frac})
		}
	})
	if err != nil {
		if ctx.Err() != nil {
			return take, ctx.Err()
		}
		s.logf("music: align %s: %v", take.ID, err)
		return s.appendMusicNotice(ctx, take, *alignSkipNotice(err)), nil
	}
	if s.takeSvc != nil {
		if updated, err := s.takeSvc.SaveAlignment(ctx, take.ID, out.Model, out.Words); err == nil {
			return updated, nil
		}
	}
	if take.Render == nil {
		take.Render = &core.TakeRender{}
	}
	take.Render.Aligner = out.Model
	if len(out.Words) > 0 {
		cp := make([]core.Word, len(out.Words))
		copy(cp, out.Words)
		take.Render.Words = cp
	}
	if err := s.takes.Put(ctx, take); err == nil && s.bus != nil {
		s.bus.Publish(core.TakeUpdated{Take: take})
	}
	return take, nil
}

func (s *Music) appendMusicNotice(ctx context.Context, take core.Take, notice core.TakeNotice) core.Take {
	if take.Render == nil {
		take.Render = &core.TakeRender{}
	}
	take.Render.Warnings = append(take.Render.Warnings, notice)
	if err := s.takes.Put(ctx, take); err == nil && s.bus != nil {
		s.bus.Publish(core.TakeUpdated{Take: take})
	}
	return take
}
