// Package languages provides a small, extensible registry of output languages
// for AI-generated inventory content, plus safe resolution of user input.
//
// To add a language, append a Language entry to the registry below. Nothing
// else needs to change: the config loader, HTTP API, prompt builder and PWA
// settings selector all consume this registry.
package languages

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Language describes a supported output language.
type Language struct {
	Code       string `json:"code"`        // ISO 639-1 code, e.g. "de"
	Name       string `json:"name"`        // English name, e.g. "German"
	NativeName string `json:"native_name"` // Endonym, e.g. "Deutsch"
}

// registry is the built-in list of languages, in display order.
// Append entries here to add support for more languages.
var registry = []Language{
	{"en", "English", "English"},
	{"de", "German", "Deutsch"},
	{"fr", "French", "Français"},
	{"es", "Spanish", "Español"},
	{"it", "Italian", "Italiano"},
	{"pt", "Portuguese", "Português"},
	{"nl", "Dutch", "Nederlands"},
	{"pl", "Polish", "Polski"},
	{"cs", "Czech", "Čeština"},
	{"sv", "Swedish", "Svenska"},
	{"da", "Danish", "Dansk"},
	{"no", "Norwegian", "Norsk"},
	{"fi", "Finnish", "Suomi"},
	{"tr", "Turkish", "Türkçe"},
	{"ru", "Russian", "Русский"},
	{"uk", "Ukrainian", "Українська"},
	{"el", "Greek", "Ελληνικά"},
	{"ja", "Japanese", "日本語"},
	{"ko", "Korean", "한국어"},
	{"zh", "Chinese", "中文"},
	{"ar", "Arabic", "العربية"},
	{"hi", "Hindi", "हिन्दी"},
}

// MaxCustomLength bounds free-text language names.
const MaxCustomLength = 40

// customPattern restricts free-text languages to letters, marks, spaces,
// hyphens, apostrophes and parentheses so the value is safe to embed in a
// prompt (no newlines, punctuation-based instruction injection, etc.).
var customPattern = regexp.MustCompile(`^[\p{L}\p{M}][\p{L}\p{M} '()\-]*$`)

// List returns a copy of the built-in languages in display order.
func List() []Language {
	out := make([]Language, len(registry))
	copy(out, registry)
	return out
}

// Codes returns the sorted list of built-in language codes.
func Codes() []string {
	codes := make([]string, 0, len(registry))
	for _, l := range registry {
		codes = append(codes, l.Code)
	}
	sort.Strings(codes)
	return codes
}

// Lookup finds a built-in language by ISO code (region suffixes such as
// "de-DE" or "pt_BR" are ignored), English name, or native name,
// case-insensitively.
func Lookup(input string) (Language, bool) {
	s := strings.ToLower(strings.TrimSpace(input))
	if s == "" {
		return Language{}, false
	}
	code := s
	if i := strings.IndexAny(code, "-_"); i > 0 {
		code = code[:i]
	}
	for _, l := range registry {
		if l.Code == code {
			return l, true
		}
	}
	for _, l := range registry {
		if strings.ToLower(l.Name) == s || strings.ToLower(l.NativeName) == s {
			return l, true
		}
	}
	return Language{}, false
}

// Resolve converts user/config input into the language label used in the AI
// prompt. Built-in languages resolve to "English name (native name)", e.g.
// "German (Deutsch)"; other inputs are accepted as free-text languages (so
// any language the model understands works) if they pass validation.
//
// An empty input resolves to "" (no language instruction; model default).
func Resolve(input string) (string, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return "", nil
	}
	if l, ok := Lookup(s); ok {
		return Label(l), nil
	}
	if utf8.RuneCountInString(s) > MaxCustomLength || !customPattern.MatchString(s) {
		return "", fmt.Errorf("invalid language %q: use an ISO code (e.g. %q), a language name, or a short plain-text name (max %d characters)", input, "de", MaxCustomLength)
	}
	return s, nil
}

// Label renders a language for use in prompts and logs.
func Label(l Language) string {
	if l.NativeName == "" || strings.EqualFold(l.NativeName, l.Name) {
		return l.Name
	}
	return fmt.Sprintf("%s (%s)", l.Name, l.NativeName)
}

// CodeOf returns the ISO code for a label produced by Resolve, or "" if the
// label is a custom free-text language (or empty).
func CodeOf(label string) string {
	for _, l := range registry {
		if Label(l) == label {
			return l.Code
		}
	}
	return ""
}
