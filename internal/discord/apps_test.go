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
			Name:       "Riftway",
			Icon:       "abc123icon",
			CoverImage: "cover999",
			Executables: []struct {
				Name string `json:"name"`
				OS   string `json:"os"`
			}{
				{Name: "riftway.exe", OS: "win32"},
			},
		},
		{
			ID:   "200",
			Name: "Riftway 2",
			Icon: "riftway2icon",
		},
		{
			ID:      "300",
			Name:    "Ember's Gate 3",
			Aliases: []string{"Ember's Gate III"},
			Icon:    "eg3icon",
			Executables: []struct {
				Name string `json:"name"`
				OS   string `json:"os"`
			}{
				{Name: "eg3.exe", OS: "win32"},
				{Name: "eg3", OS: "linux"},
			},
		},
		{
			ID:         "400",
			Name:       "Skyline Arena",
			CoverImage: "skyline_cover",
		},
	}

	t.Run("exact match with icon CDN URL", func(t *testing.T) {
		m := matchAppFromSlice("Riftway", apps)
		if m == nil || m.ID != "100" {
			t.Fatalf("expected Riftway (100), got %+v", m)
		}
		wantIcon := "https://cdn.discordapp.com/app-icons/100/abc123icon.png?size=512"
		if m.IconURL != wantIcon {
			t.Errorf("IconURL = %q, want %q", m.IconURL, wantIcon)
		}
	})

	t.Run("sequel mismatch rejected", func(t *testing.T) {
		m := matchAppFromSlice("Riftway 3", apps)
		if m != nil {
			t.Fatalf("expected nil for Riftway 3, got %+v", m)
		}
	})

	t.Run("Roman numeral alias matches and prefers linux exe", func(t *testing.T) {
		m := matchAppFromSlice("Embers Gate III", apps)
		if m == nil || m.ID != "300" {
			t.Fatalf("expected Ember's Gate 3 (300), got %+v", m)
		}
		if m.Exe != "eg3" {
			t.Errorf("Exe = %q, want linux exe %q", m.Exe, "eg3")
		}
	})

	t.Run("cover image fallback when icon missing", func(t *testing.T) {
		m := matchAppFromSlice("Skyline Arena", apps)
		if m == nil || m.ID != "400" {
			t.Fatalf("expected Skyline Arena (400), got %+v", m)
		}
		wantCover := "https://cdn.discordapp.com/app-assets/400/store/skyline_cover.png?size=512"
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
		"apps": []DiscordApp{{ID: "1", Name: "Riftway"}},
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
		Apps:      []DiscordApp{{ID: "1", Name: "Riftway", Icon: "iconhash"}},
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

func TestCatalogMatchingEdgeCases(t *testing.T) {
	catalog := []DiscordApp{
		{ID: "1", Name: "Neon Horizon 2099"},
		{ID: "2", Name: "Neon Horizon 2099: Glass Spire"},
		{ID: "3", Name: "Neon Horizon 2099 Original Soundtrack"},
		{ID: "4", Name: "The Wanderer 3: Frost Peak"},
		{ID: "5", Name: "Ember's Gate 3"},
		{ID: "6", Name: "Skyline Arena"},
		{ID: "7", Name: "Summit Rivals"},
		{ID: "8", Name: "Frontier 2"},
		{ID: "9", Name: "Turbo Derby"},
		{ID: "10", Name: "Cavern Sentinel"},
		{ID: "11", Name: "Realm of Legends"},
		{ID: "12", Name: "Riftway"},
		{ID: "13", Name: "Riftway 2"},
		{ID: "14", Name: "Meadowbrook Valley"},
		{ID: "15", Name: "Cometforge"},
		{ID: "16", Name: "Trail of Ruins"},
		{ID: "17", Name: "Brimstone III"},
		{ID: "18", Name: "Tactical Ops: Harbor Siege Plus", Aliases: []string{"Tactical Ops: Harbor Siege"}},
	}

	mustMatch := []struct {
		query    string
		wantName string
	}{
		{"Neon Horizon 2099", "Neon Horizon 2099"},
		{"The Wanderer 3: Frost Peak", "The Wanderer 3: Frost Peak"},
		{"Ember's Gate 3", "Ember's Gate 3"},
		{"Skyline Arena", "Skyline Arena"},
		{"Summit Rivals", "Summit Rivals"},
		{"Frontier 2", "Frontier 2"},
		{"Turbo Derby", "Turbo Derby"},
		{"Cavern Sentinel", "Cavern Sentinel"},
		{"Realm of Legends", "Realm of Legends"},
		{"Riftway", "Riftway"},
		{"Riftway 2", "Riftway 2"},
		{"Meadowbrook Valley", "Meadowbrook Valley"},
		{"Cometforge", "Cometforge"},
		{"Trail of Ruins", "Trail of Ruins"},
		{"Brimstone III", "Brimstone III"},
		{"Brimstone 3", "Brimstone III"},
		{"Tactical Ops: Harbor Siege", "Tactical Ops: Harbor Siege Plus"},
	}

	for _, tc := range mustMatch {
		t.Run(tc.query, func(t *testing.T) {
			m := matchAppFromSlice(tc.query, catalog)
			if m == nil || m.Score < autoApplyThreshold {
				t.Fatalf("matchAppFromSlice(%q) = %+v, want match >= %.2f (%q)", tc.query, m, autoApplyThreshold, tc.wantName)
			}
			if m.Name != tc.wantName {
				t.Errorf("matchAppFromSlice(%q) matched %q (id=%s, score=%.2f), want %q", tc.query, m.Name, m.ID, m.Score, tc.wantName)
			}
		})
	}
}
