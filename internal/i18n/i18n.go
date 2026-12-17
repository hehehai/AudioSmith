// Package i18n translates the UI. Messages are keyed by their English
// source text, as Apple's NSLocalizedString and Qt's tr() do:
//
//	ui.Button(c.Key("generate"), i18n.T("Generate"))
//	ui.Text(c, i18n.T("%d takes", len(takes)))
//	ui.Text(c, i18n.N(n, "%d take", "%d takes", n))
//	i18n.X("verb", "Export")  // same English, different translations
//
// so wrapping a string never changes the English UI, and missing
// translations fall back to English. Catalogs are JSON objects
// {source: translation} embedded from locales/<tag>.json; en.json is empty
// by design. A key-parity test (thread C) scans the sources for T/N/X
// calls and fails when a supported locale lacks one.
//
// Thread C owns this package: M0 ships en and zh-Hans; thread #173 adds ja;
// thread #185 adds es.
// TestKeyParity (parity_test.go) scans every non-test .go file for T/N/X
// calls with literal messages, plus the catalogue's about texts, and fails
// when a locale (zh-Hans, ja, es) lacks one, keeps one nothing uses, or changes its format
// verbs (a translation may reorder them with %[2]s). Every function is
// safe from any goroutine; switching the locale takes effect at the next
// build pass (the shell rebuilds the native menu itself).
//
// Imports: nothing internal.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

//go:embed locales/*.json
var localeFS embed.FS

// catalog is one locale's messages.
type catalog struct {
	tag      string
	messages map[string]string
}

var (
	current  atomic.Pointer[catalog]
	catalogs sync.Map // tag -> *catalog
)

func init() { SetLocale("en") }

// Supported lists the UI languages, as BCP-47 tags, English first.
func Supported() []string { return []string{"en", "zh-Hans", "ja", "es"} }

// Name is the name of a supported language in that language, as a
// language picker shows it ("English", "简体中文", "日本語", "Español"); the tag itself for
// others.
func Name(tag string) string {
	switch tag {
	case "en":
		return "English"
	case "zh-Hans":
		return "简体中文"
	case "ja":
		return "日本語"
	case "es":
		return "Español"
	}
	return tag
}

// Locale returns the active tag.
func Locale() string { return current.Load().tag }

func catalogFor(tag string) *catalog {
	tag = Match(tag)
	if v, ok := catalogs.Load(tag); ok {
		return v.(*catalog)
	}
	c := &catalog{tag: tag, messages: map[string]string{}}
	if data, err := localeFS.ReadFile("locales/" + tag + ".json"); err == nil {
		if err := json.Unmarshal(data, &c.messages); err != nil {
			panic("i18n: locales/" + tag + ".json: " + err.Error()) // caught by tests
		}
	}
	actual, _ := catalogs.LoadOrStore(tag, c)
	return actual.(*catalog)
}

// SetLocale activates the catalog for tag (Match(tag) when tag is not
// supported exactly) and returns the tag in use.
func SetLocale(tag string) string {
	c := catalogFor(tag)
	current.Store(c)
	return c.tag
}

// Match maps a system or user locale ("zh-CN", "zh_Hans_CN", "ja-JP", "es-MX", "en-GB") to
// the closest supported tag, English when none is close.
func Match(tag string) string {
	t := strings.ToLower(strings.ReplaceAll(tag, "_", "-"))
	switch {
	case t == "zh" || strings.HasPrefix(t, "zh-hans") || t == "zh-cn" || t == "zh-sg" || strings.HasPrefix(t, "zh-cn-"):
		return "zh-Hans"
	case t == "ja" || strings.HasPrefix(t, "ja-"):
		return "ja"
	case t == "es" || strings.HasPrefix(t, "es-"):
		return "es"
	}
	// Exact matches of other supported tags (en).
	for _, s := range Supported() {
		if strings.EqualFold(s, tag) {
			return s
		}
	}
	return "en"
}

// T translates msg and, when args are given, formats it with fmt.Sprintf.
func T(msg string, args ...any) string {
	return format(lookupIn(current.Load(), msg), args)
}

// TIn translates msg in tag without changing the active locale.
func TIn(tag, msg string, args ...any) string {
	return format(lookupIn(catalogFor(tag), msg), args)
}

// X translates msg in a context, for one English text that needs two
// translations; the catalog key is "context\x04msg" (gettext's convention).
func X(context, msg string, args ...any) string {
	if s, ok := current.Load().messages[context+"\x04"+msg]; ok {
		return format(s, args)
	}
	return format(msg, args)
}

// N picks the singular (one) or plural (other) English source for n by the
// active locale's plural rule, translates it and formats it with args.
// Locales without a singular (zh-Hans, ja) always use other; en and es use
// one when n == 1. A singular may leave the count out ("Generate dub" /
// "Generate %d dubs"): one without a verb is not formatted, so the count
// does not show as %!(EXTRA int=1).
func N(n int, one, other string, args ...any) string {
	return pluralIn(current.Load(), n, one, other, args)
}

// NIn is N for tag without changing the active locale.
func NIn(tag string, n int, one, other string, args ...any) string {
	return pluralIn(catalogFor(tag), n, one, other, args)
}

func pluralIn(c *catalog, n int, one, other string, args []any) string {
	msg := other
	if n == 1 && (c.tag == "en" || c.tag == "es") {
		msg = one
	}
	s := lookupIn(c, msg)
	if msg == one && !strings.Contains(s, "%") {
		return s
	}
	return format(s, args)
}

func lookupIn(c *catalog, msg string) string {
	if s, ok := c.messages[msg]; ok && s != "" {
		return s
	}
	return msg
}

func format(s string, args []any) string {
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}
