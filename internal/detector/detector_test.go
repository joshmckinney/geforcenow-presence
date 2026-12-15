package detector

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestParseNiriWindowsJSON(t *testing.T) {
	realSessionPayload := []byte(`[
		{"id":75,"title":"@Mark - Discord","app_id":"discord","pid":80914,"workspace_id":7,"is_focused":false},
		{"id":70,"title":"All Mail (157 unread)","app_id":"org.gnome.Evolution","pid":65459,"workspace_id":1,"is_focused":false},
		{"id":71,"title":"POSTAL 4: No Regerts on GeForce NOW","app_id":"GeForceNOW","pid":3428,"workspace_id":7,"is_focused":false}
	]`)

	got := parseNiriWindowsJSON(realSessionPayload)
	want := "POSTAL 4: No Regerts on GeForce NOW"
	if got != want {
		t.Fatalf("parseNiriWindowsJSON() = %q, want %q", got, want)
	}

	if cleaned := cleanTitle(got); cleaned != "POSTAL 4: No Regerts" {
		t.Fatalf("cleanTitle(%q) = %q, want %q", got, cleaned, "POSTAL 4: No Regerts")
	}
}

func TestParseNiriWindowsJSON_PrefersActiveGameWindow(t *testing.T) {
	multiWindowPayload := []byte(`[
		{"id":1,"title":"GeForce NOW","app_id":"GeForceNOW"},
		{"id":2,"title":"GeForce NOW","app_id":"geforcenow-presence"},
		{"id":3,"title":"Cyberpunk 2077® on GeForce NOW","app_id":"com.nvidia.geforcenow"}
	]`)

	got := parseNiriWindowsJSON(multiWindowPayload)
	want := "Cyberpunk 2077® on GeForce NOW"
	if got != want {
		t.Fatalf("parseNiriWindowsJSON() = %q, want %q", got, want)
	}

	if cleaned := cleanTitle(got); cleaned != "Cyberpunk 2077" {
		t.Fatalf("cleanTitle(%q) = %q, want %q", got, cleaned, "Cyberpunk 2077")
	}
}

func TestParseNiriWindowsJSON_IgnoresNonGFNAndInvalid(t *testing.T) {
	nonGFN := []byte(`[
		{"id":1,"title":"Some Game on GeForce NOW","app_id":"geforcenow-presence"},
		{"id":2,"title":"Firefox","app_id":"firefox"}
	]`)
	if got := parseNiriWindowsJSON(nonGFN); got != "" {
		t.Fatalf("expected empty title for non-GFN windows, got %q", got)
	}

	if got := parseNiriWindowsJSON([]byte(`not-json`)); got != "" {
		t.Fatalf("expected empty title for invalid JSON, got %q", got)
	}
}

func TestIsGNOME(t *testing.T) {
	t.Setenv("NIRI_SOCKET", "/run/user/1000/niri.wayland-1.sock")
	t.Setenv("XDG_SESSION_DESKTOP", "niri")
	t.Setenv("DESKTOP_SESSION", "niri")
	t.Setenv("XDG_CURRENT_DESKTOP", "niri:GNOME")
	if isGNOME() {
		t.Fatalf("expected isGNOME() = false when running on Niri with XDG_CURRENT_DESKTOP=niri:GNOME")
	}

	t.Setenv("NIRI_SOCKET", "")
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "")
	t.Setenv("XDG_SESSION_DESKTOP", "gnome")
	t.Setenv("DESKTOP_SESSION", "gnome")
	t.Setenv("XDG_CURRENT_DESKTOP", "GNOME")
	if !isGNOME() {
		t.Fatalf("expected isGNOME() = true on GNOME session")
	}
}

func TestCleanTitleLocalized(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"English on", "Cyberpunk 2077® on GeForce NOW", "Cyberpunk 2077"},
		{"Spanish en", "Cyberpunk 2077 en GeForce NOW", "Cyberpunk 2077"},
		{"German auf", "Cyberpunk 2077 auf GeForce NOW", "Cyberpunk 2077"},
		{"French sur", "The Witcher 3: Wild Hunt sur GeForce NOW", "The Witcher 3: Wild Hunt"},
		{"Portuguese no", "Baldur's Gate 3 no GeForce NOW", "Baldur's Gate 3"},
		{"Portuguese em", "Baldur's Gate 3 em GeForce NOW", "Baldur's Gate 3"},
		{"Italian su", "Elden Ring su GeForce NOW", "Elden Ring"},
		{"Dutch op", "Hollow Knight op GeForce NOW", "Hollow Knight"},
		{"Swedish på", "Valheim på GeForce NOW", "Valheim"},
		{"Polish w", "Cyberpunk 2077 w GeForce NOW", "Cyberpunk 2077"},
		{"Polish na", "Cyberpunk 2077 na GeForce NOW", "Cyberpunk 2077"},
		{"Russian в", "Cyberpunk 2077 в GeForce NOW", "Cyberpunk 2077"},
		{"Ukrainian на", "S.T.A.L.K.E.R. 2 на GeForce NOW", "S.T.A.L.K.E.R. 2"},
		{"Pipe separator", "Hades II | GeForce NOW", "Hades II"},
		{"Japanese prefix", "GeForce NOW で Cyberpunk 2077", "Cyberpunk 2077"},
		{"Korean prefix", "GeForce NOW에서 Cyberpunk 2077", "Cyberpunk 2077"},
		{"Turkish prefix", "GeForce NOW'da Cyberpunk 2077", "Cyberpunk 2077"},
		{"Generic lobby", "GeForce NOW", ""},
		{"Generic games tab", "GeForce NOW - Games", ""},
		{"Tag suffix stripped", "Apex Legends™ - W2 on GeForce NOW", "Apex Legends"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cleanTitle(tt.input); got != tt.want {
				t.Errorf("cleanTitle(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestExtractBrowserGFNTitle(t *testing.T) {
	tests := []struct {
		name     string
		appID    string
		title    string
		wantOK   bool
		wantGame string
	}{
		{"Chrome game session", "google-chrome", "Cyberpunk 2077 on GeForce NOW - Google Chrome", true, "Cyberpunk 2077"},
		{"Firefox game session", "firefox", "Baldur's Gate 3 on GeForce NOW — Mozilla Firefox", true, "Baldur's Gate 3"},
		{"Edge game session", "microsoft-edge", "The Witcher 3: Wild Hunt on GeForce NOW - Microsoft Edge", true, "The Witcher 3: Wild Hunt"},
		{"Brave localized German", "brave-browser", "Cyberpunk 2077 auf GeForce NOW - Brave", true, "Cyberpunk 2077"},
		{"Vivaldi localized French", "vivaldi-stable", "Elden Ring sur GeForce NOW - Vivaldi", true, "Elden Ring"},
		{"Chrome GFN PWA game", "chrome-play.geforcenow.com__-Default", "Hades II on GeForce NOW", true, "Hades II"},
		{"Edge GFN PWA lobby", "msedge-play.geforcenow.com__-Default", "GeForce NOW", true, ""},
		{"Chrome GFN lobby tab", "google-chrome", "GeForce NOW - Google Chrome", true, ""},
		{"Chrome NVIDIA lobby tab", "google-chrome", "NVIDIA GeForce NOW - Google Chrome", true, ""},
		{"Reject GitHub repo tab", "firefox", "joshmckinney/geforcenow-presence — Mozilla Firefox", false, ""},
		{"Reject Reddit discussion tab", "google-chrome", "GeForce NOW Linux review : r/GeForceNOW - Google Chrome", false, ""},
		{"Reject YouTube review tab", "brave-browser", "Testing Cyberpunk on GeForce NOW in 2026 - YouTube - Brave", false, ""},
		{"Reject non-browser app", "code", "Cyberpunk 2077 on GeForce NOW", false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			normalized, ok := extractBrowserGFNTitle(tt.appID, tt.title)
			if ok != tt.wantOK {
				t.Fatalf("extractBrowserGFNTitle(%q, %q) ok = %v, want %v (normalized=%q)", tt.appID, tt.title, ok, tt.wantOK, normalized)
			}
			if ok {
				if gotGame := cleanTitle(normalized); gotGame != tt.wantGame {
					t.Errorf("cleanTitle(%q) = %q, want %q", normalized, gotGame, tt.wantGame)
				}
			}
		})
	}
}

func TestSelectGFNWindowPriority(t *testing.T) {
	windows := []windowInfo{
		{AppID: "firefox", Title: "GeForce NOW — Mozilla Firefox"},
		{AppID: "google-chrome", Title: "Starfield on GeForce NOW - Google Chrome"},
		{AppID: "GeForceNOW", Title: "GeForce NOW"},
	}

	// Browser enabled: picks active browser game over native lobby
	title, found := selectGFNWindow(windows, true)
	if !found || cleanTitle(title) != "Starfield" {
		t.Fatalf("selectGFNWindow(detectBrowser=true) = (%q, %v), want Starfield", title, found)
	}

	// Browser disabled: ignores browser game and returns native lobby
	title, found = selectGFNWindow(windows, false)
	if !found || cleanTitle(title) != "" {
		t.Fatalf("selectGFNWindow(detectBrowser=false) = (%q, %v), want native lobby", title, found)
	}

	// Native active game takes precedence over browser active game
	windows = append(windows, windowInfo{AppID: "com.nvidia.geforcenow", Title: "Alan Wake 2 on GeForce NOW"})
	title, found = selectGFNWindow(windows, true)
	if !found || cleanTitle(title) != "Alan Wake 2" {
		t.Fatalf("selectGFNWindow(native+browser) = (%q, %v), want Alan Wake 2", title, found)
	}
}

func TestDecodeHyprlandClientsJSON(t *testing.T) {
	payload := []byte(`[
		{"class": "discord", "initialClass": "discord", "title": "Discord"},
		{"class": "GeForceNOW", "initialClass": "GeForceNOW", "title": "The Witcher 3: Wild Hunt on GeForce NOW"},
		{"class": "google-chrome", "initialClass": "google-chrome", "title": "Cyberpunk 2077 on GeForce NOW - Google Chrome"}
	]`)

	windows, err := decodeHyprlandClientsJSON(payload)
	if err != nil {
		t.Fatalf("decodeHyprlandClientsJSON() error: %v", err)
	}
	title, found := selectGFNWindow(windows, true)
	if !found || cleanTitle(title) != "The Witcher 3: Wild Hunt" {
		t.Fatalf("Hyprland selectGFNWindow = (%q, %v), want The Witcher 3: Wild Hunt", title, found)
	}
}

func TestDecodeSwayTreeJSON(t *testing.T) {
	payload := []byte(`{
		"name": "root",
		"nodes": [
			{
				"name": "workspace 1",
				"nodes": [
					{"name": "Discord", "app_id": "discord"},
					{"name": "Cyberpunk 2077 on GeForce NOW - Chromium", "app_id": "chromium"}
				],
				"floating_nodes": [
					{"name": "Control on GeForce NOW", "window_properties": {"class": "GeForceNOW"}}
				]
			}
		]
	}`)

	windows, err := decodeSwayTreeJSON(payload)
	if err != nil {
		t.Fatalf("decodeSwayTreeJSON() error: %v", err)
	}

	// Floating native GFN XWayland window preferred over tiled Chromium tab
	title, found := selectGFNWindow(windows, true)
	if !found || cleanTitle(title) != "Control" {
		t.Fatalf("Sway selectGFNWindow = (%q, %v), want Control", title, found)
	}
}

func TestExtensionFilesInSync(t *testing.T) {
	files := []string{"extension.js", "metadata.json"}
	for _, name := range files {
		embedded, err := extensionFiles.ReadFile(name)
		if err != nil {
			t.Fatalf("read embedded %s: %v", name, err)
		}
		repoPath := filepath.Join("..", "..", "gnome-extension", name)
		repoBytes, err := os.ReadFile(repoPath)
		if err != nil {
			t.Fatalf("read %s: %v", repoPath, err)
		}
		if !bytes.Equal(embedded, repoBytes) {
			t.Errorf("internal/detector/%s is out of sync with gnome-extension/%s", name, name)
		}
	}
}
