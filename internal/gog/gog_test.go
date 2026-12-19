package gog

import "testing"

func TestNormalizeGOGStoreURL(t *testing.T) {
	if got := normalizeGOGStoreURL("/en/game/example_game"); got != "https://www.gog.com/en/game/example_game" {
		t.Fatalf("got %q", got)
	}
	if got := normalizeGOGStoreURL("https://www.gog.com/game/example_game"); got != "https://www.gog.com/game/example_game" {
		t.Fatalf("got %q", got)
	}
	if got := normalizeGOGStoreURL("javascript:alert(1)"); got != "" {
		t.Fatalf("expected empty for unsafe scheme, got %q", got)
	}
}
