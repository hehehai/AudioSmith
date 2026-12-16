package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/doc/subtitle"
)

// Transcript export formats.
const (
	ExportTXT     = "txt"
	ExportMD      = "md"
	ExportMDPlain = "md-plain"
	ExportSRT     = "srt"
	ExportVTT     = "vtt"
	ExportASS     = "ass"
	ExportJSON    = "json"
)

// ExportFormats are the formats Export writes, in menu order.
var ExportFormats = []string{ExportTXT, ExportMD, ExportMDPlain, ExportSRT, ExportVTT, ExportASS, ExportJSON}

// ExportExt returns the filename extension (without leading dot) for a
// transcript export format. Both Markdown presets use "md".
func ExportExt(format string) string {
	switch format {
	case ExportMD, ExportMDPlain:
		return "md"
	case ExportASS:
		return "ass"
	default:
		return format
	}
}

// Export writes a transcript as format: plain text (the preferred text:
// the clean-up when there is one; with two or more speakers, one
// paragraph per turn after its speaker's name), Markdown (with timestamps
// or plain paragraphs), SubRip, WebVTT or SubStation Alpha (ASS)
// subtitles cut to Netflix-style limits for its language, or JSON with
// every segment and timed word.
func Export(t core.Transcript, format string) ([]byte, error) {
	switch format {
	case ExportTXT:
		return []byte(PlainText(t) + "\n"), nil
	case ExportMD:
		return []byte(exportMarkdown(t, true)), nil
	case ExportMDPlain:
		return []byte(exportMarkdown(t, false)), nil
	case ExportSRT, ExportVTT, ExportASS:
		cues := Cues(t)
		var b bytes.Buffer
		var err error
		switch format {
		case ExportSRT:
			if len(Speakers(t)) > 1 {
				for i := range cues {
					if cues[i].Speaker != "" {
						cues[i].Text = cues[i].Speaker + ": " + cues[i].Text
					}
				}
			}
			err = subtitle.WriteSRT(&b, cues)
		case ExportVTT:
			err = subtitle.WriteVTT(&b, cues, subtitle.VTTOptions{Speakers: true})
		case ExportASS:
			err = subtitle.WriteASS(&b, cues, subtitle.ASSOptions{Title: t.Title, Font: assFontFor(t.Language)})
		}
		return b.Bytes(), err
	case ExportJSON:
		return exportJSON(t)
	}
	return nil, fmt.Errorf("export: unknown format %q", format)
}

func assFontFor(lang string) string {
	base := strings.ToLower(strings.Split(strings.Split(lang, "-")[0], "_")[0])
	switch base {
	case "zh", "yue":
		return "PingFang SC"
	case "ja":
		return "Hiragino Sans"
	case "ko":
		return "Apple SD Gothic Neo"
	default:
		return ""
	}
}

func formatMDTime(s float64) string {
	n := int(max(s, 0))
	return fmt.Sprintf("%02d:%02d:%02d", n/3600, n/60%60, n%60)
}

func exportMarkdown(t core.Transcript, withTimestamps bool) string {
	var b strings.Builder
	if title := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(t.Title)); title != "" {
		b.WriteString("# ")
		b.WriteString(title)
		b.WriteString("\n\n")
	}
	if withTimestamps {
		wrote := false
		for _, s := range t.Segments {
			txt := strings.TrimSpace(s.Text)
			if txt == "" {
				continue
			}
			if wrote {
				b.WriteString("\n\n")
			}
			wrote = true
			b.WriteByte('[')
			b.WriteString(formatMDTime(s.Start))
			b.WriteString("] ")
			if name := speakerName(t, s.Speaker); name != "" {
				b.WriteString(name)
				b.WriteString(": ")
			}
			b.WriteString(txt)
		}
		if !wrote {
			if body := strings.TrimSpace(t.Preferred()); body != "" {
				b.WriteString(body)
			}
		}
		b.WriteByte('\n')
		return b.String()
	}

	// Plain paragraph Markdown preset (no timestamps).
	if clean := strings.TrimSpace(t.Clean); clean != "" {
		b.WriteString(clean)
		b.WriteByte('\n')
		return b.String()
	}
	if len(Speakers(t)) > 0 {
		var body strings.Builder
		last := ""
		var turn []core.TranscriptSegment
		flush := func() {
			if len(turn) == 0 {
				return
			}
			if body.Len() > 0 {
				body.WriteString("\n\n")
			}
			if last != "" {
				body.WriteString("**")
				body.WriteString(last)
				body.WriteString(":** ")
			}
			body.WriteString(core.Transcript{Segments: turn}.Text())
			turn = nil
		}
		for _, s := range t.Segments {
			if strings.TrimSpace(s.Text) == "" {
				continue
			}
			if name := speakerName(t, s.Speaker); name != last {
				flush()
				last = name
			}
			turn = append(turn, s)
		}
		flush()
		b.WriteString(body.String())
		b.WriteByte('\n')
		return b.String()
	}
	if body := strings.TrimSpace(t.Text()); body != "" {
		b.WriteString(body)
	}
	b.WriteByte('\n')
	return b.String()
}

// Cues are the transcript's subtitles: its segments split into readable
// cues by their word timings (estimated from the text when unknown).
func Cues(t core.Transcript) []subtitle.Cue {
	var segs []subtitle.Segment
	for _, s := range t.Segments {
		txt := strings.TrimSpace(s.Text)
		if txt == "" {
			continue
		}
		seg := subtitle.Segment{Start: secs(s.Start), End: secs(s.End), Text: txt, Speaker: speakerName(t, s.Speaker)}
		if !s.Edited {
			for _, w := range s.Words {
				seg.Words = append(seg.Words, subtitle.Word{Text: w.Text, Start: secs(w.Start), End: secs(w.End)})
			}
		}
		segs = append(segs, seg)
	}
	cues, _ := subtitle.Split(segs, subtitle.Defaults(t.Language))
	return cues
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// Speakers are the transcript's speaker labels in order of appearance.
func Speakers(t core.Transcript) []string {
	var out []string
	for _, s := range t.Segments {
		if s.Speaker != "" && !slices.Contains(out, s.Speaker) {
			out = append(out, s.Speaker)
		}
	}
	return out
}

// PlainText is the transcript as text to copy or save: the preferred
// text, or, when two or more speakers say it and there is no clean-up,
// one paragraph per turn after its speaker's name ("Ana: …"); labels
// given the same name are one speaker.
func PlainText(t core.Transcript) string {
	if t.Clean != "" || len(Speakers(t)) < 2 {
		return t.Preferred()
	}
	var b strings.Builder
	last := ""
	var turn []core.TranscriptSegment
	flush := func() {
		if len(turn) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		if last != "" {
			b.WriteString(last + ": ")
		}
		b.WriteString(core.Transcript{Segments: turn}.Text())
		turn = nil
	}
	for _, s := range t.Segments {
		if strings.TrimSpace(s.Text) == "" {
			continue
		}
		// By name: labels the user gave one name are one person.
		if name := speakerName(t, s.Speaker); name != last {
			flush()
			last = name
		}
		turn = append(turn, s)
	}
	flush()
	return b.String()
}

// speakerName is a speaker label's name, or the label.
func speakerName(t core.Transcript, label string) string {
	if n := t.Speakers[label]; n != "" {
		return n
	}
	return label
}

type jsonWord struct {
	Text  string   `json:"text"`
	Start float64  `json:"start"`
	End   float64  `json:"end"`
	Prob  *float64 `json:"prob,omitempty"`
}

type jsonSegment struct {
	Start   float64    `json:"start"`
	End     float64    `json:"end"`
	Text    string     `json:"text"`
	Speaker string     `json:"speaker,omitempty"`
	Words   []jsonWord `json:"words,omitempty"`
}

type jsonTranscript struct {
	ID       string        `json:"id"`
	Title    string        `json:"title,omitempty"`
	Created  time.Time     `json:"created"`
	Language string        `json:"language,omitempty"`
	Duration float64       `json:"duration"`
	Model    string        `json:"model"`
	Aligner  string        `json:"aligner,omitempty"`
	Text     string        `json:"text"`
	Clean    string        `json:"clean,omitempty"`
	Segments []jsonSegment `json:"segments"`
}

func exportJSON(t core.Transcript) ([]byte, error) {
	out := jsonTranscript{ID: t.ID, Title: t.Title, Created: t.CreatedAt, Language: t.Language, Duration: round3(t.Duration),
		Model: t.Model, Aligner: t.Aligner, Text: t.Text(), Clean: t.Clean, Segments: []jsonSegment{}}
	for _, s := range t.Segments {
		js := jsonSegment{Start: round3(s.Start), End: round3(s.End), Text: s.Text, Speaker: speakerName(t, s.Speaker)}
		if !s.Edited {
			for _, w := range s.Words {
				js.Words = append(js.Words, jsonWord{Text: w.Text, Start: round3(w.Start), End: round3(w.End), Prob: w.Prob})
			}
		}
		out.Segments = append(out.Segments, js)
	}
	b, err := json.MarshalIndent(out, "", "  ")
	return append(b, '\n'), err
}

func round3(f float64) float64 { return float64(int64(f*1000+0.5)) / 1000 }

// ExportAll writes transcripts as one text file, newest first: a header
// line (date, language, title) above each text, "---" between them.
// date formats the header's time (the UI's localized format).
func ExportAll(ts []core.Transcript, date func(time.Time) string) []byte {
	var b strings.Builder
	for i, t := range ts {
		if i > 0 {
			b.WriteString("\n---\n\n")
		}
		head := "[" + date(t.CreatedAt) + "]"
		if t.Language != "" {
			head += " (" + t.Language + ")"
		}
		if t.Title != "" {
			head += " " + t.Title
		}
		b.WriteString(head + "\n" + PlainText(t) + "\n")
	}
	return []byte(b.String())
}
