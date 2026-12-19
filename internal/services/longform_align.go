package services

// Forced word-level alignment for Stories and Audiobook renders: aligns each
// rendered chapter against its placed span texts/offsets, shifts words onto
// the assembled book timeline, and builds AlignOutput for export and preview.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// alignChapter runs forced alignment on a freshly rendered (or reused)
// chapter WAV. Context cancellation aborts the render; any other failure
// returns a non-fatal NoticeAlignSkipped warning so chapter audio is kept.
func (r *renderer) alignChapter(ctx context.Context, job jobs.Job, p *ChapterParams, res *ChapterResult, report func(jobs.Progress)) ([]core.Word, string, *core.TakeNotice, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", nil, err
	}
	aligner := strings.TrimSpace(r.aligner)
	if aligner == "" {
		aligner = DefaultAlignerRepo
	}
	if r.licences != nil {
		if err := r.licences.Check(ctx, aligner); err != nil {
			return nil, "", alignSkipNotice(err), nil
		}
	}
	chunks := chapterAlignChunks(res.Lines)
	text := joinChunkTexts(chunks)
	if text == "" {
		return nil, "", nil, nil
	}
	req := AlignRequest{
		Audio:    p.Output,
		Text:     text,
		Language: resolveAlignLanguage(p.Lang, text),
		Aligner:  aligner,
		Chunks:   chunks,
	}
	out, err := alignCore(ctx, engineCaller{r.engine, r.modelPath}, job, r.tmpDir(), req, report, r.logf)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", nil, ctx.Err()
		}
		r.logf("chapter %s: align %s: %v", job.ID, p.Output, err)
		return nil, "", alignSkipNotice(err), nil
	}
	if len(out.Words) > 0 {
		writeChapterWordsSidecar(p.Output, out.Words, out.Model)
	}
	return out.Words, out.Model, nil, nil
}

// chapterAlignChunks builds chunk boundaries from a chapter's placed spans.
func chapterAlignChunks(lines []LinePlace) []core.TakeChunk {
	var out []core.TakeChunk
	for _, l := range lines {
		for _, sp := range l.Spans {
			txt := cleanAlignText(sp.Text)
			if txt == "" {
				continue
			}
			start := max(sp.Start, 0)
			end := max(sp.End, start)
			out = append(out, core.TakeChunk{Text: txt, Start: start, End: end})
		}
	}
	return out
}

// writeChapterWordsSidecar writes <wav>.words.json (read-along player format),
// ignoring errors since the primary timestamps live in the chapter sidecar.
func writeChapterWordsSidecar(wavPath string, words []core.Word, aligner string) {
	pw := make([]proto.Word, len(words))
	for i, w := range words {
		pw[i] = proto.Word{Text: w.Text, Start: w.Start, End: w.End}
	}
	data, err := json.Marshal(proto.AlignResult{Words: pw, Model: aligner})
	if err != nil {
		return
	}
	_ = writeFileAtomic(wavPath+".words.json", data)
}

// RenderHasWords reports whether a longform render carries word-level timestamps.
func RenderHasWords(body RenderBody) bool {
	if len(body.Words) > 0 {
		return true
	}
	if body.Output != nil && len(body.Output.Words) > 0 {
		return true
	}
	for _, ch := range body.Chapters {
		if len(ch.Words) > 0 {
			return true
		}
	}
	return false
}

// RenderAlignment builds an AlignOutput for a longform render (whole book
// when assembled, or concatenated/shifted chapters).
func RenderAlignment(rec core.Render, body RenderBody) AlignOutput {
	var words []core.Word
	aligner := body.Aligner
	audioPath := ""
	dur := rec.AudioSeconds
	if body.Output != nil {
		audioPath = body.Output.Book
		if body.Output.Seconds > 0 {
			dur = body.Output.Seconds
		}
		if aligner == "" {
			aligner = body.Output.Aligner
		}
		if len(body.Output.Words) > 0 {
			words = body.Output.Words
		}
	}
	if len(words) == 0 && len(body.Words) > 0 {
		words = body.Words
	}
	if len(words) == 0 {
		var offset float64
		for i, ch := range body.Chapters {
			chStart := offset
			if body.Output != nil && i < len(body.Output.Chapters) {
				chStart = body.Output.Chapters[i].Start
			}
			for _, w := range ch.Words {
				words = append(words, core.Word{
					Text:  w.Text,
					Start: round3(w.Start + chStart),
					End:   round3(w.End + chStart),
					Prob:  w.Prob,
				})
			}
			if aligner == "" && ch.Aligner != "" {
				aligner = ch.Aligner
			}
			if audioPath == "" && ch.File != "" {
				audioPath = ch.File
			}
			offset += ch.AudioSeconds
		}
	}
	cp := make([]core.Word, len(words))
	copy(cp, words)
	if dur <= 0 && len(cp) > 0 {
		dur = cp[len(cp)-1].End
	}
	segs := segmentsFromWords(cp, dur)
	text := ""
	if len(segs) > 0 {
		text = core.Transcript{Segments: segs}.Text()
	}
	return AlignOutput{
		Audio:    audioPath,
		Text:     text,
		Language: resolveAlignLanguage(body.Spec.Lang, text),
		Model:    aligner,
		Duration: dur,
		Words:    cp,
		Segments: segs,
	}
}

// LongformAlignWarning returns the first non-fatal alignment skip warning on
// a longform render, or "" when none was recorded.
func LongformAlignWarning(body RenderBody) string {
	var all []core.TakeNotice
	all = append(all, body.Warnings...)
	if body.Output != nil {
		all = append(all, body.Output.Warnings...)
	}
	for _, ch := range body.Chapters {
		all = append(all, ch.Warnings...)
	}
	for _, n := range all {
		if n.Code != NoticeAlignSkipped {
			continue
		}
		if reason := strings.TrimSpace(n.Params["reason"]); reason != "" {
			if code := strings.TrimSpace(n.Params["code"]); code != "" {
				return code + ": " + reason
			}
			return reason
		}
		return "forced alignment was skipped"
	}
	return ""
}
