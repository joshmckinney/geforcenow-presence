package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// jsonKeys returns the JSON keys of a struct type. Nested structs are
// returned as "parent.child" keys.
func jsonKeys(t reflect.Type, prefix string) []string {
	var keys []string
	for i := 0; i < t.NumField(); i++ {
		tag := strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		if tag == "" || tag == "-" {
			continue
		}
		name := prefix + tag
		if t.Field(i).Type.Kind() == reflect.Struct {
			keys = append(keys, jsonKeys(t.Field(i).Type, name+".")...)
			continue
		}
		keys = append(keys, name)
	}
	return keys
}

// TestConfigKeysDocumented makes sure that each settings key is described in
// docs/CONFIGURATION.md.
func TestConfigKeysDocumented(t *testing.T) {
	path := filepath.Join("..", "..", "docs", "CONFIGURATION.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	doc := string(data)

	for _, key := range jsonKeys(reflect.TypeOf(AppSettings{}), "") {
		if !strings.Contains(doc, "`"+key+"`") {
			t.Errorf("settings key %q is not documented in docs/CONFIGURATION.md", key)
		}
	}
}
