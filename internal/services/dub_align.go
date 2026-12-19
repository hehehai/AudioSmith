package services

// Forced word-level alignment for Dubbing: aligns a dubbed track's speech
// WAV against its rendered lines (with exact timeline chunk offsets),
// persists track & per-line word timestamps, and builds AlignOutput for
// JSON/LRC/subtitle export and /align preview.

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// alignDubTrack runs forced alignment on a dubbed track's speech-only WAV.
// Context cancellation aborts the mix; any other failure records
// DubWarnAlignSkipped and returns a warning string without failing the audio.
func (s *Dubs) alignDubTrack(ctx context.Context, sc *stageCtx, langCode, speechPath string) ([]dub.Word, map[string][]dub.Word, string, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, "", "", err
	}
	p := sc.p
	t := p.Track(langCode)
	type lineBox struct {
		id         string
		start, end float64
	}
	var chunks []core.TakeChunk
	var boxes []lineBox
	for _, seg := range p.Segments {
		r, ok := t.Lines[seg.ID]
		if !ok || r.File == "" || r.Err != "" {
			continue
		}
		txt := cleanAlignText(r.Text)
		if txt == "" {
			txt = cleanAlignText(p.TextFor(seg, langCode))
		}
		if txt == "" {
			continue
		}
		start := seg.Start
		if r.Start > 0 {
			start = r.Start
		}
		end := start + r.Length
		if end <= start {
			end = seg.End
		}
		chunks = append(chunks, core.TakeChunk{Text: txt, Start: start, End: end})
		boxes = append(boxes, lineBox{id: seg.ID, start: start, end: end})
	}
	alignText := joinChunkTexts(chunks)
	if alignText == "" {
		return nil, nil, "", "", nil
	}

	aligner := strings.TrimSpace(s.cfg.Models().Align)
	if aligner == "" {
		aligner = DefaultAlignerRepo
	}
	var licences core.LicenceService
	tmpDir := filepath.Join(os.TempDir(), "AudioSmith", "align-tmp")
	if s.cfg.Render != nil && s.cfg.Render.render != nil {
		licences = s.cfg.Render.render.licences
		tmpDir = s.cfg.Render.render.tmpDir()
	}
	if licences != nil {
		if err := licences.Check(ctx, aligner); err != nil {
			sc.warn(DubWarnAlignSkipped)
			return nil, nil, "", alignNoticeReason(err), nil
		}
	}

	sc.progress("aligning", 0.9, "")
	req := AlignRequest{
		Audio:    speechPath,
		Text:     alignText,
		Language: resolveAlignLanguage(langCode, alignText),
		Aligner:  aligner,
		Chunks:   chunks,
	}
	report := func(pr jobs.Progress) {
		frac := 0.9
		if pr.Fraction >= 0 {
			frac = 0.9 + 0.1*min(max(pr.Fraction, 0), 1)
		}
		sc.progress("aligning", frac, "")
	}
	var (
		out AlignOutput
		err error
	)
	if sc.job.Spec.Lane == jobs.LaneGPU {
		// Already serialized on LaneGPU by dub_run.go: never nest a LaneGPU wait.
		out, err = alignCore(ctx, engineCaller{s.cfg.Engine, s.cfg.ModelPath}, sc.job, tmpDir, req, report, s.cfg.Logf)
	} else if s.cfg.Align != nil {
		// StageMix was planned on LaneCPU before AlignWords was enabled: route
		// alignment through LaneGPU without colliding with the single-concurrency GPU worker.
		out, err = s.cfg.Align.SubmitAndWait(ctx, req, report)
	} else {
		err = core.ErrUnsupported
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, "", "", ctx.Err()
		}
		s.cfg.Logf("dub %s: align %s: %v", p.ID, langCode, err)
		sc.warn(DubWarnAlignSkipped)
		return nil, nil, "", alignNoticeReason(err), nil
	}

	words := make([]dub.Word, len(out.Words))
	for i, w := range out.Words {
		words[i] = dub.Word{Text: w.Text, Start: round3(w.Start), End: round3(w.End)}
	}
	perLine := map[string][]dub.Word{}
	for _, w := range words {
		mid := (w.Start + w.End) / 2
		for _, b := range boxes {
			if mid >= b.start-0.02 && mid <= b.end+0.02 {
				perLine[b.id] = append(perLine[b.id], w)
				break
			}
		}
	}
	return words, perLine, out.Model, "", nil
}

func alignNoticeReason(err error) string {
	n := alignSkipNotice(err)
	if n == nil {
		return ""
	}
	if reason := strings.TrimSpace(n.Params["reason"]); reason != "" {
		if code := strings.TrimSpace(n.Params["code"]); code != "" {
			return code + ": " + reason
		}
		return reason
	}
	return err.Error()
}

// DubTrackHasWords reports whether langCode (or source when "" / dub.OrigTrack)
// has word-level timestamps on project p.
func DubTrackHasWords(p *dub.Project, langCode string) bool {
	if p == nil {
		return false
	}
	if langCode == "" || langCode == dub.OrigTrack {
		for _, s := range p.Segments {
			if len(s.Words) > 0 {
				return true
			}
		}
		return false
	}
	tr := p.Track(langCode)
	if len(tr.Words) > 0 {
		return true
	}
	for _, r := range tr.Lines {
		if len(r.Words) > 0 {
			return true
		}
	}
	return false
}

// DubTrackAlignment builds an AlignOutput from project p's track langCode
// (or source transcript words when langCode is "" or dub.OrigTrack).
func DubTrackAlignment(p *dub.Project, langCode string) AlignOutput {
	if p == nil {
		return AlignOutput{}
	}
	var words []core.Word
	var aligner, audio string
	dur := p.Source.Duration
	langTag := langCode
	if langCode == "" || langCode == dub.OrigTrack {
		langTag = p.SourceLanguage()
		audio = p.Media.Audio
		for _, s := range p.Segments {
			for _, w := range s.Words {
				words = append(words, core.Word{Text: w.Text, Start: w.Start, End: w.End})
			}
		}
	} else {
		tr := p.Track(langCode)
		aligner = tr.Aligner
		audio = tr.Speech
		if audio == "" {
			audio = tr.File
		}
		if tr.Seconds > 0 {
			dur = tr.Seconds
		}
		if len(tr.Words) > 0 {
			for _, w := range tr.Words {
				words = append(words, core.Word{Text: w.Text, Start: w.Start, End: w.End})
			}
		} else {
			for _, s := range p.Segments {
				if r, ok := tr.Lines[s.ID]; ok {
					for _, w := range r.Words {
						words = append(words, core.Word{Text: w.Text, Start: w.Start, End: w.End})
					}
				}
			}
		}
	}
	if dur <= 0 && len(words) > 0 {
		dur = words[len(words)-1].End
	}
	segs := segmentsFromWords(words, dur)
	text := ""
	if len(segs) > 0 {
		text = core.Transcript{Segments: segs}.Text()
	}
	return AlignOutput{
		Audio:    audio,
		Text:     text,
		Language: resolveAlignLanguage(langTag, text),
		Model:    aligner,
		Duration: dur,
		Words:    words,
		Segments: segs,
	}
}
