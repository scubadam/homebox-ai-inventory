package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// LocaleMeta describes a UI locale file embedded under static/i18n/.
type LocaleMeta struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	NativeName string `json:"native_name"`
	Verified   bool   `json:"verified"`
	Notice     string `json:"notice,omitempty"`
}

// StripJSONComments removes // single-line comments outside JSON string literals,
// allowing .jsonc locale files to include human-readable translation disclaimers.
func StripJSONComments(src []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(src))
	inString := false
	escaped := false
	for i := 0; i < len(src); i++ {
		ch := src[i]
		if inString {
			out.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			out.WriteByte(ch)
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				out.WriteByte('\n')
			}
			continue
		}
		out.WriteByte(ch)
	}
	return out.Bytes()
}

func isValidLocaleCode(code string) bool {
	if code == "" || len(code) > 16 {
		return false
	}
	for _, r := range code {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// LoadLocaleJSON loads an embedded locale (.json or .jsonc) from static/i18n/
// and returns valid JSON with any JSONC comments stripped.
func LoadLocaleJSON(code string) ([]byte, error) {
	code = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(code), ".json"))
	if !isValidLocaleCode(code) {
		return nil, fmt.Errorf("invalid locale code %q", code)
	}
	for _, ext := range []string{".json", ".jsonc"} {
		raw, err := fs.ReadFile(StaticFS, "static/i18n/"+code+ext)
		if err == nil {
			cleaned := StripJSONComments(raw)
			if !json.Valid(cleaned) {
				return nil, fmt.Errorf("locale %s%s contains invalid JSON", code, ext)
			}
			return cleaned, nil
		}
	}
	return nil, fs.ErrNotExist
}

// ListLocales discovers all embedded UI locales under static/i18n/ and returns
// their metadata with English ("en") first followed by the rest sorted by code.
func ListLocales() ([]LocaleMeta, error) {
	entries, err := fs.ReadDir(StaticFS, "static/i18n")
	if err != nil {
		return nil, err
	}
	locales := make([]LocaleMeta, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		var code string
		switch {
		case strings.HasSuffix(name, ".json"):
			code = strings.TrimSuffix(name, ".json")
		case strings.HasSuffix(name, ".jsonc"):
			code = strings.TrimSuffix(name, ".jsonc")
		default:
			continue
		}
		cleaned, err := LoadLocaleJSON(code)
		if err != nil {
			return nil, err
		}
		var doc struct {
			Meta LocaleMeta `json:"_meta"`
		}
		if err := json.Unmarshal(cleaned, &doc); err != nil {
			return nil, fmt.Errorf("failed to parse _meta for %s: %w", name, err)
		}
		meta := doc.Meta
		if meta.Code == "" {
			meta.Code = code
		}
		if meta.Name == "" {
			meta.Name = code
		}
		if meta.NativeName == "" {
			meta.NativeName = meta.Name
		}
		locales = append(locales, meta)
	}
	sort.Slice(locales, func(i, j int) bool {
		if locales[i].Code == "en" {
			return true
		}
		if locales[j].Code == "en" {
			return false
		}
		return locales[i].Code < locales[j].Code
	})
	return locales, nil
}
