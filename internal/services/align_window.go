package services

// Audio decoding, long-audio windowing, markup stripping, language
// inference, and segment assembly for forced alignment (split from align.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/lang"
	"github.com/hehehai/AudioSmith/internal/text"
	"github.com/hehehai/AudioSmith/internal/text/markup"
	"github.com/hehehai/AudioSmith/internal/text/normalize"
)

// prepareAlignAudio returns a Go-readable WAV path for in and its duration.
// Non-WAV (or unreadable WAV) files are decoded via media.decode into a
// temporary 16 kHz mono WAV removed by cleanup.
func prepareAlignAudio(ctx context.Context, caller engineCaller, job jobs.Job, tmpDir, in string, report func(jobs.Progress)) (wavPath string, duration float64, cleanup func(), err error) {
	noop := func() {}
	if _, statErr := os.Stat(in); statErr != nil {
		data, _ := json.Marshal(map[string]string{"path": in})
		return "", 0, noop, &jobs.Error{Code: proto.CodeFileNotFound, Message: statErr.Error(), Data: data}
	}
	if strings.EqualFold(filepath.Ext(in), ".wav") {
		if wf, openErr := wav.Open(in); openErr == nil {
			f := wf.Format()
			if f.Rate > 0 {
				duration = float64(wf.Frames()) / float64(f.Rate)
			}
			wf.Close()
			return in, duration, noop, nil
		}
	}
	if tmpDir == "" {
		tmpDir = os.TempDir()
	}
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return "", 0, noop, err
	}
	tf, err := os.CreateTemp(tmpDir, "align-decode-*.wav")
	if err != nil {
		return "", 0, noop, err
	}
	outPath := tf.Name()
	tf.Close()
	cleanup = func() { os.Remove(outPath) }

	report(jobs.Progress{Stage: "decoding", Fraction: -1})
	dp := proto.DecodeParams{
		Input:      in,
		Output:     proto.Output{Path: outPath, Format: "wav", Bits: 16},
		SampleRate: AlignRate,
		Channels:   1,
	}
	var dr proto.DecodeResult
	if err := caller.call(ctx, job, proto.MethodMediaDecode, "", &dp, nil, &dr, func(p jobs.Progress) {
		p.Stage = "decoding"
		report(p)
	}); err != nil {
		cleanup()
		return "", 0, noop, err
	}
	duration = dr.AudioSeconds
	if duration <= 0 {
		if wf, openErr := wav.Open(outPath); openErr == nil {
			if f := wf.Format(); f.Rate > 0 {
				duration = float64(wf.Frames()) / float64(f.Rate)
			}
			wf.Close()
		}
	}
	return outPath, duration, cleanup, nil
}

// runAlignWindows aligns base.Audio window by window, writing each window
// to a temporary WAV inside tmpDir, shifting returned word times by the
// window's offset, and falling back to a single call if base.Audio cannot
// be opened for slicing.
func runAlignWindows(ctx context.Context, caller engineCaller, job jobs.Job, tmpDir string, base proto.AlignParams, wins []alignWindow, report func(jobs.Progress), logf func(string, ...any)) ([]proto.Word, error) {
	audio, err := wav.Open(base.Audio)
	if err != nil {
		logf("align: cannot slice %s for windowing (%v); falling back to single call", base.Audio, err)
		var res proto.AlignResult
		p := base
		if err := caller.call(ctx, job, proto.MethodSTTAlign, base.Model, &p, &p.ModelPath, &res, func(pr jobs.Progress) {
			pr.Stage = "aligning"
			report(pr)
		}); err != nil {
			return nil, err
		}
		return res.Words, nil
	}
	defer audio.Close()

	if tmpDir == "" {
		tmpDir = os.TempDir()
	}
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	rate := float64(audio.Format().Rate)
	var words []proto.Word
	n := len(wins)
	for i, w := range wins {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.TrimSpace(w.text) == "" || w.end <= w.start {
			continue
		}
		from, to := int(math.Round(w.start*rate)), int(math.Round(w.end*rate))
		if to <= from {
			continue
		}
		piece, err := readSpan(audio, from, to)
		if err != nil {
			return nil, err
		}
		tf, err := os.CreateTemp(tmpDir, fmt.Sprintf("align-win-%d-*.wav", i))
		if err != nil {
			return nil, err
		}
		winPath := tf.Name()
		tf.Close()
		if err := wav.WriteFile(winPath, piece, wav.PCM16, wav.Options{}); err != nil {
			os.Remove(winPath)
			return nil, err
		}
		p := base
		p.Audio, p.Text = winPath, w.text
		var res proto.AlignResult
		err = caller.call(ctx, job, proto.MethodSTTAlign, base.Model, &p, &p.ModelPath, &res, func(pr jobs.Progress) {
			pr.Stage = "aligning"
			pr.Fraction = windowFraction(pr.Fraction, i, n)
			report(pr)
		})
		os.Remove(winPath)
		if err != nil {
			return nil, err
		}
		for _, wd := range res.Words {
			wd.Start = min(max(wd.Start+w.start, w.start), w.end)
			wd.End = min(max(wd.End+w.start, wd.Start), w.end)
			words = append(words, wd)
		}
	}
	return words, nil
}

func chunksToProtoSegments(chunks []core.TakeChunk) []proto.Segment {
	var segs []proto.Segment
	for _, c := range chunks {
		txt := cleanAlignText(c.Text)
		if txt != "" && c.End > c.Start {
			segs = append(segs, proto.Segment{Start: c.Start, End: c.End, Text: txt})
		}
	}
	return segs
}

// estimateAlignWindows splits cleanText into sentence/line units weighted
// by estimated speaking time and groups them into windows of roughly
// targetSec seconds across [0, duration].
func estimateAlignWindows(cleanText string, duration, targetSec float64) []alignWindow {
	if duration <= AlignSingleMaxSeconds || targetSec <= 0 {
		return nil
	}
	units := splitAlignUnits(cleanText)
	if len(units) < 2 {
		return nil
	}
	weights := make([]float64, len(units))
	total := 0.0
	for i, u := range units {
		w, c := text.Count(u)
		est := text.Estimate(w, c).Seconds()
		if est <= 0 {
			est = float64(max(utf8.RuneCountInString(u), 1)) * 0.2
		}
		weights[i] = est
		total += est
	}
	if total <= 0 {
		return nil
	}

	var out []alignWindow
	var buf []string
	winStart := 0.0
	acc := 0.0
	for i, u := range units {
		uDur := duration * (weights[i] / total)
		if len(buf) > 0 && acc+uDur > targetSec {
			end := min(winStart+acc, duration)
			out = append(out, alignWindow{start: winStart, end: end, text: joinAlignUnits(buf)})
			winStart = end
			buf = nil
			acc = 0
		}
		buf = append(buf, u)
		acc += uDur
	}
	if len(buf) > 0 {
		out = append(out, alignWindow{start: winStart, end: duration, text: joinAlignUnits(buf)})
	}
	if len(out) < 2 {
		return nil
	}
	out[0].start = 0
	for i := 1; i < len(out); i++ {
		out[i].start = out[i-1].end
	}
	out[len(out)-1].end = duration
	return out
}

// splitAlignUnits breaks text into sentences and lines for proportional
// window estimation.
func splitAlignUnits(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		rs := []rune(line)
		start := 0
		for i := 0; i < len(rs); i++ {
			if !strings.ContainsRune(".!?。！？…", rs[i]) {
				continue
			}
			j := i
			for j+1 < len(rs) && strings.ContainsRune(".!?。！？…\"'”’)」』】", rs[j+1]) {
				j++
			}
			if part := strings.TrimSpace(string(rs[start : j+1])); part != "" {
				out = append(out, part)
			}
			i = j
			start = j + 1
		}
		if start < len(rs) {
			if part := strings.TrimSpace(string(rs[start:])); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func joinAlignUnits(units []string) string {
	var b strings.Builder
	var last string
	for _, u := range units {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if b.Len() > 0 && spaced(last, u) {
			b.WriteByte(' ')
		}
		b.WriteString(u)
		last = u
	}
	return b.String()
}

func joinChunkTexts(chunks []core.TakeChunk) string {
	units := make([]string, 0, len(chunks))
	for _, c := range chunks {
		if t := cleanAlignText(c.Text); t != "" {
			units = append(units, t)
		}
	}
	return joinAlignUnits(units)
}

// cleanAlignText strips AudioSmith speech markup ([pause ...], [voice:...],
// [slow]...[/slow], non-verbal tags, dialogue markers) while keeping spoken
// text, punctuation, and line/paragraph breaks.
func cleanAlignText(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	doc := markup.Parse(raw, &markup.Options{NoChapters: true})
	var b strings.Builder
	needSpace := false
	writePart := func(part string) {
		if part == "" {
			return
		}
		if needSpace && b.Len() > 0 {
			last, _ := utf8.DecodeLastRuneInString(b.String())
			first, _ := utf8.DecodeRuneInString(part)
			if !unicode.IsSpace(last) && !unicode.IsSpace(first) && !unspacedRune(last) && !unspacedRune(first) && !isPunctRune(first) {
				b.WriteByte(' ')
			}
		}
		needSpace = false
		b.WriteString(part)
	}
	for _, tok := range doc.Tokens {
		switch tok.Kind {
		case markup.Text:
			writePart(tok.Text)
		case markup.Override:
			if tok.Text != "" {
				writePart(tok.Text)
			} else {
				writePart(tok.Say)
			}
		case markup.Paragraph:
			needSpace = false
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n\n") {
				if strings.HasSuffix(b.String(), "\n") {
					b.WriteByte('\n')
				} else {
					b.WriteString("\n\n")
				}
			}
		default:
			if b.Len() > 0 {
				needSpace = true
			}
		}
	}
	return normalizeAlignWhitespace(b.String())
}

func normalizeAlignWhitespace(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var out []string
	blank := false
	for _, line := range lines {
		clean := collapseSpaces(line)
		if clean == "" {
			if len(out) > 0 && !blank {
				out = append(out, "")
				blank = true
			}
			continue
		}
		out = append(out, clean)
		blank = false
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

func collapseSpaces(s string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

// resolveAlignLanguage normalizes an explicit language tag/name via
// internal/lang or guesses it from the text script when empty or "auto".
func resolveAlignLanguage(langTag, text string) string {
	tag := strings.TrimSpace(langTag)
	if tag != "" && !strings.EqualFold(tag, "auto") {
		if c := lang.Canonical(tag); c != "" {
			return c
		}
		if hits := lang.Search(tag); len(hits) > 0 && lang.Fold(hits[0].Name) == lang.Fold(tag) {
			return hits[0].Code
		}
		return tag
	}
	return normalize.Guess(text)
}

// buildAlignSegments maps aligner words back onto cleanText (preserving
// punctuation and capitalization), splitting naturally on line breaks,
// sentence punctuation, and pauses.
func buildAlignSegments(cleanText string, rawWords []proto.Word, duration float64) ([]core.Word, []core.Segment) {
	var lineSegs []proto.Segment
	lineIdx := 0
	for _, line := range strings.Split(cleanText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lineSegs = append(lineSegs, proto.Segment{
			Start:   0,
			End:     duration,
			Text:    line,
			Speaker: strconv.Itoa(lineIdx),
		})
		lineIdx++
	}
	segs := BuildSegments(lineSegs, rawWords, duration)
	var allWords []core.Word
	for i := range segs {
		segs[i].Speaker = ""
		allWords = append(allWords, segs[i].Words...)
	}
	if len(allWords) == 0 && len(rawWords) > 0 {
		for _, w := range rawWords {
			allWords = append(allWords, core.Word{Text: w.Text, Start: w.Start, End: w.End, Prob: w.Prob})
		}
		segs = segmentsFromWords(allWords, duration)
	}
	return allWords, segs
}
