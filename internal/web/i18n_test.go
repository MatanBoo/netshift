package web

import (
	"encoding/json"
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

func TestI18nKeyCoverage(t *testing.T) {
	langs := []string{"en", "he", "ar", "ru", "es", "pt", "fr", "de", "zh"}
	packs := map[string]map[string]string{}
	placeholder := regexp.MustCompile(`\{[a-zA-Z0-9_]+\}`)

	for _, lang := range langs {
		raw, err := fs.ReadFile(assets, "static/i18n/"+lang+".json")
		if err != nil {
			t.Fatalf("read %s: %v", lang, err)
		}
		var pack map[string]string
		if err := json.Unmarshal(raw, &pack); err != nil {
			t.Fatalf("parse %s: %v", lang, err)
		}
		if len(pack) == 0 {
			t.Fatalf("%s pack is empty", lang)
		}
		packs[lang] = pack
	}

	en := packs["en"]
	for _, lang := range langs {
		pack := packs[lang]
		for key, enVal := range en {
			got, ok := pack[key]
			if !ok {
				t.Errorf("%s missing key %s", lang, key)
				continue
			}
			if strings.TrimSpace(got) == "" {
				t.Errorf("%s key %s is empty", lang, key)
			}
			wantPH := placeholder.FindAllString(enVal, -1)
			gotPH := placeholder.FindAllString(got, -1)
			if !sameStrings(wantPH, gotPH) {
				t.Errorf("%s key %s placeholders %v, want %v", lang, key, gotPH, wantPH)
			}
		}
		for key := range pack {
			if _, ok := en[key]; !ok {
				t.Errorf("%s has extra key %s", lang, key)
			}
		}
	}
}

func TestI18nNoEnglishFallbacks(t *testing.T) {
	langs := []string{"he", "ar", "ru", "es", "pt", "fr", "de", "zh"}
	allow := map[string]bool{
		"p95": true, "homeAssistant": true, "configYaml": true,
		"rx": true, "tx": true, "recoveryScopeUSB": true,
	}
	enRaw, err := fs.ReadFile(assets, "static/i18n/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var en map[string]string
	if err := json.Unmarshal(enRaw, &en); err != nil {
		t.Fatal(err)
	}
	for _, lang := range langs {
		raw, err := fs.ReadFile(assets, "static/i18n/"+lang+".json")
		if err != nil {
			t.Fatalf("read %s: %v", lang, err)
		}
		var pack map[string]string
		if err := json.Unmarshal(raw, &pack); err != nil {
			t.Fatalf("parse %s: %v", lang, err)
		}
		for key, enVal := range en {
			if allow[key] || len(enVal) <= 3 || !strings.Contains(enVal, " ") {
				continue
			}
			if pack[key] == enVal {
				t.Errorf("%s key %s still matches English %q", lang, key, enVal)
			}
		}
	}
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		seen[s]--
		if seen[s] < 0 {
			return false
		}
	}
	return true
}
