package i18n

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDetectLanguage(t *testing.T) {
	tests := []struct {
		name        string
		configLang  string
		geforceLang string
		lcAll       string
		lcMessages  string
		lang        string
		expected    string
	}{
		{"Config overrides all", "fr", "de_DE.UTF-8", "ja_JP.UTF-8", "es_ES.UTF-8", "en_US.UTF-8", "fr"},
		{"Config canonicalizes case", "zh_tw", "", "", "", "", "zh-TW"},
		{"Config canonicalizes pt_BR", "pt_br", "", "", "", "", "pt-BR"},
		{"GEFORCE_LANG overrides LC_ALL and LANG", "", "ja_JP.UTF-8", "de_DE.UTF-8", "", "en_US.UTF-8", "ja"},
		{"LC_ALL overrides LC_MESSAGES and LANG", "", "", "de_DE.UTF-8", "fr_FR.UTF-8", "en_US.UTF-8", "de"},
		{"LC_MESSAGES overrides LANG", "", "", "", "pl_PL.UTF-8", "en_US.UTF-8", "pl"},
		{"ENV Spanish", "", "", "", "", "es_ES.UTF-8", "es"},
		{"ENV case insensitive", "", "", "", "", "ES", "es"},
		{"ENV Russian", "", "", "", "", "ru_RU.UTF-8", "ru"},
		{"ENV Ukrainian", "", "", "", "", "uk_UA.UTF-8", "uk"},
		{"ENV Turkish", "", "", "", "", "tr_TR.UTF-8", "tr"},
		{"ENV Dutch", "", "", "", "", "nl_NL.UTF-8", "nl"},
		{"ENV Swedish", "", "", "", "", "sv_SE.UTF-8", "sv"},
		{"ENV Korean", "", "", "", "", "ko_KR.UTF-8", "ko"},
		{"ENV Italian", "", "", "", "", "it_IT.UTF-8", "it"},
		{"ENV Brazilian Portuguese", "", "", "", "", "pt_BR.UTF-8", "pt-BR"},
		{"ENV European Portuguese", "", "", "", "", "pt_PT.UTF-8", "pt"},
		{"ENV Simplified Chinese", "", "", "", "", "zh_CN.UTF-8", "zh"},
		{"ENV Traditional Chinese TW", "", "", "", "", "zh_TW.UTF-8", "zh-TW"},
		{"ENV Traditional Chinese HK", "", "", "", "", "zh_HK.UTF-8", "zh-TW"},
		{"ENV modifier stripped", "", "", "", "", "de_DE.UTF-8@euro", "de"},
		{"ENV C locale falls back to en", "", "", "", "", "C.UTF-8", "en"},
		{"ENV POSIX falls back to en", "", "", "", "", "POSIX", "en"},
		{"ENV unsupported locale falls back to en", "", "", "", "", "fi_FI.UTF-8", "en"},
		{"Empty fallback", "", "", "", "", "", "en"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GEFORCE_LANG", tt.geforceLang)
			t.Setenv("LC_ALL", tt.lcAll)
			t.Setenv("LC_MESSAGES", tt.lcMessages)
			t.Setenv("LANG", tt.lang)

			got := DetectLanguage(tt.configLang)
			if got != tt.expected {
				t.Errorf("DetectLanguage(%q) = %q, want %q", tt.configLang, got, tt.expected)
			}
		})
	}
}

func TestT(t *testing.T) {
	mu.Lock()
	Texts = map[string]string{
		"hello": "bonjour",
	}
	mu.Unlock()

	if T("hello", "hi") != "bonjour" {
		t.Error("Expected translation for 'hello'")
	}
	if T("missing", "fallback") != "fallback" {
		t.Error("Expected fallback for missing key")
	}
}

func TestLoadLocale(t *testing.T) {
	SetFallbackFS(nil)
	tmpDir := t.TempDir()

	enData := `{"hello": "hello", "only_en": "english only", "_language_name": "English"}`
	esData := `{"hello": "hola", "_language_name": "Español"}`

	if err := os.WriteFile(filepath.Join(tmpDir, "en.json"), []byte(enData), 0644); err != nil {
		t.Fatalf("Failed to write mock config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "es.json"), []byte(esData), 0644); err != nil {
		t.Fatalf("Failed to write mock config: %v", err)
	}

	LoadLocale(tmpDir, "es")
	if T("hello", "") != "hola" {
		t.Errorf("Expected 'hola', got '%s'", T("hello", ""))
	}
	if T("only_en", "") != "english only" {
		t.Errorf("Expected fallback to English base key, got '%s'", T("only_en", ""))
	}

	LoadLocale(tmpDir, "nonexistent")
	if T("hello", "") != "hello" {
		t.Errorf("Expected fallback to 'hello', got '%s'", T("hello", ""))
	}
}

func TestLoadLocaleEmbeddedFallback(t *testing.T) {
	memFS := fstest.MapFS{
		"en.json": &fstest.MapFile{Data: []byte(`{"_language_name": "English", "hello": "hello"}`)},
		"de.json": &fstest.MapFile{Data: []byte(`{"_language_name": "Deutsch", "hello": "hallo"}`)},
	}
	SetFallbackFS(memFS)
	t.Cleanup(func() { SetFallbackFS(nil) })

	// Missing disk dir should seamlessly fall back to embedded FS
	LoadLocale("/nonexistent/path/for/i18n/test", "de")
	if got := T("hello", ""); got != "hallo" {
		t.Errorf("Expected embedded 'hallo', got %q", got)
	}

	// Disk override takes precedence over embedded FS
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "de.json"), []byte(`{"_language_name": "Deutsch Custom", "hello": "servus"}`), 0644); err != nil {
		t.Fatalf("Failed to write disk override: %v", err)
	}
	LoadLocale(tmpDir, "de")
	if got := T("hello", ""); got != "servus" {
		t.Errorf("Expected disk override 'servus', got %q", got)
	}

	langs := GetAvailableLanguages(tmpDir)
	if langs["en"] != "English" {
		t.Errorf("Expected embedded English in GetAvailableLanguages, got %q", langs["en"])
	}
	if langs["de"] != "Deutsch Custom" {
		t.Errorf("Expected disk override name 'Deutsch Custom', got %q", langs["de"])
	}
}

func TestGetAvailableLanguages(t *testing.T) {
	SetFallbackFS(nil)
	tmpDir := t.TempDir()

	enData := `{"_language_name": "English"}`
	if err := os.WriteFile(filepath.Join(tmpDir, "en.json"), []byte(enData), 0644); err != nil {
		t.Fatalf("Failed to write mock config: %v", err)
	}

	langNoName := `{"key": "value"}`
	if err := os.WriteFile(filepath.Join(tmpDir, "de.json"), []byte(langNoName), 0644); err != nil {
		t.Fatalf("Failed to write mock config: %v", err)
	}

	langs := GetAvailableLanguages(tmpDir)
	if langs["en"] != "English" {
		t.Errorf("Expected English, got %s", langs["en"])
	}
	if langs["de"] != "de" {
		t.Errorf("Expected de, got %s", langs["de"])
	}
}

func TestLocaleFilesParity(t *testing.T) {
	langDir := filepath.Join("..", "..", "lang")
	entries, err := os.ReadDir(langDir)
	if err != nil {
		t.Fatalf("Failed to read lang directory %s: %v", langDir, err)
	}

	enBytes, err := os.ReadFile(filepath.Join(langDir, "en.json"))
	if err != nil {
		t.Fatalf("Failed to read en.json: %v", err)
	}
	var enMap map[string]string
	if err := json.Unmarshal(enBytes, &enMap); err != nil {
		t.Fatalf("Failed to parse en.json: %v", err)
	}

	fmtVerbRe := regexp.MustCompile(`%[+\-# 0]*[0-9.*]*[bcdefgiosqtuwxXv%]`)
	extractVerbs := func(s string) []string {
		matches := fmtVerbRe.FindAllString(s, -1)
		var verbs []string
		for _, m := range matches {
			if m == "%%" {
				continue
			}
			verbs = append(verbs, m)
		}
		return verbs
	}

	knownSet := make(map[string]bool, len(knownLocales))
	for _, code := range knownLocales {
		knownSet[code] = true
	}

	var foundCodes []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		code := strings.TrimSuffix(e.Name(), ".json")
		foundCodes = append(foundCodes, code)

		if !knownSet[code] {
			t.Errorf("locale %q exists in lang/ but is missing from knownLocales in internal/i18n/i18n.go", code)
		}

		data, err := os.ReadFile(filepath.Join(langDir, e.Name()))
		if err != nil {
			t.Errorf("Failed to read %s: %v", e.Name(), err)
			continue
		}

		var localeMap map[string]string
		if err := json.Unmarshal(data, &localeMap); err != nil {
			t.Errorf("Invalid JSON in %s: %v", e.Name(), err)
			continue
		}

		if strings.TrimSpace(localeMap["_language_name"]) == "" {
			t.Errorf("%s is missing a non-empty _language_name", e.Name())
		}

		for key, enVal := range enMap {
			val, ok := localeMap[key]
			if !ok {
				t.Errorf("%s is missing key %q", e.Name(), key)
				continue
			}
			if strings.TrimSpace(val) == "" {
				t.Errorf("%s has empty value for key %q", e.Name(), key)
				continue
			}
			enVerbs := extractVerbs(enVal)
			locVerbs := extractVerbs(val)
			if !reflect.DeepEqual(enVerbs, locVerbs) {
				t.Errorf("%s key %q format verbs mismatch: got %v, want %v", e.Name(), key, locVerbs, enVerbs)
			}
		}

		for key := range localeMap {
			if _, ok := enMap[key]; !ok {
				t.Errorf("%s has extra key %q not present in en.json", e.Name(), key)
			}
		}
	}

	sort.Strings(foundCodes)
	wantKnown := append([]string(nil), knownLocales...)
	sort.Strings(wantKnown)
	if !reflect.DeepEqual(foundCodes, wantKnown) {
		t.Errorf("knownLocales (%v) does not match lang/*.json files (%v)", wantKnown, foundCodes)
	}
}
