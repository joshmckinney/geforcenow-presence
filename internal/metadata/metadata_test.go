package metadata

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFetchArtFallback(t *testing.T) {
	InitCache("")
	result := FetchArt("NonExistentGame123456789")
	if result != "geforce_now" {
		t.Errorf("Expected fallback 'geforce_now', got '%s'", result)
	}
}

func TestResolveDiscordIconFallbackAndCache(t *testing.T) {
	cacheFile := filepath.Join(t.TempDir(), "art_cache.json")
	InitCache(cacheFile)
	t.Cleanup(func() { InitCache("") })

	discordIcon := "https://cdn.discordapp.com/app-icons/400/skyline.png?size=512"
	meta := Resolve("NonExistentExclusiveGame98765", discordIcon)
	if meta.ImageURL != discordIcon || meta.Source != "discord" {
		t.Fatalf("Resolve() = %+v, want Discord icon fallback", meta)
	}

	// Re-initialize from disk and verify cache hit returns immediately even with empty discordIconURL
	InitCache(cacheFile)
	cached := Resolve("nonexistentexclusivegame98765", "")
	if cached.ImageURL != discordIcon || cached.Source != "discord" {
		t.Fatalf("expected persisted cache hit, got %+v", cached)
	}
}

func TestArtCacheExpiration(t *testing.T) {
	c := &artCache{
		entries: make(map[string]GameMetadata),
		nowFunc: func() time.Time { return time.Unix(1_700_000_000, 0) },
	}
	c.set("Neon Horizon 2099", GameMetadata{
		ImageURL: "https://example.com/nh.jpg",
		StoreURL: "https://example.com/app/999001/",
		Source:   "steam",
	})

	if _, ok := c.get("Neon Horizon 2099"); !ok {
		t.Fatal("expected fresh cache hit")
	}

	// Advance past 14-day TTL
	c.nowFunc = func() time.Time { return time.Unix(1_700_000_000, 0).Add(15 * 24 * time.Hour) }
	if _, ok := c.get("Neon Horizon 2099"); ok {
		t.Fatal("expected expired cache miss")
	}
}

func TestArtCacheInvalidate(t *testing.T) {
	cacheFile := filepath.Join(t.TempDir(), "art_cache.json")
	InitCache(cacheFile)
	t.Cleanup(func() { InitCache("") })

	defaultCache.set("Stale Game", GameMetadata{
		ImageURL: "https://example.com/old.jpg",
		Source:   "steam",
	})
	if _, ok := defaultCache.get("Stale Game"); !ok {
		t.Fatal("expected cache hit before invalidation")
	}

	Invalidate("Stale Game")
	if _, ok := defaultCache.get("Stale Game"); ok {
		t.Fatal("expected cache miss after invalidation")
	}
}
