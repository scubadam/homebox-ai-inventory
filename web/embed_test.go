package web

import (
	"encoding/json"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestEmbeddedStaticAssets(t *testing.T) {
	required := []string{
		"static/index.html",
		"static/manifest.json",
		"static/sw.js",
		"static/helpers.js",
		"static/i18n.js",
		"static/i18n/en.json",
		"static/icons/favicon-32.png",
		"static/icons/apple-touch-icon.png",
		"static/icons/icon-192.png",
		"static/icons/icon-512.png",
		"static/icons/icon-maskable-512.png",
	}

	for _, path := range required {
		data, err := fs.ReadFile(StaticFS, path)
		if err != nil {
			t.Fatalf("expected embedded file %s to exist, got error: %v", path, err)
		}
		if len(data) == 0 {
			t.Fatalf("expected embedded file %s to be non-empty", path)
		}
	}

	indexHTML, _ := fs.ReadFile(StaticFS, "static/index.html")
	if !strings.Contains(string(indexHTML), "Homebox AI Inventory") {
		t.Errorf("index.html missing expected title 'Homebox AI Inventory'")
	}
	if !strings.Contains(string(indexHTML), "/api/analyze") || !strings.Contains(string(indexHTML), "/api/commit") {
		t.Errorf("index.html missing expected API endpoints")
	}
}

var placeholderRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)

func extractPlaceholders(s string) string {
	matches := placeholderRe.FindAllStringSubmatch(s, -1)
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, m[1])
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func TestI18nLocaleParity(t *testing.T) {
	locales, err := ListLocales()
	if err != nil {
		t.Fatalf("ListLocales failed: %v", err)
	}
	if len(locales) < 4 {
		t.Fatalf("expected at least 4 embedded locales (en, de, fr, es), got %d", len(locales))
	}
	if locales[0].Code != "en" || !locales[0].Verified {
		t.Fatalf("expected first locale to be verified 'en', got %+v", locales[0])
	}

	enBytes, err := LoadLocaleJSON("en")
	if err != nil {
		t.Fatalf("LoadLocaleJSON(en) failed: %v", err)
	}
	var enRaw map[string]any
	if err := json.Unmarshal(enBytes, &enRaw); err != nil {
		t.Fatalf("failed to decode en.json: %v", err)
	}
	delete(enRaw, "_meta")

	for _, meta := range locales {
		if meta.Code == "en" {
			continue
		}
		b, err := LoadLocaleJSON(meta.Code)
		if err != nil {
			t.Fatalf("LoadLocaleJSON(%s) failed: %v", meta.Code, err)
		}
		var raw map[string]any
		if err := json.Unmarshal(b, &raw); err != nil {
			t.Fatalf("failed to decode locale %s: %v", meta.Code, err)
		}
		delete(raw, "_meta")

		for k, enVal := range enRaw {
			enStr, ok := enVal.(string)
			if !ok {
				continue
			}
			locVal, exists := raw[k]
			if !exists {
				t.Errorf("locale %q is missing key %q", meta.Code, k)
				continue
			}
			locStr, ok := locVal.(string)
			if !ok || strings.TrimSpace(locStr) == "" {
				t.Errorf("locale %q has empty or non-string value for key %q", meta.Code, k)
				continue
			}
			if extractPlaceholders(enStr) != extractPlaceholders(locStr) {
				t.Errorf("locale %q key %q placeholder mismatch: en=%q got=%q",
					meta.Code, k, extractPlaceholders(enStr), extractPlaceholders(locStr))
			}
		}

		for k := range raw {
			if _, exists := enRaw[k]; !exists {
				t.Errorf("locale %q has unknown/extra key %q not present in en.json", meta.Code, k)
			}
		}
	}

	for _, bad := range []string{"", "../index.html", "EN/../../etc/passwd", "zz"} {
		if _, err := LoadLocaleJSON(bad); err == nil {
			t.Errorf("expected error for invalid/missing locale %q", bad)
		}
	}
}
