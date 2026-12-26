package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNewManager(t *testing.T) {
	tmpDir := t.TempDir()

	m := NewManager(tmpDir, tmpDir)
	if m == nil {
		t.Fatal("Expected NewManager to return a non-nil manager")
	}

	if m.GetConfigDir() != tmpDir {
		t.Errorf("Expected config dir %s, got %s", tmpDir, m.GetConfigDir())
	}

	settings := m.GetSettings()
	if settings.PollingInterval != 10 {
		t.Errorf("Expected default PollingInterval 10, got %d", settings.PollingInterval)
	}
	if !settings.ShowPlayingOnGFN {
		t.Error("Expected default ShowPlayingOnGFN to be true")
	}
	if !settings.InhibitIdleOnGame {
		t.Error("Expected default InhibitIdleOnGame to be true")
	}
	if !settings.AutoResumeMedia {
		t.Error("Expected default AutoResumeMedia to be true")
	}
	if !settings.EnableGamepadChords {
		t.Error("Expected default EnableGamepadChords to be true")
	}
	if settings.AutoPauseMedia || settings.PerformancePowerProfile || settings.DisableWiFiPowerSave {
		t.Error("Expected AutoPauseMedia, PerformancePowerProfile, and DisableWiFiPowerSave to default to false")
	}
}

func TestSaveAndLoadSettings(t *testing.T) {
	tmpDir := t.TempDir()

	m := NewManager(tmpDir, tmpDir)
	newSettings := AppSettings{
		Language:             "fr",
		StartGFNOnLaunch:     true,
		StartDiscordOnLaunch: true,
		PollingInterval:      30,
		StartupDelay:         10,
		GamepadBindings: GamepadBindings{
			Modifier:    "select",
			QuickComms:  "x",
			MicMute:     "y",
			TogglePause: "start",
		},
	}

	m.SetSettings(newSettings)

	// Create a new manager to verify loading from disk
	m2 := NewManager(tmpDir, tmpDir)
	loadedSettings := m2.GetSettings()

	if !reflect.DeepEqual(loadedSettings, newSettings) {
		t.Errorf("Expected %+v, got %+v", newSettings, loadedSettings)
	}
}

func TestLoadExistingFile(t *testing.T) {
	tmpDir := t.TempDir()

	settingsPath := filepath.Join(tmpDir, "app_settings.json")
	content := `{
		"language": "de",
		"start_gfn_on_launch": true,
		"polling_interval": 60
	}`
	if err := os.WriteFile(settingsPath, []byte(content), 0644); err != nil {
		t.Fatalf("Failed to write mock config file: %v", err)
	}

	m := NewManager(tmpDir, tmpDir)
	settings := m.GetSettings()

	if settings.Language != "de" {
		t.Errorf("Expected language 'de', got '%s'", settings.Language)
	}
	if settings.PollingInterval != 60 {
		t.Errorf("Expected PollingInterval 60, got %d", settings.PollingInterval)
	}
	if !settings.StartGFNOnLaunch {
		t.Error("Expected StartGFNOnLaunch true")
	}
	if !settings.ShowPlayingOnGFN {
		t.Error("Expected legacy config without show_playing_on_gfn to default to true")
	}
	if !settings.InhibitIdleOnGame || !settings.EnableGamepadChords || !settings.AutoResumeMedia {
		t.Error("Expected legacy config without new Gaming Mode keys to preserve safe defaults")
	}
}
