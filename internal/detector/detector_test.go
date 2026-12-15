package detector

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestParseNiriWindowsJSON(t *testing.T) {
	realSessionPayload := []byte(`[
		{"id":75,"title":"@Alex - Discord","app_id":"discord","pid":80914,"workspace_id":7,"is_focused":false},
		{"id":70,"title":"All Mail (157 unread)","app_id":"org.gnome.Evolution","pid":65459,"workspace_id":1,"is_focused":false},
		{"id":71,"title":"Orbit Runner 4: Low Gravity on GeForce NOW","app_id":"GeForceNOW","pid":3428,"workspace_id":7,"is_focused":false}
	]`)

	got := parseNiriWindowsJSON(realSessionPayload)
	want := "Orbit Runner 4: Low Gravity on GeForce NOW"
	if got != want {
		t.Fatalf("parseNiriWindowsJSON() = %q, want %q", got, want)
	}

	if cleaned := cleanTitle(got); cleaned != "Orbit Runner 4: Low Gravity" {
		t.Fatalf("cleanTitle(%q) = %q, want %q", got, cleaned, "Orbit Runner 4: Low Gravity")
	}
}

func TestParseNiriWindowsJSON_PrefersActiveGameWindow(t *testing.T) {
	multiWindowPayload := []byte(`[
		{"id":1,"title":"GeForce NOW","app_id":"GeForceNOW"},
		{"id":2,"title":"GeForce NOW","app_id":"geforcenow-presence"},
		{"id":3,"title":"Neon Horizon 2099® on GeForce NOW","app_id":"com.nvidia.geforcenow"}
	]`)

	got := parseNiriWindowsJSON(multiWindowPayload)
	want := "Neon Horizon 2099® on GeForce NOW"
	if got != want {
		t.Fatalf("parseNiriWindowsJSON() = %q, want %q", got, want)
	}

	if cleaned := cleanTitle(got); cleaned != "Neon Horizon 2099" {
		t.Fatalf("cleanTitle(%q) = %q, want %q", got, cleaned, "Neon Horizon 2099")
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
		{"English on", "Neon Horizon 2099® on GeForce NOW", "Neon Horizon 2099"},
		{"Spanish en", "Neon Horizon 2099 en GeForce NOW", "Neon Horizon 2099"},
		{"German auf", "Neon Horizon 2099 auf GeForce NOW", "Neon Horizon 2099"},
		{"French sur", "The Wanderer 3: Frost Peak sur GeForce NOW", "The Wanderer 3: Frost Peak"},
		{"Portuguese no", "Ember's Gate 3 no GeForce NOW", "Ember's Gate 3"},
		{"Portuguese em", "Ember's Gate 3 em GeForce NOW", "Ember's Gate 3"},
		{"Italian su", "Ashen Crown su GeForce NOW", "Ashen Crown"},
		{"Dutch op", "Cavern Sentinel op GeForce NOW", "Cavern Sentinel"},
		{"Swedish på", "Fjordlands på GeForce NOW", "Fjordlands"},
		{"Polish w", "Neon Horizon 2099 w GeForce NOW", "Neon Horizon 2099"},
		{"Polish na", "Neon Horizon 2099 na GeForce NOW", "Neon Horizon 2099"},
		{"Russian в", "Neon Horizon 2099 в GeForce NOW", "Neon Horizon 2099"},
		{"Ukrainian на", "D.R.I.F.T.E.R. 2 на GeForce NOW", "D.R.I.F.T.E.R. 2"},
		{"Pipe separator", "Cinder II | GeForce NOW", "Cinder II"},
		{"Japanese prefix", "GeForce NOW で Neon Horizon 2099", "Neon Horizon 2099"},
		{"Korean prefix", "GeForce NOW에서 Neon Horizon 2099", "Neon Horizon 2099"},
		{"Turkish prefix", "GeForce NOW'da Neon Horizon 2099", "Neon Horizon 2099"},
		{"Generic lobby", "GeForce NOW", ""},
		{"Generic games tab", "GeForce NOW - Games", ""},
		{"Tag suffix stripped", "Summit Rivals™ - W2 on GeForce NOW", "Summit Rivals"},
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
		{"Chrome game session", "google-chrome", "Neon Horizon 2099 on GeForce NOW - Google Chrome", true, "Neon Horizon 2099"},
		{"Firefox game session", "firefox", "Ember's Gate 3 on GeForce NOW — Mozilla Firefox", true, "Ember's Gate 3"},
		{"Edge game session", "microsoft-edge", "The Wanderer 3: Frost Peak on GeForce NOW - Microsoft Edge", true, "The Wanderer 3: Frost Peak"},
		{"Brave localized German", "brave-browser", "Neon Horizon 2099 auf GeForce NOW - Brave", true, "Neon Horizon 2099"},
		{"Vivaldi localized French", "vivaldi-stable", "Ashen Crown sur GeForce NOW - Vivaldi", true, "Ashen Crown"},
		{"Chrome GFN PWA game", "chrome-play.geforcenow.com__-Default", "Cinder II on GeForce NOW", true, "Cinder II"},
		{"Edge GFN PWA lobby", "msedge-play.geforcenow.com__-Default", "GeForce NOW", true, ""},
		{"Chrome GFN lobby tab", "google-chrome", "GeForce NOW - Google Chrome", true, ""},
		{"Chrome NVIDIA lobby tab", "google-chrome", "NVIDIA GeForce NOW - Google Chrome", true, ""},
		{"Reject GitHub repo tab", "firefox", "joshmckinney/geforcenow-presence — Mozilla Firefox", false, ""},
		{"Reject Reddit discussion tab", "google-chrome", "GeForce NOW Linux review : r/GeForceNOW - Google Chrome", false, ""},
		{"Reject YouTube review tab", "brave-browser", "Testing Neon Horizon 2099 on GeForce NOW in 2026 - YouTube - Brave", false, ""},
		{"Reject non-browser app", "code", "Neon Horizon 2099 on GeForce NOW", false, ""},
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
		{AppID: "google-chrome", Title: "Starward on GeForce NOW - Google Chrome"},
		{AppID: "GeForceNOW", Title: "GeForce NOW"},
	}

	// Browser enabled: picks active browser game over native lobby
	title, found := selectGFNWindow(windows, true)
	if !found || cleanTitle(title) != "Starward" {
		t.Fatalf("selectGFNWindow(detectBrowser=true) = (%q, %v), want Starward", title, found)
	}

	// Browser disabled: ignores browser game and returns native lobby
	title, found = selectGFNWindow(windows, false)
	if !found || cleanTitle(title) != "" {
		t.Fatalf("selectGFNWindow(detectBrowser=false) = (%q, %v), want native lobby", title, found)
	}

	// Native active game takes precedence over browser active game
	windows = append(windows, windowInfo{AppID: "com.nvidia.geforcenow", Title: "Lantern Watch 2 on GeForce NOW"})
	title, found = selectGFNWindow(windows, true)
	if !found || cleanTitle(title) != "Lantern Watch 2" {
		t.Fatalf("selectGFNWindow(native+browser) = (%q, %v), want Lantern Watch 2", title, found)
	}
}

func TestDecodeHyprlandClientsJSON(t *testing.T) {
	payload := []byte(`[
		{"class": "discord", "initialClass": "discord", "title": "Discord"},
		{"class": "GeForceNOW", "initialClass": "GeForceNOW", "title": "The Wanderer 3: Frost Peak on GeForce NOW"},
		{"class": "google-chrome", "initialClass": "google-chrome", "title": "Neon Horizon 2099 on GeForce NOW - Google Chrome"}
	]`)

	windows, err := decodeHyprlandClientsJSON(payload)
	if err != nil {
		t.Fatalf("decodeHyprlandClientsJSON() error: %v", err)
	}
	title, found := selectGFNWindow(windows, true)
	if !found || cleanTitle(title) != "The Wanderer 3: Frost Peak" {
		t.Fatalf("Hyprland selectGFNWindow = (%q, %v), want The Wanderer 3: Frost Peak", title, found)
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
					{"name": "Neon Horizon 2099 on GeForce NOW - Chromium", "app_id": "chromium"}
				],
				"floating_nodes": [
					{"name": "Signal Break on GeForce NOW", "window_properties": {"class": "GeForceNOW"}}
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
	if !found || cleanTitle(title) != "Signal Break" {
		t.Fatalf("Sway selectGFNWindow = (%q, %v), want Signal Break", title, found)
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
