package metadata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const artCacheTTL = 14 * 24 * time.Hour

// GameMetadata holds resolved artwork and store metadata for a game.
type GameMetadata struct {
	ImageURL  string `json:"image_url"`
	StoreURL  string `json:"store_url,omitempty"`
	Source    string `json:"source"`
	UpdatedAt int64  `json:"updated_at"`
}

type artCache struct {
	mu      sync.RWMutex
	path    string
	entries map[string]GameMetadata
	nowFunc func() time.Time
}

var defaultCache = &artCache{
	entries: make(map[string]GameMetadata),
	nowFunc: time.Now,
}

// InitCache configures and loads the persistent disk artwork cache.
func InitCache(cachePath string) {
	defaultCache.init(cachePath)
}

// Invalidate removes a cached artwork entry so the next Resolve fetches fresh metadata.
func Invalidate(gameName string) {
	defaultCache.invalidate(gameName)
}

func (c *artCache) invalidate(gameName string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.entries == nil {
		return
	}
	key := cacheKey(gameName)
	if _, exists := c.entries[key]; !exists {
		return
	}
	delete(c.entries, key)

	if c.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(c.path), 0755)
	if data, err := json.MarshalIndent(c.entries, "", "  "); err == nil {
		_ = os.WriteFile(c.path, data, 0644)
	}
}

func (c *artCache) init(cachePath string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.path = cachePath
	c.entries = make(map[string]GameMetadata)

	if cachePath == "" {
		return
	}
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return
	}
	var loaded map[string]GameMetadata
	if err := json.Unmarshal(data, &loaded); err == nil && loaded != nil {
		c.entries = loaded
	}
}

func cacheKey(gameName string) string {
	return strings.ToLower(strings.TrimSpace(gameName))
}

func (c *artCache) get(gameName string) (GameMetadata, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, ok := c.entries[cacheKey(gameName)]
	if !ok {
		return GameMetadata{}, false
	}
	if entry.UpdatedAt > 0 && c.nowFunc().Sub(time.Unix(entry.UpdatedAt, 0)) > artCacheTTL {
		return GameMetadata{}, false
	}
	return entry, true
}

func (c *artCache) set(gameName string, meta GameMetadata) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.entries == nil {
		c.entries = make(map[string]GameMetadata)
	}
	meta.UpdatedAt = c.nowFunc().Unix()
	c.entries[cacheKey(gameName)] = meta

	if c.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(c.path), 0755)
	if data, err := json.MarshalIndent(c.entries, "", "  "); err == nil {
		_ = os.WriteFile(c.path, data, 0644)
	}
}
