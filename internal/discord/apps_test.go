package discord

import "testing"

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
