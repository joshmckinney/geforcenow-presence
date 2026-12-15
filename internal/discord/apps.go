package discord

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/joshmckinney/geforcenow-presence/internal/titlematch"
)

const (
	discordDetectableURL = "https://discord.com/api/v9/applications/detectable"
	cacheTTL             = 24 * time.Hour
	cacheSchemaVersion   = 2
	autoApplyThreshold   = 0.65
)

// DiscordApp represents a detectable Discord application.
type DiscordApp struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Icon        string   `json:"icon,omitempty"`
	CoverImage  string   `json:"cover_image,omitempty"`
	Aliases     []string `json:"aliases"`
	Executables []struct {
		Name string `json:"name"`
		OS   string `json:"os"`
	} `json:"executables"`
}

// IconCDNURL returns the official Discord CDN image URL for this app if available.
func (a DiscordApp) IconCDNURL() string {
	if a.ID == "" {
		return ""
	}
	if a.Icon != "" {
		return fmt.Sprintf("https://cdn.discordapp.com/app-icons/%s/%s.png?size=512", a.ID, a.Icon)
	}
	if a.CoverImage != "" {
		return fmt.Sprintf("https://cdn.discordapp.com/app-assets/%s/store/%s.png?size=512", a.ID, a.CoverImage)
	}
	return ""
}

// MatchResult represents a matched Discord application.
type MatchResult struct {
	Name    string
	ID      string
	Exe     string
	IconURL string
	Score   float64
}

// AppsCache manages the Discord detectable apps cache.
type AppsCache struct {
	mu        sync.RWMutex
	apps      []DiscordApp
	cacheFile string
	lastFetch time.Time
	client    *http.Client
}

type cacheData struct {
	Version   int          `json:"_v"`
	Timestamp int64        `json:"_ts"`
	Apps      []DiscordApp `json:"apps"`
}

// NewAppsCache creates a new apps cache manager.
func NewAppsCache(cacheFile string) *AppsCache {
	return &AppsCache{
		cacheFile: cacheFile,
		client:    &http.Client{Timeout: 15 * time.Second},
	}
}

// GetApps returns the cached apps, fetching if needed.
func (c *AppsCache) GetApps(forceDownload bool) []DiscordApp {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !forceDownload && len(c.apps) > 0 && time.Since(c.lastFetch) < cacheTTL {
		return c.apps
	}

	// Try loading from file cache
	if !forceDownload {
		if apps := c.loadFromFile(); len(apps) > 0 {
			c.apps = apps
			return c.apps
		}
	}

	// Fetch from API
	apps, err := c.fetchFromAPI()
	if err != nil {
		log.Printf("⚠️ Error fetching Discord apps: %v", err)
		return c.apps
	}

	c.apps = apps
	c.lastFetch = time.Now()
	c.saveToFile()

	log.Printf("✅ Discord apps cache updated (%d apps)", len(apps))
	return c.apps
}

func (c *AppsCache) loadFromFile() []DiscordApp {
	data, err := os.ReadFile(c.cacheFile)
	if err != nil {
		return nil
	}

	var cache cacheData
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil
	}

	if cache.Version < cacheSchemaVersion || time.Since(time.Unix(cache.Timestamp, 0)) > cacheTTL {
		return nil
	}

	c.lastFetch = time.Unix(cache.Timestamp, 0)
	return cache.Apps
}

func (c *AppsCache) saveToFile() {
	cache := cacheData{
		Version:   cacheSchemaVersion,
		Timestamp: time.Now().Unix(),
		Apps:      c.apps,
	}

	data, err := json.Marshal(cache)
	if err != nil {
		return
	}
	if err := os.WriteFile(c.cacheFile, data, 0644); err != nil {
		log.Printf("⚠️ Error writing apps cache: %v", err)
	}
}

func (c *AppsCache) fetchFromAPI() ([]DiscordApp, error) {
	log.Println("⬇️ Downloading Discord detectable apps...")

	req, err := http.NewRequest("GET", discordDetectableURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GeForcePresence/1.0")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("discord API returned status %d", resp.StatusCode)
	}

	var apps []DiscordApp
	if err := json.NewDecoder(resp.Body).Decode(&apps); err != nil {
		return nil, err
	}

	return apps, nil
}

// FindMatch finds the best matching Discord app for a game name using sequel- and Roman-numeral-aware matching.
func (c *AppsCache) FindMatch(gameName string) *MatchResult {
	apps := c.GetApps(false)
	return matchAppFromSlice(gameName, apps)
}

func matchAppFromSlice(gameName string, apps []DiscordApp) *MatchResult {
	if len(apps) == 0 || gameName == "" {
		return nil
	}

	var best *MatchResult

	for _, app := range apps {
		score, ok := titlematch.Score(gameName, app.Name)

		for _, alias := range app.Aliases {
			if s, aok := titlematch.Score(gameName, alias); aok && (!ok || s > score) {
				score = s
				ok = true
			}
		}

		if !ok {
			continue
		}

		if best == nil || score > best.Score {
			exe := ""
			// Look for linux executable first, then win32 as fallback
			for _, e := range app.Executables {
				if e.OS == "linux" && e.Name != "" {
					exe = e.Name
					break
				}
			}
			if exe == "" {
				for _, e := range app.Executables {
					if e.OS == "win32" && e.Name != "" {
						exe = e.Name
						break
					}
				}
			}

			best = &MatchResult{
				Name:    app.Name,
				ID:      app.ID,
				Exe:     exe,
				IconURL: app.IconCDNURL(),
				Score:   score,
			}
		}
	}

	return best
}

// FindMatchAutoApply returns a match only if it meets the auto-apply threshold.
func (c *AppsCache) FindMatchAutoApply(gameName string) *MatchResult {
	match := c.FindMatch(gameName)
	if match != nil && match.Score >= autoApplyThreshold {
		return match
	}
	return nil
}
