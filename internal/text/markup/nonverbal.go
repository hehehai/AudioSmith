package markup

import (
	"strings"

	"github.com/hehehai/AudioSmith/internal/text"
)

// CanonicalNonVerbal normalises a paralinguistic tag name or multilingual
// alias (English, Chinese, Japanese, Spanish; case-insensitive, trimmed)
// to its canonical English tag name ("laughter", "chuckle", "sigh",
// "breath", "cough", "throat_clearing").
func CanonicalNonVerbal(raw string) (string, bool) {
	return text.CanonicalNonVerbal(raw)
}

// ResolveNonVerbal resolves raw against a model's allowed non-verbal tag
// list (lower-case names, with or without brackets). A nil allowed slice
// accepts any normalised tag. When the canonical tag is "chuckle" and the
// model supports "laughter" but not "chuckle", it gently downgrades to
// "laughter".
func ResolveNonVerbal(raw string, allowed []string) (string, bool) {
	name := strings.Trim(strings.ToLower(strings.TrimSpace(raw)), "[] ")
	if name == "" {
		return "", false
	}
	if canon, ok := CanonicalNonVerbal(name); ok {
		name = canon
	}
	if allowed == nil {
		return name, true
	}
	hasLaughter := false
	for _, a := range allowed {
		k := strings.Trim(strings.ToLower(strings.TrimSpace(a)), "[] ")
		if k == name {
			return name, true
		}
		if k == "laughter" {
			hasLaughter = true
		}
	}
	if name == "chuckle" && hasLaughter {
		return "laughter", true
	}
	return "", false
}

// resolveNonVerbalMap matches inner against parser's allowed non-verbal set,
// supporting exact entries, multilingual aliases via CanonicalNonVerbal, and
// gentle chuckle → laughter downgrade.
func resolveNonVerbalMap(inner string, allowed map[string]bool) (string, bool) {
	low := strings.ToLower(strings.TrimSpace(inner))
	if low == "" {
		return "", false
	}
	if allowed[low] {
		return low, true
	}
	if canon, ok := CanonicalNonVerbal(low); ok {
		if allowed[canon] {
			return canon, true
		}
		if canon == "chuckle" && allowed["laughter"] {
			return "laughter", true
		}
	}
	return "", false
}

func (p *parser) fullWidthTag(sp text.Span, raw string) {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(raw, "【"), "】"))
	if open, ok := dialogueWord(inner); ok {
		p.toks = append(p.toks, Token{Kind: Dialogue, Span: sp, Name: openClose(open)})
		return
	}
	if nv, ok := resolveNonVerbalMap(inner, p.nonVerbal); ok {
		p.toks = append(p.toks, Token{Kind: NonVerbal, Span: sp, Name: nv})
		return
	}
	lower := strings.ToLower(inner)
	if !p.reported[lower] {
		p.reported[lower] = true
		p.diag(CodeUnknownTag, text.Warning, sp, "tag", raw)
	}
	p.toks = append(p.toks, Token{Kind: Unknown, Span: sp, Text: raw, Name: inner})
}

// fullWidthTags scans seg for 【…】 spans that do not overlap existing tags
// and whose trimmed inner text is a dialogue marker or satisfies accept.
func fullWidthTags(seg string, existing []text.Span, accept func(inner string) bool) []text.Span {
	overlaps := func(a, b int) bool {
		for _, t := range existing {
			if a < t.End && b > t.Start {
				return true
			}
		}
		return false
	}
	var out []text.Span
	for i := 0; i < len(seg); {
		j := strings.Index(seg[i:], "【")
		if j < 0 {
			break
		}
		a := i + j
		bodyStart := a + len("【")
		k := strings.Index(seg[bodyStart:], "】")
		if k < 0 {
			break
		}
		inner := seg[bodyStart : bodyStart+k]
		if nested := strings.LastIndex(inner, "【"); nested >= 0 {
			i = bodyStart + nested
			continue
		}
		b := bodyStart + k + len("】")
		if !strings.ContainsAny(inner, "\n\r") && !overlaps(a, b) {
			trimmed := strings.TrimSpace(inner)
			if isDialogueWord(trimmed) || (accept != nil && accept(trimmed)) {
				out = append(out, text.Span{Start: a, End: b})
			}
		}
		i = b
	}
	return out
}
