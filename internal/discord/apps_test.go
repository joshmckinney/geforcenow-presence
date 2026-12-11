package discord

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMatchAppFromSlice(t *testing.T) {
	apps := []DiscordApp{
		{
			ID:         "100",
			Name:       "Portal",
			Icon:       "abc123icon",
			CoverImage: "cover999",
			Executables: []struct {
				Name string `json:"name"`
				OS   string `json:"os"`
			}{
				{Name: "hl2.exe", OS: "win32"},
			},
		},
		{
			ID:   "200",
			Name: "Portal 2",
			Icon: "portal2icon",
		},
		{
			ID:      "300",
			Name:    "Baldur's Gate 3",
			Aliases: []string{"Baldur's Gate III"},
			Icon:    "bg3icon",
			Executables: []struct {
				Name string `json:"name"`
				OS   string `json:"os"`
			}{
				{Name: "bg3.exe", OS: "win32"},
				{Name: "bg3", OS: "linux"},
			},
		},
		{
			ID:         "400",
			Name:       "Fortnite",
			CoverImage: "fortnite_cover",
		},
	}

	t.Run("exact match with icon CDN URL", func(t *testing.T) {
		m := matchAppFromSlice("Portal", apps)
		if m == nil || m.ID != "100" {
			t.Fatalf("expected Portal (100), got %+v", m)
		}
		wantIcon := "https://cdn.discordapp.com/app-icons/100/abc123icon.png?size=512"
		if m.IconURL != wantIcon {
			t.Errorf("IconURL = %q, want %q", m.IconURL, wantIcon)
		}
	})

	t.Run("sequel mismatch rejected", func(t *testing.T) {
		m := matchAppFromSlice("Portal 3", apps)
		if m != nil {
			t.Fatalf("expected nil for Portal 3, got %+v", m)
		}
	})

	t.Run("Roman numeral alias matches and prefers linux exe", func(t *testing.T) {
		m := matchAppFromSlice("Baldurs Gate III", apps)
		if m == nil || m.ID != "300" {
			t.Fatalf("expected Baldur's Gate 3 (300), got %+v", m)
		}
		if m.Exe != "bg3" {
			t.Errorf("Exe = %q, want linux exe %q", m.Exe, "bg3")
		}
	})

	t.Run("cover image fallback when icon missing", func(t *testing.T) {
		m := matchAppFromSlice("Fortnite", apps)
		if m == nil || m.ID != "400" {
			t.Fatalf("expected Fortnite (400), got %+v", m)
		}
		wantCover := "https://cdn.discordapp.com/app-assets/400/store/fortnite_cover.png?size=512"
		if m.IconURL != wantCover {
			t.Errorf("IconURL = %q, want %q", m.IconURL, wantCover)
		}
	})
}

func TestAppsCacheVersionInvalidation(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "discord_apps_cache.json")

	// Legacy v0/v1 cache (no _v field) should be invalidated so icons are fetched
	legacy := map[string]interface{}{
		"_ts":  time.Now().Unix(),
		"apps": []DiscordApp{{ID: "1", Name: "Portal"}},
	}
	data, _ := json.Marshal(legacy)
	if err := os.WriteFile(cachePath, data, 0644); err != nil {
		t.Fatalf("write legacy cache: %v", err)
	}
	c := NewAppsCache(cachePath)
	if got := c.loadFromFile(); got != nil {
		t.Fatalf("expected legacy cache without _v>=2 to be invalidated, got %d apps", len(got))
	}

	// v2 cache should load cleanly
	v2 := cacheData{
		Version:   cacheSchemaVersion,
		Timestamp: time.Now().Unix(),
		Apps:      []DiscordApp{{ID: "1", Name: "Portal", Icon: "iconhash"}},
	}
	data, _ = json.Marshal(v2)
	if err := os.WriteFile(cachePath, data, 0644); err != nil {
		t.Fatalf("write v2 cache: %v", err)
	}
	got := c.loadFromFile()
	if len(got) != 1 || got[0].Icon != "iconhash" {
		t.Fatalf("expected v2 cache with icon to load, got %+v", got)
	}
}

func TestRealDiscordCatalogMatching(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "discord_apps_cache.json"))
	if err != nil {
		t.Skipf("config/discord_apps_cache.json not available: %v", err)
	}
	var parsed cacheData
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("failed to parse real discord_apps_cache.json: %v", err)
	}
	if len(parsed.Apps) < 100 {
		t.Fatalf("unexpectedly small catalog: %d apps", len(parsed.Apps))
	}

	mustMatch := []struct {
		query    string
		wantName string
	}{
		{"Cyberpunk 2077", "Cyberpunk 2077"},
		{"The Witcher 3: Wild Hunt", "The Witcher 3: Wild Hunt"},
		{"Baldur's Gate 3", "Baldur's Gate 3"},
		{"Fortnite", "Fortnite"},
		{"Apex Legends", "Apex Legends"},
		{"Destiny 2", "Destiny 2"},
		{"Rocket League", "Rocket League"},
		{"Hollow Knight", "Hollow Knight"},
		{"World of Warcraft", "World of Warcraft"},
		{"Dota 2", "Dota 2"},
		{"Portal", "Portal"},
		{"Portal 2", "Portal 2"},
		{"Stardew Valley", "Stardew Valley"},
		{"Warframe", "Warframe"},
		{"Path of Exile", "Path of Exile"},
		{"Diablo III", "Diablo III"},
		{"Diablo 3", "Diablo III"},
		{"Tom Clancy's Rainbow Six Siege", "Tom Clancy's Rainbow Six Siege X"},
	}

	for _, tc := range mustMatch {
		t.Run(tc.query, func(t *testing.T) {
			m := matchAppFromSlice(tc.query, parsed.Apps)
			if m == nil || m.Score < autoApplyThreshold {
				t.Fatalf("matchAppFromSlice(%q) = %+v, want match >= %.2f (%q)", tc.query, m, autoApplyThreshold, tc.wantName)
			}
			if m.Name != tc.wantName {
				t.Errorf("matchAppFromSlice(%q) matched %q (id=%s, score=%.2f), want %q", tc.query, m.Name, m.ID, m.Score, tc.wantName)
			}
		})
	}
}
