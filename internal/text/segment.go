package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// DefaultMaxChars is the TTS chunk limit (runes) when Options.MaxChars is 0.
const DefaultMaxChars = 800

// Mode chooses what one chunk holds.
type Mode uint8

const (
	// Pack packs whole sentences into chunks of at most MaxChars: the TTS
	// default, few chunks with natural boundaries.
	Pack Mode = iota
	// Sentences makes one chunk per sentence (Stories "split by sentences").
	Sentences
	// Paragraphs makes one chunk per paragraph.
	Paragraphs
	// Chapters makes one chunk per chapter body; "# Title" headings are
	// chunks of their own in every mode.
	Chapters
)

// Options configure Chunks.
type Options struct {
	Mode Mode
	// MaxChars caps a chunk's length in runes: 0 means DefaultMaxChars, a
	// negative value means no cap. Oversized sentences are cut at a clause
	// mark, then a line break, then a space, then anywhere outside a tag.
	MaxChars int
	// CrossParagraphs lets Pack fill a chunk across blank lines. Headings
	// still break chunks.
	CrossParagraphs bool
}

// Cut says how a chunk's end was chosen.
type Cut uint8

const (
	CutNatural Cut = iota // end of a sentence, paragraph or text
	CutClause             // at a comma, semicolon, colon or dash
	CutLine               // at a line break inside a paragraph
	CutSpace              // between words
	CutHard               // anywhere (no better place in the window)
)

// Chunk is one piece of a script, with its source offsets for highlighting
// and caching. Text is src[Start:End]: trimmed, otherwise verbatim (it may
// still contain line breaks and tags).
type Chunk struct {
	Span
	Text      string
	Paragraph int  // index of the paragraph the chunk starts in
	Heading   bool // a "# Title" line
	Cut       Cut
}

// Paragraph is a block of text separated from the next by a blank line.
type Paragraph struct {
	Span
	Heading bool // a "# Title" line, always its own paragraph
}

// Chunks splits src into chunks according to opt. It never splits inside a
// bracket tag ("[pause 1.5s]") or an override ("[[word|say]]"); a single tag
// longer than MaxChars becomes an oversized chunk rather than being cut.
func Chunks(src string, opt Options) []Chunk {
	max := opt.MaxChars
	if max == 0 {
		max = DefaultMaxChars
	}
	var tags []Span
	if max > 0 || opt.Mode == Sentences {
		tags = Tags(src)
	}
	var out []Chunk
	var cur Chunk
	curRunes := 0
	flush := func() {
		if cur.Len() > 0 {
			cur.Text = cur.Of(src)
			out = append(out, cur)
			cur = Chunk{}
		}
	}
	cross := opt.Mode == Chapters || (opt.CrossParagraphs && opt.Mode != Paragraphs && opt.Mode != Sentences)
	for i, p := range Paras(src) {
		if p.Heading {
			flush()
			out = append(out, Chunk{Span: p.Span, Text: p.Of(src), Paragraph: i, Heading: true})
			continue
		}
		// Keep only the last piece pending. Its starting paragraph survives
		// packing across blank lines, without looking up offsets again.
		add := func(s Span) {
			n := 0
			if max > 0 {
				n = utf8.RuneCountInString(s.Of(src))
			}
			if cur.Len() > 0 {
				if max < 0 {
					cur.End = s.End
					return
				}
				total := curRunes + utf8.RuneCountInString(src[cur.End:s.Start]) + n
				if total <= max {
					cur.End, curRunes = s.End, total
					return
				}
				flush()
			}
			cur = Chunk{Span: s, Paragraph: i}
			curRunes = n
			if max > 0 && n > max {
				for {
					cut, kind := nextCut(src, cur.Span, max, tags)
					if cut >= cur.End {
						break
					}
					cur.Span = Span{cur.Start, cut}.TrimSpace(src)
					cur.Cut = kind
					flush()
					cur = Chunk{Span: Span{cut, s.End}.TrimSpace(src), Paragraph: i}
				}
				curRunes = utf8.RuneCountInString(cur.Of(src))
			}
			if opt.Mode == Sentences {
				flush()
			}
		}
		if max < 0 && opt.Mode != Sentences {
			add(p.Span)
		} else {
			sentenceSpans(src, p.Span, tags, add)
		}
		if !cross {
			flush()
		}
	}
	flush()
	return out
}

// SentenceSpans returns the sentences of src, trimmed, in order.
func SentenceSpans(src string) []Span {
	tags := Tags(src)
	var out []Span
	for _, p := range Paras(src) {
		sentenceSpans(src, p.Span, tags, func(s Span) { out = append(out, s) })
	}
	return out
}

// Paras splits src into paragraphs at blank lines. When src has no blank
// line at all, every non-empty line is a paragraph (a script typed one line
// per thought). "# Title" lines are always paragraphs of their own.
func Paras(src string) []Paragraph {
	// Leading blank lines don't change how the following lines are grouped.
	grouped := false
	for line := range strings.Lines(strings.TrimLeftFunc(src, unicode.IsSpace)) {
		if strings.TrimSpace(line) == "" {
			grouped = true
			break
		}
	}
	var out []Paragraph
	off := 0
	join := false
	for line := range strings.Lines(src) {
		sp := Span{off, off + len(line)}.TrimSpace(src)
		off += len(line)
		if sp.Len() == 0 {
			join = false
			continue
		}
		heading := IsHeading(strings.TrimSuffix(line, "\n"))
		if join && !heading {
			out[len(out)-1].End = sp.End
		} else {
			out = append(out, Paragraph{Span: sp, Heading: heading})
		}
		join = grouped && !heading
	}
	return out
}

// IsHeading reports whether line is a chapter heading: "#" alone or "#"
// followed by a space. "##" and deeper are body text.
func IsHeading(line string) bool {
	line = strings.TrimRight(line, " \t\r")
	return line == "#" || strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "#\t")
}

// inTag returns the tag containing byte offset i (strictly inside: after
// its first byte), if any.
func inTag(tags []Span, i int) (Span, bool) {
	// Tags are sorted; binary search for the last tag starting before i.
	lo, hi := 0, len(tags)
	for lo < hi {
		m := (lo + hi) / 2
		if tags[m].Start < i {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo > 0 && i < tags[lo-1].End {
		return tags[lo-1], true
	}
	return Span{}, false
}

func isTerminator(r rune) bool {
	switch r {
	case '.', '!', '?', '。', '！', '？', '｡', '‼', '⁇', '⁈', '⁉', '؟', '۔', '।', '॥', '።', '፧', '᙮', '꓿':
		return true
	}
	return false
}

// isWideTerminator: a terminator that ends a sentence even when glued to
// the next character (CJK and other scripts written without spaces).
func isWideTerminator(r rune) bool {
	switch r {
	case '。', '！', '？', '｡', '।', '॥', '።', '፧':
		return true
	}
	return false
}

func isCloser(r rune) bool {
	switch r {
	case '"', '\'', '”', '’', '」', '』', '）', ')', '》', '〉', '】', '〕', '»', '›', '〞', '＂', '］':
		return true
	}
	return false
}

func isClauseMark(r rune) bool {
	switch r {
	case ',', ';', ':', '，', '、', '；', '：', '—', '–', '…', '‥', '·', '،', '؛', '၊', '።':
		return true
	}
	return false
}

// abbreviations that end with a period without ending a sentence
// (compared lower-case, without the final period).
var abbreviations = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "dr": true, "prof": true, "st": true, "jr": true, "sr": true,
	"vs": true, "etc": true, "e.g": true, "i.e": true, "no": true, "fig": true, "vol": true, "approx": true,
	"inc": true, "ltd": true, "co": true, "mt": true, "gen": true, "gov": true, "col": true, "capt": true,
	"lt": true, "sgt": true, "rev": true, "hon": true, "ave": true, "blvd": true, "dept": true, "est": true,
	"sra": true, "srta": true, "dra": true, "ud": true, "uds": true, "núm": true, "pág": true,
	"mme": true, "mlle": true, "env": true, "cf": true, "p": true, "pp": true,
	"z.b": true, "bzw": true, "ca": true, "nr": true, "hr": true, "fr": true, "s": true, "d.h": true, "u.a": true,
	"jan": true, "feb": true, "mar": true, "apr": true, "jun": true, "jul": true, "aug": true, "sep": true,
	"sept": true, "oct": true, "nov": true, "dec": true,
}

// sentenceSpans splits one paragraph into sentences.
func sentenceSpans(src string, para Span, tags []Span, emit func(Span)) {
	start := para.Start
	i := para.Start
	for i < para.End {
		if src[i] == '[' {
			if t, ok := inTag(tags, i+1); ok && t.Start == i {
				i = t.End
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(src[i:para.End])
		if !isTerminator(r) {
			i += n
			continue
		}
		// Swallow a run of terminators and closing quotes/brackets.
		j := i + n
		for j < para.End {
			r2, n2 := utf8.DecodeRuneInString(src[j:para.End])
			if isTerminator(r2) || isCloser(r2) {
				j += n2
				continue
			}
			break
		}
		if sentenceEnds(src, para, i, j, r) {
			if sp := (Span{start, j}).TrimSpace(src); sp.Len() > 0 {
				emit(sp)
			}
			start = j
		}
		i = j
	}
	if sp := (Span{start, para.End}).TrimSpace(src); sp.Len() > 0 {
		emit(sp)
	}
}

// sentenceEnds decides whether the terminator r at i (with closers up to
// j) ends a sentence.
func sentenceEnds(src string, para Span, i, j int, r rune) bool {
	if j >= para.End {
		return true
	}
	next, _ := utf8.DecodeRuneInString(src[j:para.End])
	if isWideTerminator(r) {
		return true
	}
	if IsUnspaced(next) {
		return true // "Hello.你好"
	}
	if !unicode.IsSpace(next) {
		return false // "3.14", "example.com", "e.g.x"
	}
	// Look at the next word.
	k := j
	for k < para.End {
		r2, n2 := utf8.DecodeRuneInString(src[k:para.End])
		if !unicode.IsSpace(r2) {
			break
		}
		k += n2
	}
	if k < para.End {
		nr, _ := utf8.DecodeRuneInString(src[k:para.End])
		if unicode.IsLower(nr) {
			return false // "e.g. this", "Yahoo! is"
		}
	}
	if r != '.' {
		return true
	}
	// The word before the period.
	w := i
	for w > para.Start {
		pr, pn := utf8.DecodeLastRuneInString(src[para.Start:w])
		if !(unicode.IsLetter(pr) || pr == '.') {
			break
		}
		w -= pn
	}
	word := src[w:i]
	if word == "" {
		return true
	}
	if utf8.RuneCountInString(word) == 1 {
		if wr, _ := utf8.DecodeRuneInString(word); unicode.IsUpper(wr) {
			return false // an initial: "J. K. Rowling"
		}
	}
	return !abbreviations[strings.ToLower(word)]
}

// nextCut scans just one window, not the whole remaining sentence. Prefer
// a clause, line or word boundary in the last 60% of the window.
func nextCut(src string, rest Span, max int, tags []Span) (int, Cut) {
	minCut := rest.Start
	n := 0
	for off := range rest.Of(src) {
		if n == max {
			return bestCut(src, rest, minCut, rest.Start+off, tags)
		}
		if n == max*2/5 {
			minCut = rest.Start + off
		}
		n++
	}
	return rest.End, CutNatural
}

// bestCut picks the cut position (a byte offset where the next piece
// starts) in (minCut, lim] of rest.
func bestCut(src string, rest Span, minCut, lim int, tags []Span) (int, Cut) {
	best := [4]int{-1, -1, -1, -1} // clause, line, space, hard
	for i := minCut; i <= lim && i < rest.End; {
		if t, ok := inTag(tags, i); ok {
			i = t.End
			continue
		}
		r, n := utf8.DecodeRuneInString(src[i:rest.End])
		after := i + n
		switch {
		case isClauseMark(r) && after <= lim:
			j := after
			for j < rest.End {
				r2, n2 := utf8.DecodeRuneInString(src[j:rest.End])
				if !isCloser(r2) {
					break
				}
				j += n2
			}
			if j <= lim {
				best[0] = j
			}
		case r == '\n':
			best[1] = i
		case unicode.IsSpace(r):
			best[2] = i
		}
		if i > rest.Start && !unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Mc, r) {
			best[3] = i
		}
		i = after
	}
	for k, c := range best {
		if c > rest.Start {
			return c, Cut(k + 1)
		}
	}
	// No candidate in the window: the window ends inside a tag that starts
	// at rest.Start; cut after the tag.
	if t, ok := inTag(tags, lim); ok {
		if t.Start > rest.Start {
			return t.Start, CutHard
		}
		return t.End, CutHard
	}
	return lim, CutHard
}
