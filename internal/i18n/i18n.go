package i18n

import (
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	mu sync.RWMutex
	// Texts holds the loaded locale strings.
	Texts      map[string]string
	fallbackFS fs.FS
)

// knownLocales lists the built-in language codes used when no langDir or fallbackFS
// has been inspected yet (for example, in unit tests calling DetectLanguage directly).
var knownLocales = []string{
	"de", "en", "es", "fr", "it", "ja", "ko", "nl", "pl", "pt", "pt-BR", "ru", "sv", "tr", "uk", "zh", "zh-TW",
}

// SetFallbackFS registers an embedded/fallback filesystem containing <locale>.json files.
func SetFallbackFS(fsys fs.FS) {
	mu.Lock()
	defer mu.Unlock()
	fallbackFS = fsys
}

// LoadLocale loads the locale file for the given language.
// langDir is the path to the lang/ directory on disk; if a file is missing on disk,
// LoadLocale falls back to the embedded filesystem registered via SetFallbackFS.
// English is loaded first as a base layer so any missing keys fall back gracefully.
func LoadLocale(langDir, lang string) {
	loaded := make(map[string]string)

	// Load English base first when loading a non-English locale.
	if !strings.EqualFold(lang, "en") {
		if base, err := readLocaleMap(langDir, "en"); err == nil {
			for k, v := range base {
				loaded[k] = v
			}
		}
	}

	target, err := readLocaleMap(langDir, lang)
	if err != nil && !strings.EqualFold(lang, "en") {
		target, err = readLocaleMap(langDir, "en")
	}
	if err != nil {
		log.Printf("⚠️ Could not load any locale file from %s", langDir)
	} else {
		for k, v := range target {
			loaded[k] = v
		}
	}

	mu.Lock()
	Texts = loaded
	mu.Unlock()
}

func readLocaleMap(langDir, lang string) (map[string]string, error) {
	fileName := lang + ".json"

	// 1. Try disk directory first so user/system installs can override translations.
	if langDir != "" {
		path := filepath.Join(langDir, fileName)
		if data, err := os.ReadFile(path); err == nil {
			var parsed map[string]string
			if err := json.Unmarshal(data, &parsed); err != nil {
				log.Printf("⚠️ Error parsing locale file %s: %v", path, err)
				return nil, err
			}
			return parsed, nil
		}
	}

	// 2. Fall back to embedded FS if configured.
	mu.RLock()
	fsys := fallbackFS
	mu.RUnlock()

	if fsys != nil {
		if data, err := fs.ReadFile(fsys, fileName); err == nil {
			var parsed map[string]string
			if err := json.Unmarshal(data, &parsed); err != nil {
				log.Printf("⚠️ Error parsing embedded locale %s: %v", fileName, err)
				return nil, err
			}
			return parsed, nil
		}
	}

	return nil, os.ErrNotExist
}

// T returns the translated string for the given key, or the fallback if not found.
func T(key, fallback string) string {
	mu.RLock()
	v, ok := Texts[key]
	mu.RUnlock()
	if ok {
		return v
	}
	return fallback
}

// DetectLanguage returns a language code from config or the environment
// (GEFORCE_LANG > LC_ALL > LC_MESSAGES > LANG), matched against built-in/embedded locales.
func DetectLanguage(configLang string) string {
	return DetectLanguageForDir(configLang, "")
}

// DetectLanguageForDir returns a language code from config or the environment,
// matching against locales available in langDir and the embedded fallback FS.
func DetectLanguageForDir(configLang, langDir string) string {
	available := availableLocaleCodes(langDir)

	if cfg := strings.TrimSpace(configLang); cfg != "" {
		if matched, ok := matchLocale(cfg, available); ok {
			return matched
		}
		return cfg
	}

	for _, envKey := range []string{"GEFORCE_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		val := strings.TrimSpace(os.Getenv(envKey))
		if val == "" {
			continue
		}
		if matched, ok := matchLocale(val, available); ok {
			return matched
		}
		// If an explicit env var is set to C/POSIX, stop and use English.
		upper := strings.ToUpper(stripLocaleModifiers(val))
		if upper == "C" || upper == "POSIX" {
			return "en"
		}
	}

	return "en"
}

func availableLocaleCodes(langDir string) map[string]string {
	// lower-case code -> canonical code
	codes := make(map[string]string)

	for _, c := range knownLocales {
		codes[strings.ToLower(c)] = c
	}

	for c := range GetAvailableLanguages(langDir) {
		codes[strings.ToLower(c)] = c
	}

	return codes
}

func stripLocaleModifiers(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexAny(s, ".@"); idx >= 0 {
		s = s[:idx]
	}
	return s
}

func matchLocale(raw string, available map[string]string) (string, bool) {
	cleaned := stripLocaleModifiers(raw)
	if cleaned == "" {
		return "", false
	}
	upper := strings.ToUpper(cleaned)
	if upper == "C" || upper == "POSIX" {
		return "", false
	}

	normalized := strings.ToLower(strings.ReplaceAll(cleaned, "_", "-"))

	// 1. Exact tag match (e.g. "pt-br" -> "pt-BR", "zh-tw" -> "zh-TW", "de" -> "de")
	if canonical, ok := available[normalized]; ok {
		return canonical, true
	}

	parts := strings.Split(normalized, "-")
	base := parts[0]

	// 2. Regional/script aliases for Traditional Chinese (Hong Kong, Macau, Hant)
	if base == "zh" && len(parts) > 1 {
		for _, sub := range parts[1:] {
			switch sub {
			case "tw", "hk", "mo", "hant":
				if canonical, ok := available["zh-tw"]; ok {
					return canonical, true
				}
			}
		}
	}

	// 3. Base language fallback (e.g. "de-de" -> "de", "pt-pt" -> "pt", "zh-cn" -> "zh")
	if canonical, ok := available[base]; ok {
		return canonical, true
	}

	return "", false
}

// GetAvailableLanguages parses both the embedded fallback FS and langDir, returning
// a map of locale code -> _language_name (or code if missing). Files in langDir
// take precedence over embedded locales.
func GetAvailableLanguages(langDir string) map[string]string {
	langs := make(map[string]string)

	mu.RLock()
	fsys := fallbackFS
	mu.RUnlock()

	if fsys != nil {
		if entries, err := fs.ReadDir(fsys, "."); err == nil {
			for _, f := range entries {
				if !f.IsDir() && strings.HasSuffix(f.Name(), ".json") {
					code := strings.TrimSuffix(f.Name(), ".json")
					if data, err := fs.ReadFile(fsys, f.Name()); err == nil {
						langs[code] = extractLanguageName(data, code)
					}
				}
			}
		}
	}

	if langDir != "" {
		if files, err := os.ReadDir(langDir); err == nil {
			for _, f := range files {
				if !f.IsDir() && strings.HasSuffix(f.Name(), ".json") {
					code := strings.TrimSuffix(f.Name(), ".json")
					path := filepath.Join(langDir, f.Name())
					if data, err := os.ReadFile(path); err == nil {
						langs[code] = extractLanguageName(data, code)
					}
				}
			}
		}
	}

	return langs
}

func extractLanguageName(data []byte, fallbackCode string) string {
	var tmp map[string]string
	if err := json.Unmarshal(data, &tmp); err == nil {
		if name, ok := tmp["_language_name"]; ok && name != "" {
			return name
		}
	}
	return fallbackCode
}
