package services

// Dialogue continuity of stories (plan/story-continuity-plan.md, P0):
//
//   - turn-aware gaps: the silence between two lines follows the turn
//     (the same character going on, an answer to a question, a statement,
//     a sentence left hanging with … or —, narration around dialogue)
//     instead of one fixed gap, in three presets (Production.Pacing);
//   - merged turns: consecutive lines of one character are synthesized as
//     one call, so the delivery flows from one sentence into the next,
//     and split back into lines at the pauses between their sentences
//     (splitMerged), so the read-along, stems and the sidecar still see
//     lines; a turn that cannot be split is made line by line instead;
//   - delivery: a line's direction, its character's persona and the
//     story's scene become an instruction for models that take one
//     (StoryInstruct; Traits.Instruct), nothing for the others.
//
// A document without a pacing (stories made before it existed) renders
// exactly as before: one gap, a call per line.
//
// Files: story_pacing.go (gaps by turn, levelling), story_merge.go
// (merged turns), story_delivery.go (instructions), story_emotion.go
// (emotions: their instructions, smoothing and gaps), story_track.go and
// story_align.go (character tracks).

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hehehai/AudioSmith/internal/text"
)

// Pacing presets (Production.Pacing).
const (
	PacingFixed    = ""         // one gap between all lines (LineGapMs)
	PacingDialogue = "dialogue" // tight turns: a conversation
	PacingReading  = "reading"  // a reading pace
	PacingRelaxed  = "relaxed"  // unhurried
)

// Pacings lists the presets in the order the UI shows them.
var Pacings = []string{PacingDialogue, PacingReading, PacingRelaxed, PacingFixed}

// TurnGaps are the silences (ms) of a pacing preset, by turn.
type TurnGaps struct {
	Same      int // the same character goes on
	Question  int // a character answers a question
	Statement int // a character answers a statement
	Trailing  int // after a line left hanging (… —): an interruption
	Narration int // between narration and dialogue
	Paragraph int // a paragraph break
}

// Turn gaps of the presets. Measured conversation leaves about 200 ms
// between turns (Stivers et al. 2009: turn transitions cluster at
// 0–200 ms); an answer to a question comes quicker than a reply to a
// statement, an interrupted line is cut into, and narration breathes more.
// The engine's own edge silence is trimmed before these are added.
var turnGaps = map[string]TurnGaps{
	PacingDialogue: {Same: 180, Question: 220, Statement: 320, Trailing: 100, Narration: 450, Paragraph: 700},
	PacingReading:  {Same: 280, Question: 350, Statement: 450, Trailing: 180, Narration: 550, Paragraph: 800},
	PacingRelaxed:  {Same: 400, Question: 500, Statement: 650, Trailing: 280, Narration: 750, Paragraph: 1100},
}

// GapsOf are the turn gaps of a pacing preset; ok is false for
// PacingFixed (and unknown presets).
func GapsOf(pacing string) (TurnGaps, bool) {
	g, ok := turnGaps[pacing]
	return g, ok
}

// Turn kinds between two lines (TurnOf).
const (
	TurnSame      = "same"
	TurnQuestion  = "question"
	TurnStatement = "statement"
	TurnTrailing  = "trailing"
	TurnNarration = "narration"
	TurnParagraph = "paragraph"
)

// TurnOf says what kind of turn goes from line prev to line cur.
func TurnOf(prev, cur LineSpec) string {
	end := lineEnding(prev)
	switch {
	case cur.Paragraph:
		return TurnParagraph
	case end == endTrailing:
		return TurnTrailing
	case sameSpeaker(prev, cur):
		return TurnSame
	case prev.Character == "" || cur.Character == "":
		return TurnNarration
	case end == endQuestion:
		return TurnQuestion
	}
	return TurnStatement
}

// TurnGap is the silence (seconds) before line cur under pacing g; an
// explicit PauseAfter of prev wins.
func TurnGap(g TurnGaps, prev, cur LineSpec) float64 {
	if prev.PauseAfter > 0 {
		return float64(prev.PauseAfter) / 1000
	}
	ms := g.Statement
	switch TurnOf(prev, cur) {
	case TurnParagraph:
		ms = g.Paragraph
	case TurnTrailing:
		ms = g.Trailing
	case TurnSame:
		ms = g.Same
	case TurnNarration:
		ms = g.Narration
	case TurnQuestion:
		ms = g.Question
	}
	return float64(ms) / 1000
}

// dialogueTurnGaps are podcast turn-to-turn silences (ms) for consecutive
// SoulX-Podcast turns within the same dialogue segment: each turn already
// keeps ~65 ms of natural onset/release breath at its edges, while normal
// speaker switches breathe instead of crowding together.
var dialogueTurnGaps = TurnGaps{
	Same:      140,
	Question:  160,
	Statement: 260,
	Trailing:  40,
	Narration: 450,
	Paragraph: 700,
}

// shortInterjectionGapMs caps the gap before a quick speaker-change
// reaction ("真的吗？", "对对对！", "Wait, really?") in SoulX dialogue.
const (
	shortInterjectionGapMs    = 80
	dialogueDigestBonusMs     = 120 // after a long point, punchline, laughter, or exclamation
	dialogueTransitionBonusMs = 140 // before a sigh, cough, or throat clearing turn
	dialogueContextBonusMaxMs = 200 // cap when both bonuses stack
)

func lineRawText(l LineSpec) string {
	if len(l.Spans) == 0 {
		return ""
	}
	if len(l.Spans) == 1 {
		return l.Spans[0].Text
	}
	var b strings.Builder
	for _, sp := range l.Spans {
		b.WriteString(sp.Text)
	}
	return b.String()
}

func linePlainText(l LineSpec) string {
	return stripAngleTags(stripTags(lineRawText(l)))
}

// shortInterjection reports whether l is a brief spoken reaction/backchannel
// (at most 6 CJK chars or 3 spaced words, excluding markup tags).
func shortInterjection(l LineSpec) bool {
	if len(l.Spans) == 0 {
		return false
	}
	w, c := text.Count(linePlainText(l))
	return c+w > 0 && c+w*2 <= 6
}

func hasLineNonVerbalTag(l LineSpec) bool {
	_, _, tags := extractSoulXTags(lineRawText(l))
	return len(tags) > 0
}

func hasLineLaughterTag(l LineSpec) bool {
	_, _, tags := extractSoulXTags(lineRawText(l))
	for _, tok := range tags {
		if tok == "<|laughter|>" || tok == "<|chuckling|>" {
			return true
		}
	}
	return false
}

func startsWithTransitionTag(l LineSpec) bool {
	raw := strings.TrimSpace(lineRawText(l))
	if raw == "" {
		return false
	}
	for _, tok := range []string{"<|sigh|>", "<|sighing|>", "<|coughing|>", "<|throat_clearing|>"} {
		if strings.HasPrefix(raw, tok) {
			return true
		}
	}
	var inner string
	switch {
	case strings.HasPrefix(raw, "["):
		if end := strings.IndexByte(raw[1:], ']'); end >= 0 {
			inner = raw[1 : 1+end]
		}
	case strings.HasPrefix(raw, "【"):
		rest := raw[len("【"):]
		if end := strings.Index(rest, "】"); end >= 0 {
			inner = rest[:end]
		}
	}
	if inner == "" {
		return false
	}
	native, ok := soulxNativeTag(inner)
	return ok && (native == "<|sigh|>" || native == "<|coughing|>" || native == "<|throat_clearing|>")
}

func lineEndsExclamation(l LineSpec) bool {
	if len(l.Spans) == 0 {
		return false
	}
	s := stripAngleTags(stripTags(l.Spans[len(l.Spans)-1].Text))
	s = strings.TrimRightFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("\"'”’」』）)]》>", r)
	})
	return strings.HasSuffix(s, "！") || strings.HasSuffix(s, "!")
}

// dialogueContextBonusMs adds natural breathing room on speaker switches
// (not short interjections or trailing interruptions): digestion time after
// long points, laughter or exclamations, and an inhale pause before sighs,
// coughs or throat-clearing transitions.
func dialogueContextBonusMs(prev, cur LineSpec) int {
	bonus := 0
	w, c := text.Count(linePlainText(prev))
	if c >= 30 || w >= 18 || hasLineLaughterTag(prev) || lineEndsExclamation(prev) {
		bonus += dialogueDigestBonusMs
	}
	if startsWithTransitionTag(cur) {
		bonus += dialogueTransitionBonusMs
	}
	return min(bonus, dialogueContextBonusMaxMs)
}

// preserveDynamicsLine reports whether line l carries paralinguistic cues
// or is a brief interjection whose natural quieter dynamics should not be
// boosted flat to full speech loudness by levelGains.
func preserveDynamicsLine(l LineSpec) bool {
	return shortInterjection(l) || hasLineNonVerbalTag(l)
}

// stripAngleTags drops <|...|> native tags from text.
func stripAngleTags(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], "<|") {
			if end := strings.Index(s[i+2:], "|>"); end >= 0 && end <= 32 {
				i += end + 4
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// dialogueTurnGap is the silence (seconds) between two consecutive
// SoulX-Podcast turns in the same segment under pacing, scaled gently for
// Reading/Relaxed presets and emotion pacing. Paragraph/narration breaks
// and explicit PauseAfter keep their standard gaps.
func dialogueTurnGap(pacing string, prev, cur LineSpec, useEmotion bool) float64 {
	if prev.PauseAfter > 0 {
		return float64(prev.PauseAfter) / 1000
	}
	kind := TurnOf(prev, cur)
	if kind == TurnParagraph || kind == TurnNarration {
		g, ok := GapsOf(pacing)
		if !ok {
			g = turnGaps[PacingDialogue]
		}
		gap := TurnGap(g, prev, cur)
		if useEmotion {
			return emotionGap(gap, prev, cur)
		}
		return gap
	}
	ms := dialogueTurnGaps.Statement
	switch kind {
	case TurnTrailing:
		ms = dialogueTurnGaps.Trailing
	case TurnSame:
		ms = dialogueTurnGaps.Same
	case TurnQuestion:
		ms = dialogueTurnGaps.Question
	}
	if !sameSpeaker(prev, cur) && shortInterjection(cur) && ms > shortInterjectionGapMs {
		ms = shortInterjectionGapMs
	} else if !sameSpeaker(prev, cur) && !shortInterjection(cur) && kind != TurnTrailing {
		ms += dialogueContextBonusMs(prev, cur)
	}
	scale := 1.0
	switch pacing {
	case PacingReading:
		scale = 1.4
	case PacingRelaxed:
		scale = 1.9
	}
	gap := math.Round(float64(ms)*scale) / 1000
	if useEmotion && (prev.Emotion != "" || cur.Emotion != "") {
		f := math.Pow(EmotionGapFactor(cur.Emotion, cur.Intensity), 0.6) * math.Pow(EmotionGapFactor(prev.Emotion, prev.Intensity), 0.4)
		if lineEnding(prev) == endTrailing {
			f = min(f, 1)
		}
		gap = math.Round(min(max(gap*f, 0.02), max(gap, emotionGapMax))*1000) / 1000
	}
	return max(gap, 0.02)
}

// sameSpeaker: the same character in the same voice (the last span of
// prev, the first of cur).
func sameSpeaker(prev, cur LineSpec) bool {
	if prev.Character != cur.Character || len(prev.Spans) == 0 || len(cur.Spans) == 0 {
		return false
	}
	return prev.Spans[len(prev.Spans)-1].Voice == cur.Spans[0].Voice
}

// Line endings.
const (
	endNone = iota
	endStatement
	endQuestion
	endTrailing
)

// lineEnding reads how a line ends: its last spoken character (markup
// tags, closing quotes and brackets skipped).
func lineEnding(l LineSpec) int {
	if len(l.Spans) == 0 {
		return endNone
	}
	s := stripTags(l.Spans[len(l.Spans)-1].Text)
	s = strings.TrimRightFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("\"'”’」』）)]》>", r)
	})
	switch {
	case s == "":
		return endNone
	case strings.HasSuffix(s, "…") || strings.HasSuffix(s, "...") || strings.HasSuffix(s, "—") ||
		strings.HasSuffix(s, "--") || strings.HasSuffix(s, "～") || strings.HasSuffix(s, "~"):
		return endTrailing
	case strings.HasSuffix(s, "?") || strings.HasSuffix(s, "？"):
		return endQuestion
	}
	return endStatement
}

// stripTags drops [tags] from markup.
func stripTags(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '[':
			depth++
		case r == ']' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sentenceEnd reports whether markup s ends a sentence (。！？.!?… with
// closing quotes after it): lines that may be merged must, so the turn
// pauses where one line gives way to the next.
func sentenceEnd(s string) bool {
	s = strings.TrimRightFunc(stripTags(s), func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("\"'”’」』）)", r)
	})
	r, _ := utf8.DecodeLastRuneInString(s)
	return strings.ContainsRune("。！？.!?…；;", r)
}

// --- levelling -----------------------------------------------------------------

// Levelling of paced stories: each line is brought toward its
// character's median loudness by levelShare of the difference, at most
// levelMaxDB either way, so one voice does not jump in level from line to
// line (measured: 4–7 LU within one character on Qwen3-TTS) while a
// direction's louder or softer line keeps some of its difference.
const (
	levelShare     = 0.75
	levelMaxDB     = 5.0
	levelSoftMaxDB = 1.5 // cap upward boost on paralinguistic / interjection turns to preserve loudness dynamics
	levelMinS      = 0.4 // shorter lines are not measured
	levelRamp      = 0.01
)

// lineGain is a gain (dB) over a line's place in the chapter (seconds).
type lineGain struct {
	start, end float64
	db         float64
}

// levelGains are the levelling gains of the lines placed at places
// (their characters' keys who), from their measured loudness (LUFS;
// −Inf: not measured).
func levelGains(places []LinePlace, who []string, lufs []float64) []lineGain {
	return levelGainsCapped(places, who, lufs, nil)
}

// levelGainsCapped is levelGains with an optional per-line soft mask:
// marked lines (paralinguistic tags or short interjections) still attenuate
// down to −levelMaxDB when overly loud, but cap upward boost at
// +levelSoftMaxDB so gentle laughs and sighs stay naturally softer than
// full spoken lines.
func levelGainsCapped(places []LinePlace, who []string, lufs []float64, soft []bool) []lineGain {
	by := map[string][]float64{}
	for i, l := range lufs {
		if !math.IsInf(l, 0) && !math.IsNaN(l) {
			by[who[i]] = append(by[who[i]], l)
		}
	}
	median := map[string]float64{}
	for k, v := range by {
		if len(v) < 2 {
			continue
		}
		s := slices.Clone(v)
		slices.Sort(s)
		m := s[len(s)/2]
		if len(s)%2 == 0 {
			m = (s[len(s)/2-1] + s[len(s)/2]) / 2
		}
		median[k] = m
	}
	var out []lineGain
	for i, l := range lufs {
		m, ok := median[who[i]]
		if !ok || math.IsInf(l, 0) || math.IsNaN(l) {
			continue
		}
		upMax := levelMaxDB
		if i < len(soft) && soft[i] {
			upMax = levelSoftMaxDB
		}
		db := min(max(levelShare*(m-l), -levelMaxDB), upMax)
		if math.Abs(db) >= 0.1 {
			out = append(out, lineGain{places[i].Start, places[i].End, math.Round(db*100) / 100})
		}
	}
	return out
}

// gainAt is the levelling gain (linear) at time x: the line's, ramped over
// levelRamp at its edges (which lie in silence), 1 between lines.
func gainAt(gains []lineGain, x float64) float64 {
	for _, g := range gains {
		if x < g.start-levelRamp || x > g.end+levelRamp {
			continue
		}
		f := 1.0
		switch {
		case x < g.start:
			f = (x - (g.start - levelRamp)) / levelRamp
		case x > g.end:
			f = ((g.end + levelRamp) - x) / levelRamp
		}
		return math.Pow(10, g.db*f/20)
	}
	return 1
}
