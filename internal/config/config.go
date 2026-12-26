package config

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// GamepadBindings configures the controller chord button mapping.
// Supported buttons: guide, lb, rb, select, start, a, b, x, y, l3, r3 (and "none" to disable an action).
type GamepadBindings struct {
	Modifier    string `json:"modifier,omitempty"`
	QuickComms  string `json:"quick_comms,omitempty"`
	MicMute     string `json:"mic_mute,omitempty"`
	TogglePause string `json:"toggle_pause,omitempty"`
}

// DefaultGamepadBindings returns the standard controller chord bindings.
func DefaultGamepadBindings() GamepadBindings {
	return GamepadBindings{
		Modifier:    "guide",
		QuickComms:  "lb",
		MicMute:     "rb",
		TogglePause: "select",
	}
}

// AppSettings represents the application settings.
type AppSettings struct {
	Language                string            `json:"language"`
	StartGFNOnLaunch        bool              `json:"start_gfn_on_launch"`
	GFNClient               string            `json:"gfn_client,omitempty"`
	GFNLaunchCommand        string            `json:"gfn_launch_command,omitempty"`
	StartDiscordOnLaunch    bool              `json:"start_discord_on_launch"`
	DiscordClient           string            `json:"discord_client,omitempty"`
	DiscordLaunchCommand    string            `json:"discord_launch_command,omitempty"`
	PollingInterval         int               `json:"polling_interval"`
	StartupDelay            int               `json:"startup_delay"`
	EnableGameHistory       bool              `json:"enable_game_history"`
	ShowPlayingOnGFN        bool              `json:"show_playing_on_gfn"`
	CustomGFNStatus         string            `json:"custom_gfn_status,omitempty"`
	CustomClientID          string            `json:"custom_client_id,omitempty"`
	DetectBrowserGFN        bool              `json:"detect_browser_gfn"`
	ShowSteamButton         bool              `json:"show_steam_button"`
	UpdateChannel           string            `json:"update_channel,omitempty"`
	InhibitIdleOnGame       bool              `json:"inhibit_idle_on_game"`
	AutoPauseMedia          bool              `json:"auto_pause_media"`
	AutoResumeMedia         bool              `json:"auto_resume_media"`
	PerformancePowerProfile bool              `json:"performance_power_profile"`
	DisableWiFiPowerSave    bool              `json:"disable_wifi_power_save"`
	EnableGamepadChords     bool              `json:"enable_gamepad_chords"`
	GamepadBindings         GamepadBindings   `json:"gamepad_bindings,omitempty"`
	OnGameStartCommand      string            `json:"on_game_start_command,omitempty"`
	OnGameStopCommand       string            `json:"on_game_stop_command,omitempty"`
	IgnoredGames            []string          `json:"ignored_games,omitempty"`
	GameOverrides           map[string]string `json:"game_overrides,omitempty"`
	StatusColors            map[string]string `json:"status_colors"`
}

// Manager handles loading and saving configuration.
type Manager struct {
	mu              sync.RWMutex
	configDir       string
	stateDir        string
	appSettings     AppSettings
	appSettingsPath string
}

// NewManager creates a new config manager.
func NewManager(configDir string, stateDir string) *Manager {
	m := &Manager{
		configDir:       configDir,
		stateDir:        stateDir,
		appSettingsPath: filepath.Join(configDir, "app_settings.json"),
		appSettings: AppSettings{
			Language:                "",
			StartGFNOnLaunch:        false,
			StartDiscordOnLaunch:    false,
			PollingInterval:         10,
			StartupDelay:            5,
			EnableGameHistory:       false,
			ShowPlayingOnGFN:        true,
			DetectBrowserGFN:        true,
			ShowSteamButton:         true,
			InhibitIdleOnGame:       true,
			AutoPauseMedia:          false,
			AutoResumeMedia:         true,
			PerformancePowerProfile: false,
			DisableWiFiPowerSave:    false,
			EnableGamepadChords:     true,
			GamepadBindings:         DefaultGamepadBindings(),
			StatusColors: map[string]string{
				"playing":      "#2ecc71",
				"waiting":      "#f1c40f",
				"error":        "#e74c3c",
				"disconnected": "#e74c3c",
			},
		},
	}
	m.load()
	return m
}

func (m *Manager) load() {
	// Try user config first
	data, err := os.ReadFile(m.appSettingsPath)
	if err == nil {
		if err := json.Unmarshal(data, &m.appSettings); err == nil {
			return
		}
		log.Printf("Error parsing user app_settings.json: %v", err)
	}

	// Try system fallback (/etc/geforcenow-presence/app_settings.json)
	systemPath := "/etc/geforcenow-presence/app_settings.json"
	data, err = os.ReadFile(systemPath)
	if err == nil {
		if err := json.Unmarshal(data, &m.appSettings); err == nil {
			log.Println("Loaded system-wide default settings")
			// Immediately save to user dir for persistence
			m.saveAppSettings()
			return
		}
	}

	// Fallback to defaults
	m.saveAppSettings()
}

func (m *Manager) saveAppSettings() {
	if err := os.MkdirAll(m.configDir, 0755); err != nil {
		log.Printf("Error creating config directory: %v", err)
		return
	}

	data, err := json.MarshalIndent(m.appSettings, "", "    ")
	if err != nil {
		log.Printf("Error marshaling app settings: %v", err)
		return
	}
	if err := os.WriteFile(m.appSettingsPath, data, 0644); err != nil {
		log.Printf("Error saving app_settings.json: %v", err)
	}
}

// GetConfigDir returns the base configuration directory path.
func (m *Manager) GetConfigDir() string {
	return m.configDir
}

// GetStateDir returns the base state directory path.
func (m *Manager) GetStateDir() string {
	return m.stateDir
}

// GetSettings returns a copy of the current app settings.
func (m *Manager) GetSettings() AppSettings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.appSettings
}

// SetSettings updates and saves the app settings.
func (m *Manager) SetSettings(settings AppSettings) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.appSettings = settings
	m.saveAppSettings()
}
