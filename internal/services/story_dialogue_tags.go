package services

// SoulX-Podcast paralinguistic tag handling (extracted from
// story_dialogue.go): bracket/alias normalisation, W0 redundant laughter
// word stripping, W2 mid-sentence auto-tag insertion, and per-speaker
// auto-laughter cooldown.

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hehehai/AudioSmith/internal/text"
	"github.com/hehehai/AudioSmith/internal/text/markup"
)

// dialogueLaughCooldown is the minimum distance (in segment turns) before
// DialogueTags auto-injects another <|laughter|> for the same speaker, so
// SoulX-Podcast's KV context does not copy-paste identical laughter bursts.
const dialogueLaughCooldown = 3

// dialogueTag is the non-verbal tag Production.DialogueTags puts into the
// dialogue model's text (the words never change): laughter for clear joy,
// a sigh for clear sadness.
func dialogueTag(l LineSpec) string {
	if l.Intensity < IntensityMedium {
		return ""
	}
	switch l.Emotion {
	case EmotionHappy, EmotionExcited:
		return "<|laughter|>"
	case EmotionSad, EmotionHurt, EmotionApologetic:
		return "<|sigh|>"
	}
	return ""
}

// soulxCanonicalTags maps canonical non-verbal tag names
// (markup.CanonicalNonVerbal) to SoulX-Podcast's native special tokens.
// Empirical evaluation on SoulX-Podcast 1.7B (#290) showed <|chuckling|>
// frequently hallucinates at turn start whereas <|laughter|> reliably
// voices natural laughter, so chuckle maps to <|laughter|> here (hand-written
// <|chuckling|> still passes through via soulxNativeTags).
var soulxCanonicalTags = map[string]string{
	"laughter":        "<|laughter|>",
	"chuckle":         "<|laughter|>",
	"sigh":            "<|sigh|>",
	"breath":          "<|breathing|>",
	"cough":           "<|coughing|>",
	"throat_clearing": "<|throat_clearing|>",
}

// soulxNativeTags are SoulX-Podcast's native paralinguistic special tokens
// accepted directly in script text.
var soulxNativeTags = map[string]bool{
	"<|laughter|>":        true,
	"<|sigh|>":            true,
	"<|breathing|>":       true,
	"<|coughing|>":        true,
	"<|chuckling|>":       true,
	"<|sighing|>":         true,
	"<|throat_clearing|>": true,
}

// soulxNativeTag resolves an English or multilingual non-verbal tag name
// (without brackets) via markup.CanonicalNonVerbal to SoulX-Podcast's
// native token.
func soulxNativeTag(inner string) (string, bool) {
	canon, ok := markup.CanonicalNonVerbal(inner)
	if !ok {
		return "", false
	}
	native, ok := soulxCanonicalTags[canon]
	return native, ok
}

// isSoulXBracketTag reports whether a bracketed tag (e.g. "[laughter]",
// "[轻笑]", "【轻笑】") is supported by SoulX-Podcast.
func isSoulXBracketTag(tag string) bool {
	var inner string
	switch {
	case strings.HasPrefix(tag, "[") && strings.HasSuffix(tag, "]"):
		inner = tag[1 : len(tag)-1]
	case strings.HasPrefix(tag, "【") && strings.HasSuffix(tag, "】"):
		inner = strings.TrimSuffix(strings.TrimPrefix(tag, "【"), "】")
	default:
		return false
	}
	_, ok := soulxNativeTag(inner)
	return ok
}

// extractSoulXTags finds SoulX-Podcast paralinguistic tags ([laughter],
// [chuckle], [sigh], [breath], [cough], [throat_clearing], their common
// multilingual aliases in […] or 【…】, and native <|...|> tokens) in raw,
// returning a stripped version for clean spoken text / ASR checks, a
// placeholder-protected version for normalisation and lexicon lowering,
// and the list of canonical native tags. Inline [[word|say]] overrides
// are left untouched.
func extractSoulXTags(raw string) (stripped, protected string, tags []string) {
	var st, pr strings.Builder
	for i := 0; i < len(raw); {
		if strings.HasPrefix(raw[i:], "[[") {
			if end := strings.Index(raw[i+2:], "]]"); end >= 0 {
				seg := raw[i : i+2+end+2]
				st.WriteString(seg)
				pr.WriteString(seg)
				i += len(seg)
				continue
			}
		}
		if raw[i] == '[' {
			if end := strings.IndexByte(raw[i+1:], ']'); end >= 0 {
				inner := raw[i+1 : i+1+end]
				if !strings.ContainsAny(inner, "[\n\r") {
					if native, ok := soulxNativeTag(inner); ok {
						st.WriteByte(' ')
						fmt.Fprintf(&pr, "[[sx|\uE000%d\uE001]]", len(tags))
						tags = append(tags, native)
						i += end + 2
						continue
					}
				}
			}
		}
		if strings.HasPrefix(raw[i:], "【") {
			bodyStart := i + len("【")
			if end := strings.Index(raw[bodyStart:], "】"); end >= 0 {
				inner := raw[bodyStart : bodyStart+end]
				if !strings.ContainsAny(inner, "【\n\r") {
					if native, ok := soulxNativeTag(inner); ok {
						st.WriteByte(' ')
						fmt.Fprintf(&pr, "[[sx|\uE000%d\uE001]]", len(tags))
						tags = append(tags, native)
						i = bodyStart + end + len("】")
						continue
					}
				}
			}
		}
		if strings.HasPrefix(raw[i:], "<|") {
			if end := strings.Index(raw[i+2:], "|>"); end >= 0 && end <= 32 {
				tok := raw[i : i+2+end+2]
				if soulxNativeTags[tok] {
					st.WriteByte(' ')
					fmt.Fprintf(&pr, "[[sx|\uE000%d\uE001]]", len(tags))
					tags = append(tags, tok)
					i += len(tok)
					continue
				}
			}
		}
		st.WriteByte(raw[i])
		pr.WriteByte(raw[i])
		i++
	}
	if len(tags) == 0 {
		return raw, raw, nil
	}
	return st.String(), pr.String(), tags
}

// restoreSoulXTags substitutes extractSoulXTags placeholders back to
// SoulX-Podcast's native <|...|> tokens.
func restoreSoulXTags(s string, tags []string) string {
	for idx, tok := range tags {
		s = strings.ReplaceAll(s, fmt.Sprintf("\uE000%d\uE001", idx), tok)
	}
	return s
}

// countSoulXTags returns how many native SoulX paralinguistic tokens s has.
func countSoulXTags(s string) int {
	n := 0
	for i := 0; i < len(s); {
		j := strings.Index(s[i:], "<|")
		if j < 0 {
			break
		}
		i += j
		end := strings.Index(s[i+2:], "|>")
		if end >= 0 && end <= 32 && soulxNativeTags[s[i:i+2+end+2]] {
			n++
			i += end + 4
			continue
		}
		i += 2
	}
	return n
}

// hasSoulXTag reports whether s already contains a SoulX native tag.
func hasSoulXTag(s string) bool { return countSoulXTags(s) > 0 }

// --- W0 redundant laughter stripping & W2 mid-sentence tag insertion ----------

var (
	reCJKColloquialLaugh   = regexp.MustCompile(`哈{2,}|呵{2,}|嘿{2,}|嘻{2,}`)
	reLatinColloquialLaugh = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:(?:ha){2,}h?|(?:he){2,}h?)(?:$|[^a-z])`)
	reCJKTrailingLaugh     = regexp.MustCompile(`(?:哈{2,}|呵{2,}|嘿{2,}|嘻{2,})$`)
	reCJKLeadingLaugh      = regexp.MustCompile(`^(?:哈{2,}|呵{2,}|嘿{2,}|嘻{2,})`)
	reLatinTrailingLaugh   = regexp.MustCompile(`(?i)(?:(?:ha){2,}h?|(?:he){2,}h?)$`)
	reLatinLeadingLaugh    = regexp.MustCompile(`(?i)^(?:(?:ha){2,}h?|(?:he){2,}h?)`)
)

// containsColloquialLaughter reports whether s contains written colloquial
// laughter words ("哈哈", "呵呵", "嘿嘿", "嘻嘻", "haha", "hehe", etc.).
func containsColloquialLaughter(s string) bool {
	return reCJKColloquialLaugh.MatchString(s) || reLatinColloquialLaugh.MatchString(s)
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIWord(b byte) bool {
	return isASCIILetter(b) || (b >= '0' && b <= '9')
}

func isLaughSepRune(r rune) bool {
	return r == ' ' || r == '\t' || strings.ContainsRune(",，、!！~～", r)
}

func endsWithClausePunct(s string) bool {
	s = strings.TrimRight(s, " \t")
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return strings.ContainsRune("，,、！!？?。.—…；;：:", r)
}

// cleanSoulXLaughter removes colloquial laughter words ("哈哈", "呵呵",
// "嘿嘿", "嘻嘻", "haha", "hehe", …) immediately adjacent to <|laughter|>
// tokens (W0 anti-pattern) in both directions and keeps the ASR-facing say
// text aligned with the cleaned spoken text. Plain text without <|laughter|>
// is returned untouched.
func cleanSoulXLaughter(tagged, say string) (string, string) {
	const tok = "<|laughter|>"
	if !strings.Contains(tagged, tok) {
		return tagged, say
	}
	parts := strings.Split(tagged, tok)
	for i := 0; i < len(parts)-1; i++ {
		parts[i] = stripTrailingLaughWords(parts[i])
		parts[i+1] = stripLeadingLaughWords(parts[i+1], strings.TrimSpace(parts[i]) != "")
	}
	cleaned := strings.Join(parts, tok)
	if cleaned == tagged {
		return tagged, say
	}
	return cleaned, sayFromSoulXTagged(cleaned)
}

func stripTrailingLaughWords(prefix string) string {
	for {
		next, ok := stripOneTrailingLaughWord(prefix)
		if !ok {
			return prefix
		}
		prefix = next
	}
}

func stripOneTrailingLaughWord(prefix string) (string, bool) {
	sepStart := len(prefix)
	for sepStart > 0 {
		r, size := utf8.DecodeLastRuneInString(prefix[:sepStart])
		if !isLaughSepRune(r) {
			break
		}
		sepStart -= size
	}
	core, sep := prefix[:sepStart], prefix[sepStart:]
	if core == "" {
		return prefix, false
	}
	laughStart := -1
	if loc := reCJKTrailingLaugh.FindStringIndex(core); loc != nil {
		laughStart = loc[0]
	} else if loc := reLatinTrailingLaugh.FindStringIndex(core); loc != nil {
		if loc[0] == 0 || !isASCIILetter(core[loc[0]-1]) {
			laughStart = loc[0]
		}
	}
	if laughStart < 0 {
		return prefix, false
	}
	before := core[:laughStart]
	if strings.TrimSpace(before) == "" {
		return "", true
	}
	if endsWithClausePunct(before) {
		return before, true
	}
	if strings.Trim(sep, " \t") != "" {
		return strings.TrimRight(before, " \t") + sep, true
	}
	return before, true
}

func stripLeadingLaughWords(suffix string, hasBefore bool) string {
	for {
		next, ok := stripOneLeadingLaughWord(suffix, hasBefore)
		if !ok {
			return suffix
		}
		suffix = next
	}
}

func stripOneLeadingLaughWord(suffix string, hasBefore bool) (string, bool) {
	sepEnd := 0
	for sepEnd < len(suffix) {
		r, size := utf8.DecodeRuneInString(suffix[sepEnd:])
		if !isLaughSepRune(r) {
			break
		}
		sepEnd += size
	}
	rest := suffix[sepEnd:]
	if rest == "" {
		return suffix, false
	}
	laughEnd := -1
	if loc := reCJKLeadingLaugh.FindStringIndex(rest); loc != nil {
		laughEnd = loc[1]
	} else if loc := reLatinLeadingLaugh.FindStringIndex(rest); loc != nil {
		if loc[1] == len(rest) || !isASCIILetter(rest[loc[1]]) {
			laughEnd = loc[1]
		}
	}
	if laughEnd < 0 {
		return suffix, false
	}
	after := rest[laughEnd:]
	afterSepEnd := 0
	for afterSepEnd < len(after) {
		r, size := utf8.DecodeRuneInString(after[afterSepEnd:])
		if !isLaughSepRune(r) {
			break
		}
		afterSepEnd += size
	}
	afterSep, tail := after[:afterSepEnd], after[afterSepEnd:]
	if tail != "" {
		return tail, true
	}
	if hasBefore {
		if strings.ContainsRune(afterSep, '！') {
			return "！", true
		}
		if strings.ContainsRune(afterSep, '!') {
			return "!", true
		}
	}
	return "", true
}

// sayFromSoulXTagged derives clean spoken text for ASR checks from a
// SoulX-tagged turn after tag cleaning, preserving word separation across
// removed ASCII-adjacent tokens.
func sayFromSoulXTagged(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], "<|") {
			if end := strings.Index(s[i+2:], "|>"); end >= 0 && end <= 32 {
				tok := s[i : i+2+end+2]
				if soulxNativeTags[tok] {
					next := i + len(tok)
					if b.Len() > 0 && next < len(s) && isASCIIWord(s[i-1]) && isASCIIWord(s[next]) {
						b.WriteByte(' ')
					}
					i = next
					continue
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	// Collapse redundant ASCII spaces introduced by tag stripping.
	out := b.String()
	for strings.Contains(out, "  ") {
		out = strings.ReplaceAll(out, "  ", " ")
	}
	return strings.TrimSpace(out)
}

// insertDialogueTag inserts an auto-generated SoulX tag (from DialogueTags)
// into text using empirical placement rules:
//   - <|sigh|>: allowed at turn start (or right after an opening "唉"/"哎"
//     clause delimiter so it sounds natural).
//   - <|laughter|>: never forced onto turn start (W1 mechanical bursts) and
//     never stacked onto written laughter words; embedded only after a short
//     lead-in clause punctuation (W2: 1–10 CJK chars or 1–4 Latin words
//     followed by clause punctuation and substantive remaining speech).
func insertDialogueTag(s, tag string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || tag == "" {
		return s, false
	}
	switch tag {
	case "<|sigh|>":
		if pos, ok := sighAfterInterjection(trimmed); ok {
			return trimmed[:pos] + tag + trimmed[pos:], true
		}
		return tag + trimmed, true
	case "<|laughter|>":
		if containsColloquialLaughter(trimmed) {
			return s, false
		}
		pos, ok := findLaughterAnchor(trimmed)
		if !ok {
			return s, false
		}
		return trimmed[:pos] + tag + trimmed[pos:], true
	default:
		return tag + trimmed, true
	}
}

func sighAfterInterjection(s string) (int, bool) {
	r, size := utf8.DecodeRuneInString(s)
	if r != '唉' && r != '哎' {
		return 0, false
	}
	i := size
	punct := false
	for i < len(s) {
		if strings.HasPrefix(s[i:], "...") {
			punct = true
			i += 3
			continue
		}
		if strings.HasPrefix(s[i:], "--") {
			punct = true
			i += 2
			continue
		}
		nr, ns := utf8.DecodeRuneInString(s[i:])
		if strings.ContainsRune("，,！!、—…", nr) {
			punct = true
			i += ns
			continue
		}
		if unicode.IsSpace(nr) && punct {
			i += ns
			continue
		}
		break
	}
	if !punct || !hasSpeech(s[i:]) {
		return 0, false
	}
	return i, true
}

func findLaughterAnchor(s string) (int, bool) {
	for i := 0; i < len(s); {
		pLen := 0
		if strings.HasPrefix(s[i:], "...") {
			pLen = 3
		} else if strings.HasPrefix(s[i:], "--") {
			pLen = 2
		} else {
			r, size := utf8.DecodeRuneInString(s[i:])
			if strings.ContainsRune("，,！!？?、—…", r) {
				pLen = size
			} else {
				i += size
				continue
			}
		}
		lead := s[:i]
		after := i + pLen
		for after < len(s) {
			if strings.HasPrefix(s[after:], "...") {
				after += 3
				continue
			}
			if strings.HasPrefix(s[after:], "--") {
				after += 2
				continue
			}
			r, size := utf8.DecodeRuneInString(s[after:])
			if strings.ContainsRune("，,！!？?、—…", r) || r == ' ' || r == '\t' {
				after += size
				continue
			}
			break
		}
		if !hasSpeech(s[after:]) {
			return 0, false
		}
		w, c := text.Count(lead)
		if c+w == 0 {
			return 0, false
		}
		switch {
		case c > 0 && w == 0:
			if c <= 10 {
				return after, true
			}
		case c == 0 && w > 0:
			if w <= 4 {
				return after, true
			}
		default:
			if c <= 10 && w <= 4 && c+w*2 <= 10 {
				return after, true
			}
		}
		return 0, false
	}
	return 0, false
}
