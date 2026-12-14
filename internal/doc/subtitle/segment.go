package subtitle

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/hehehai/AudioSmith/internal/text"
)

// Segment is a transcribed or translated stretch of speech: one speaker,
// with word timings when the aligner produced them.
type Segment struct {
	Start, End time.Duration
	Text       string
	Words      []Word // optional; estimated from Text when empty
	Speaker    string
}

// SegmentOptions are the readability limits Split enforces.
type SegmentOptions struct {
	MaxCharsPerLine int           // 42 (CJK 13–16)
	MaxLines        int           // 2
	MaxCPS          float64       // characters per second: 17 (zh 9, ja 4, ko 12)
	MinDuration     time.Duration // 5/6 s
	MaxDuration     time.Duration // 7 s
	MinGap          time.Duration // between cues: 2 frames at 24 fps
	MaxPause        time.Duration // a silence this long between words ends a cue: 1.5 s
}

// Defaults returns Netflix-style limits for a language (BCP-47).
func Defaults(lang string) SegmentOptions {
	o := SegmentOptions{
		MaxCharsPerLine: 42, MaxLines: 2, MaxCPS: 17,
		MinDuration: 833 * time.Millisecond, MaxDuration: 7 * time.Second,
		MinGap: 83 * time.Millisecond, MaxPause: 1500 * time.Millisecond,
	}
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(lang, "_", "-")), "-")
	switch base {
	case "zh", "yue", "cmn", "wuu":
		o.MaxCharsPerLine, o.MaxCPS = 16, 9
	case "ja":
		o.MaxCharsPerLine, o.MaxCPS = 13, 4
	case "ko":
		o.MaxCharsPerLine, o.MaxCPS = 16, 12
	}
	return o
}

func (o SegmentOptions) withDefaults() SegmentOptions {
	d := Defaults("")
	if o.MaxCharsPerLine <= 0 {
		o.MaxCharsPerLine = d.MaxCharsPerLine
	}
	if o.MaxLines <= 0 {
		o.MaxLines = d.MaxLines
	}
	if o.MaxCPS <= 0 {
		o.MaxCPS = d.MaxCPS
	}
	if o.MinDuration <= 0 {
		o.MinDuration = d.MinDuration
	}
	if o.MaxDuration <= 0 {
		o.MaxDuration = d.MaxDuration
	}
	if o.MinGap < 0 {
		o.MinGap = 0
	}
	if o.MaxPause <= 0 {
		o.MaxPause = d.MaxPause
	}
	return o
}

// CodeCPS flags a cue read faster than MaxCPS even after extending it into
// the following silence. Params: index (0-based), cps (one decimal).
const CodeCPS = "subtitle.reading_speed"

// Split turns timed segments into cues that respect opt: at most
// MaxLines lines of MaxCharsPerLine, at most MaxDuration on screen,
// breaking preferably at sentence ends, then clause marks; never across
// segments (speaker turns) or long pauses. Short cues are extended into
// the silence that follows (up to MinGap before the next cue) to reach
// MinDuration and MaxCPS; cues still too fast are reported.
func Split(segs []Segment, opt SegmentOptions) ([]Cue, []text.Diagnostic) {
	o := opt.withDefaults()
	var cues []Cue
	for _, s := range segs {
		words := s.Words
		if len(words) == 0 {
			words = estimateWords(s)
		}
		cues = append(cues, segmentWords(words, s.Speaker, o)...)
	}
	return cues, fixTiming(cues, o)
}

func segmentWords(words []Word, speaker string, o SegmentOptions) []Cue {
	var out []Cue
	var cur []Word
	emit := func(ws []Word) {
		if len(ws) == 0 {
			return
		}
		t := JoinWords(ws)
		lines, ok := BreakLines(t, o.MaxCharsPerLine, o.MaxLines)
		if !ok {
			lines = hardWrap(t, o.MaxCharsPerLine)
		}
		out = append(out, Cue{Start: ws[0].Start, End: ws[len(ws)-1].End, Text: strings.Join(lines, "\n"),
			Words: append([]Word(nil), ws...), Speaker: speaker})
	}
	fits := func(ws []Word) bool {
		return ws[len(ws)-1].End-ws[0].Start <= o.MaxDuration &&
			linesFit([]rune(oneLine(JoinWords(ws))), o.MaxCharsPerLine, o.MaxLines)
	}
	for _, w := range words {
		if strings.TrimSpace(w.Text) == "" {
			continue
		}
		if len(cur) > 0 && w.Start-cur[len(cur)-1].End >= o.MaxPause {
			emit(cur)
			cur = cur[:0]
		}
		cur = append(cur, w)
		if len(cur) > 1 && !fits(cur) {
			k := splitPoint(cur[:len(cur)-1])
			emit(cur[:k])
			cur = cur[k:]
			if len(cur) > 1 && !fits(cur) {
				emit(cur[:len(cur)-1])
				cur = cur[len(cur)-1:]
			}
		}
		// End the cue at a sentence end once it holds a line's worth.
		if endsSentence(w.Text) && utf8.RuneCountInString(JoinWords(cur)) >= o.MaxCharsPerLine/2 {
			emit(cur)
			cur = cur[:0]
		}
	}
	emit(cur)
	return out
}

// splitPoint picks where a full cue should end: after the last clause or
// sentence mark in its second half, else after its last word.
func splitPoint(ws []Word) int {
	for k := len(ws) - 1; k >= (len(ws)+1)/2 && k > 0; k-- {
		if endsClause(ws[k-1].Text) {
			return k
		}
	}
	return len(ws)
}

func lastRune(s string) rune {
	s = strings.TrimRightFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(`"'”’」』)）»`, r)
	})
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func endsSentence(s string) bool { return strings.ContainsRune(".!?。！？…‼⁇", lastRune(s)) }

func endsClause(s string) bool {
	return endsSentence(s) || strings.ContainsRune(",;:，、；：—–", lastRune(s))
}

// estimateWords splits a segment's text into words (characters in CJK)
// and spreads its duration over them by length.
func estimateWords(s Segment) []Word {
	if !utf8.ValidString(s.Text) {
		s.Text = string([]rune(s.Text))
	}
	var out []Word
	total := 0
	for f := range strings.FieldsSeq(s.Text) {
		start := 0
		prevUnspaced := false
		for i, r := range f {
			// Punctuation attaches to the previous token. Unspaced
			// letters start a token and also end one before Latin text.
			punct := isPunct(r)
			unspaced := !punct && text.IsUnspaced(r)
			if i > 0 && (unspaced || prevUnspaced && !punct) {
				out = append(out, Word{Text: f[start:i]})
				start = i
			}
			prevUnspaced = unspaced
			total++
		}
		out = append(out, Word{Text: f[start:]})
	}
	at := s.Start
	acc := 0
	for i := range out {
		out[i].Start = at
		acc += utf8.RuneCountInString(out[i].Text)
		at = s.Start + time.Duration(int64(s.End-s.Start)*int64(acc)/int64(total))
		out[i].End = at
	}
	return out
}

func isPunct(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

// fixTiming extends short or fast cues into the following silence and
// trims overlaps, then reports cues that are still too fast.
func fixTiming(cues []Cue, o SegmentOptions) []text.Diagnostic {
	var ds []text.Diagnostic
	for i := range cues {
		c := &cues[i]
		limit := time.Duration(1<<62 - 1)
		if i+1 < len(cues) {
			limit = cues[i+1].Start - o.MinGap
		}
		chars := utf8.RuneCountInString(c.Text) - strings.Count(c.Text, "\n")
		need := max(o.MinDuration, time.Duration(float64(chars)/o.MaxCPS*float64(time.Second)))
		need = min(need, o.MaxDuration)
		if c.End-c.Start < need {
			c.End = max(c.End, min(c.Start+need, limit))
		}
		if c.End > limit && limit > c.Start {
			c.End = limit
		}
		if d := c.End - c.Start; d > 0 {
			if cps := float64(chars) / d.Seconds(); cps > o.MaxCPS+0.05 {
				ds = append(ds, text.Diagnostic{Code: CodeCPS, Severity: text.Info,
					Params: map[string]string{"index": strconv.Itoa(i), "cps": strconv.FormatFloat(cps, 'f', 1, 64)}})
			}
		}
	}
	return ds
}

// BreakLines splits s into at most maxLines lines of at most maxChars
// runes, at spaces or between CJK characters. With two lines it prefers a
// break after punctuation, balanced lengths and a longer bottom line, and
// avoids leaving a function word at a line end. ok is false when s cannot
// fit.
func BreakLines(s string, maxChars, maxLines int) ([]string, bool) {
	s = oneLine(s)
	if utf8.RuneCountInString(s) <= maxChars {
		return []string{s}, true
	}
	if maxLines < 2 || maxChars < 1 {
		return nil, false
	}
	var lines []string
	r := []rune(s)
	for len(r) > maxChars {
		best, bestScore := -1, 1<<30
		for p := 1; p <= maxChars; p++ {
			rest := afterBreak(r, p)
			if !canBreak(r, p) || !linesFit(rest, maxChars, maxLines-1) {
				continue
			}
			n2 := len(rest)
			score := abs(p - n2)
			if p > n2 {
				score += 2 // prefer a bottom-heavy pair
			}
			if n2 > maxChars {
				score += 20 // needs a third line
			}
			l1 := string(r[:p])
			switch {
			case endsSentence(l1):
				score -= 12
			case endsClause(l1):
				score -= 8
			}
			if i := strings.LastIndexByte(l1, ' '); i >= 0 && weakWords[strings.ToLower(l1[i+1:])] {
				score += 10
			}
			first, _, _ := strings.Cut(string(rest), " ")
			if conjunctions[strings.ToLower(first)] {
				score -= 6 // "…store / and bought…"
			}
			if score < bestScore {
				best, bestScore = p, score
			}
		}
		if best < 0 {
			return nil, false
		}
		lines = append(lines, string(r[:best]))
		r = afterBreak(r, best)
		maxLines--
	}
	return append(lines, string(r)), true
}

// linesFit needs no scoring: taking the last legal break leaves the shortest
// possible suffix. Test growing cues and candidate suffixes without rendering
// every possible arrangement of their lines. Input has single spaces only.
func linesFit(r []rune, width, lines int) bool {
	for len(r) > width {
		if lines <= 1 {
			return false
		}
		p := width
		for p > 0 && !canBreak(r, p) {
			p--
		}
		if p == 0 {
			return false
		}
		r = afterBreak(r, p)
		lines--
	}
	return true
}

func afterBreak(r []rune, p int) []rune {
	if r[p] == ' ' {
		p++
	}
	return r[p:]
}

// canBreak: at a space, or between two characters of an unspaced script
// (not before closing punctuation, not after opening punctuation).
func canBreak(r []rune, p int) bool {
	a, b := r[p-1], r[p]
	if b == ' ' {
		return true
	}
	if a == ' ' {
		return false
	}
	if !(text.IsUnspaced(a) || text.IsUnspaced(b)) {
		return false
	}
	if strings.ContainsRune("，。、；：！？）」』》〉】”’…,.;:!?)", b) || strings.ContainsRune("（「『《〈【“‘(", a) {
		return false
	}
	return true
}

var weakWords = map[string]bool{
	"a": true, "an": true, "the": true, "of": true, "to": true, "and": true, "in": true, "on": true, "at": true,
	"for": true, "with": true, "but": true, "or": true, "my": true, "your": true, "his": true, "her": true,
	"de": true, "la": true, "le": true, "les": true, "el": true, "los": true, "las": true, "un": true, "une": true,
	"der": true, "die": true, "das": true, "und": true, "y": true, "et": true,
}

var conjunctions = map[string]bool{
	"and": true, "but": true, "or": true, "so": true, "because": true, "that": true, "which": true, "who": true,
	"when": true, "where": true, "if": true, "while": true, "than": true, "y": true, "pero": true, "que": true,
	"et": true, "mais": true, "qui": true, "und": true, "aber": true, "dass": true, "weil": true,
}

func hardWrap(s string, maxChars int) []string {
	var out []string
	r := []rune(s)
	for len(r) > maxChars {
		out = append(out, strings.TrimSpace(string(r[:maxChars])))
		r = r[maxChars:]
	}
	if t := strings.TrimSpace(string(r)); t != "" {
		out = append(out, t)
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
