package services

// Multi-format alignment exporters (JSON, SRT, VTT, ASS, LRC, Markdown) and
// TakeAlignment for building an AlignOutput from a stored core.Take.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/hehehai/AudioSmith/internal/core"
)

// Alignment export format identifiers.
const (
	AlignFormatJSON = "json"
	AlignFormatSRT  = "srt"
	AlignFormatVTT  = "vtt"
	AlignFormatASS  = "ass"
	AlignFormatLRC  = "lrc"
	AlignFormatMD   = "md"
)

// AlignFormats lists every format ExportAlignment supports, in menu order.
var AlignFormats = []string{
	AlignFormatSRT,
	AlignFormatVTT,
	AlignFormatASS,
	AlignFormatLRC,
	AlignFormatMD,
	AlignFormatJSON,
}

// AlignExportExt returns the filename extension (without leading dot) for
// an alignment export format.
func AlignExportExt(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case AlignFormatJSON:
		return "json"
	case AlignFormatSRT:
		return "srt"
	case AlignFormatVTT:
		return "vtt"
	case AlignFormatASS:
		return "ass"
	case AlignFormatLRC:
		return "lrc"
	case AlignFormatMD:
		return "md"
	default:
		return strings.ToLower(strings.TrimSpace(format))
	}
}

// ExportAlignment formats out in format (json, srt, vtt, ass, lrc, md).
// title is written into formats that support a title header (ASS, MD, LRC,
// and optionally JSON).
func ExportAlignment(out AlignOutput, format, title string) ([]byte, error) {
	segs := out.Segments
	if len(segs) == 0 && len(out.Words) > 0 {
		segs = segmentsFromWords(out.Words, out.Duration)
	}
	text := strings.TrimSpace(out.Text)
	if text == "" && len(segs) > 0 {
		text = core.Transcript{Segments: segs}.Text()
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case AlignFormatJSON:
		return exportAlignJSON(out, segs, text, title)
	case AlignFormatSRT:
		tr := core.Transcript{Title: title, Language: out.Language, Duration: out.Duration, Segments: segs, Raw: text}
		return Export(tr, ExportSRT)
	case AlignFormatVTT:
		tr := core.Transcript{Title: title, Language: out.Language, Duration: out.Duration, Segments: segs, Raw: text}
		return Export(tr, ExportVTT)
	case AlignFormatASS:
		tr := core.Transcript{Title: title, Language: out.Language, Duration: out.Duration, Segments: segs, Raw: text}
		return Export(tr, ExportASS)
	case AlignFormatMD:
		tr := core.Transcript{Title: title, Language: out.Language, Duration: out.Duration, Segments: segs, Raw: text}
		return Export(tr, ExportMD)
	case AlignFormatLRC:
		return exportAlignLRC(segs, title), nil
	default:
		return nil, fmt.Errorf("export alignment: unknown format %q", format)
	}
}

type alignJSONOutput struct {
	Title    string        `json:"title,omitempty"`
	Text     string        `json:"text"`
	Language string        `json:"language,omitempty"`
	Model    string        `json:"model,omitempty"`
	Duration float64       `json:"duration"`
	Words    []jsonWord    `json:"words"`
	Segments []jsonSegment `json:"segments"`
}

func exportAlignJSON(out AlignOutput, segs []core.Segment, text, title string) ([]byte, error) {
	j := alignJSONOutput{
		Title:    strings.TrimSpace(title),
		Text:     text,
		Language: out.Language,
		Model:    out.Model,
		Duration: round3(out.Duration),
		Words:    []jsonWord{},
		Segments: []jsonSegment{},
	}
	words := out.Words
	if len(words) == 0 {
		for _, s := range segs {
			words = append(words, s.Words...)
		}
	}
	for _, w := range words {
		j.Words = append(j.Words, jsonWord{Text: w.Text, Start: round3(w.Start), End: round3(w.End), Prob: w.Prob})
	}
	for _, s := range segs {
		js := jsonSegment{Start: round3(s.Start), End: round3(s.End), Text: s.Text, Speaker: s.Speaker}
		for _, w := range s.Words {
			js.Words = append(js.Words, jsonWord{Text: w.Text, Start: round3(w.Start), End: round3(w.End), Prob: w.Prob})
		}
		j.Segments = append(j.Segments, js)
	}
	b, err := json.MarshalIndent(j, "", "  ")
	return append(b, '\n'), err
}

func exportAlignLRC(segs []core.Segment, title string) []byte {
	var b strings.Builder
	if t := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(title)); t != "" {
		b.WriteString("[ti:")
		b.WriteString(t)
		b.WriteString("]\n")
	}
	for _, s := range segs {
		txt := collapseSpaces(strings.NewReplacer("\r", " ", "\n", " ").Replace(s.Text))
		if txt == "" {
			continue
		}
		b.WriteString(formatLRCTime(s.Start))
		b.WriteString(txt)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// formatLRCTime formats seconds as standard LRC "[mm:ss.xx]".
func formatLRCTime(s float64) string {
	if s < 0 {
		s = 0
	}
	cs := int64(math.Round(s * 100))
	return fmt.Sprintf("[%02d:%02d.%02d]", cs/6000, (cs/100)%60, cs%100)
}

// TakeAlignment builds an AlignOutput from take t, shifting timestamps by
// -offset and clamping them to [0, maxSeconds] (maxSeconds <= 0 uses the
// take's remaining duration). It prefers t.Render.Words and falls back to
// t.Render.Chunks as segments when word timestamps are absent.
func TakeAlignment(t core.Take, offset, maxSeconds float64) AlignOutput {
	if offset < 0 {
		offset = 0
	}
	dur := max(t.AudioSeconds-offset, 0)
	if maxSeconds > 0 && (dur == 0 || maxSeconds < dur) {
		dur = maxSeconds
	}
	hi := maxSeconds
	if hi <= 0 {
		hi = dur
	}

	out := AlignOutput{
		Audio:    t.File,
		Duration: dur,
	}
	if t.Render != nil {
		out.Model = t.Render.Aligner
	}

	if t.Render != nil && len(t.Render.Words) > 0 {
		var words []core.Word
		for _, w := range t.Render.Words {
			start := w.Start - offset
			end := w.End - offset
			if end < 0 || (offset > 0 && end <= 0) {
				continue
			}
			if maxSeconds > 0 && start >= maxSeconds {
				continue
			}
			if start < 0 {
				start = 0
			}
			if hi > 0 && end > hi {
				end = hi
			}
			if end < start {
				end = start
			}
			words = append(words, core.Word{Text: w.Text, Start: start, End: end, Prob: w.Prob})
		}
		out.Words = words
		out.Segments = segmentsFromWords(words, hi)
		if out.Duration == 0 && len(words) > 0 {
			out.Duration = words[len(words)-1].End
		}
		if len(out.Segments) > 0 {
			out.Text = core.Transcript{Segments: out.Segments}.Text()
		} else {
			out.Text = takeAlignFallbackText(t)
		}
		out.Language = resolveAlignLanguage(t.Language, out.Text)
		return out
	}

	if t.Render != nil && len(t.Render.Chunks) > 0 {
		var segs []core.Segment
		for _, c := range t.Render.Chunks {
			txt := strings.TrimSpace(c.Text)
			if txt == "" {
				continue
			}
			start := c.Start - offset
			end := c.End - offset
			if end < 0 || (offset > 0 && end <= 0) {
				continue
			}
			if maxSeconds > 0 && start >= maxSeconds {
				continue
			}
			if start < 0 {
				start = 0
			}
			if hi > 0 && end > hi {
				end = hi
			}
			if end < start {
				end = start
			}
			segs = append(segs, core.Segment{Start: start, End: end, Text: txt})
		}
		out.Segments = segs
		if out.Duration == 0 && len(segs) > 0 {
			out.Duration = segs[len(segs)-1].End
		}
		if len(segs) > 0 {
			out.Text = core.Transcript{Segments: segs}.Text()
		} else {
			out.Text = cleanAlignText(t.Text)
		}
		out.Language = resolveAlignLanguage(t.Language, out.Text)
		return out
	}

	out.Text = takeAlignFallbackText(t)
	out.Language = resolveAlignLanguage(t.Language, out.Text)
	return out
}

func takeAlignFallbackText(t core.Take) string {
	if t.Music != nil && strings.TrimSpace(t.Music.Lyrics) != "" {
		if stripped := StripMusicLyricsTags(t.Music.Lyrics); stripped != "" {
			return stripped
		}
	}
	return cleanAlignText(t.Text)
}

// segmentsFromWords groups timed words into natural segments on sentence
// boundaries, pauses, and maximum segment length.
func segmentsFromWords(words []core.Word, duration float64) []core.Segment {
	if len(words) == 0 {
		return nil
	}
	clamp := func(v float64) float64 {
		v = max(v, 0)
		if duration > 0 {
			v = min(v, duration)
		}
		return v
	}
	var out []core.Segment
	var cur []core.Word
	flush := func() {
		if len(cur) == 0 {
			return
		}
		seg := core.Segment{
			Start: clamp(cur[0].Start),
			End:   clamp(cur[len(cur)-1].End),
			Words: make([]core.Word, len(cur)),
		}
		var b strings.Builder
		for i, w := range cur {
			txt := strings.TrimSpace(w.Text)
			if i > 0 && spaced(cur[i-1].Text, txt) {
				b.WriteByte(' ')
			}
			b.WriteString(txt)
			s := clamp(w.Start)
			e := max(clamp(w.End), s)
			seg.Words[i] = core.Word{Text: txt, Start: s, End: e, Prob: w.Prob}
		}
		seg.Text = b.String()
		seg.End = max(seg.End, seg.Start)
		out = append(out, seg)
		cur = nil
	}
	for i, w := range words {
		if strings.TrimSpace(w.Text) == "" {
			continue
		}
		cur = append(cur, w)
		if i == len(words)-1 {
			break
		}
		next := words[i+1]
		switch {
		case endsSentence(w.Text):
			flush()
		case len(cur) >= 2 && next.Start-w.End >= sentencePause:
			flush()
		case w.End-cur[0].Start >= maxSentence && (endsClause(w.Text) || next.Start-w.End >= 0.3):
			flush()
		case w.End-cur[0].Start >= 2*maxSentence:
			flush()
		}
	}
	flush()
	return out
}
