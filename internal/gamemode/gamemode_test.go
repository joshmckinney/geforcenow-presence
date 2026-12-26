package gamemode

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type fakeBackend struct {
	idleAcquired   int
	idleReleased   int
	powerAcquired  int
	powerReleased  int
	wifiPSAcquired int
	wifiPSReleased int
	playingMedia   []string
	resumedMedia   []string
	hooks          []string
}

func (f *fakeBackend) acquireIdleInhibit(_ string) (func(), error) {
	f.idleAcquired++
	return func() { f.idleReleased++ }, nil
}

func (f *fakeBackend) acquirePowerProfile(_ string) (func(), error) {
	f.powerAcquired++
	return func() { f.powerReleased++ }, nil
}

func (f *fakeBackend) acquireWiFiPowerSave() (func(), error) {
	f.wifiPSAcquired++
	return func() { f.wifiPSReleased++ }, nil
}

func (f *fakeBackend) pausePlayingMedia() ([]string, error) {
	return append([]string(nil), f.playingMedia...), nil
}

func (f *fakeBackend) resumeMedia(players []string) {
	f.resumedMedia = append(f.resumedMedia, players...)
}

func (f *fakeBackend) runHook(rawCmd, gameName, event string) {
	f.hooks = append(f.hooks, event+":"+gameName+":"+rawCmd)
}

func TestControllerLifecycle(t *testing.T) {
	fb := &fakeBackend{
		playingMedia: []string{"org.mpris.MediaPlayer2.spotify"},
	}
	ctrl := &Controller{backend: fb}
	cfg := Config{
		InhibitIdle:             true,
		AutoPauseMedia:          true,
		AutoResumeMedia:         true,
		PerformancePowerProfile: true,
		DisableWiFiPowerSave:    true,
		OnGameStartCommand:      "notify-start",
		OnGameStopCommand:       "notify-stop",
	}

	ctrl.Activate("Example Game", cfg)
	if !ctrl.IsActive() {
		t.Fatal("expected controller to be active")
	}
	// Idempotent repeat call for same game
	ctrl.Activate("Example Game", cfg)
	if fb.idleAcquired != 1 || fb.powerAcquired != 1 || fb.wifiPSAcquired != 1 {
		t.Fatalf("expected 1 acquire each, got idle=%d power=%d wifi=%d", fb.idleAcquired, fb.powerAcquired, fb.wifiPSAcquired)
	}

	// Switch game while active should fire stop for old + start for new without re-acquiring holds
	ctrl.Activate("Second Game", cfg)
	if fb.idleAcquired != 1 || fb.powerAcquired != 1 || fb.wifiPSAcquired != 1 {
		t.Fatalf("holds should stay active across game switch, got idle=%d power=%d wifi=%d", fb.idleAcquired, fb.powerAcquired, fb.wifiPSAcquired)
	}

	// Live config toggle off should release immediately
	cfgOff := cfg
	cfgOff.InhibitIdle = false
	cfgOff.PerformancePowerProfile = false
	cfgOff.DisableWiFiPowerSave = false
	ctrl.SyncConfig(cfgOff)
	if fb.idleReleased != 1 || fb.powerReleased != 1 || fb.wifiPSReleased != 1 {
		t.Fatalf("expected live release, got idle=%d power=%d wifi=%d", fb.idleReleased, fb.powerReleased, fb.wifiPSReleased)
	}

	// Deactivate should resume paused media and fire stop hook
	ctrl.Deactivate(cfgOff)
	if ctrl.IsActive() {
		t.Fatal("expected controller to be inactive")
	}
	if !reflect.DeepEqual(fb.resumedMedia, []string{"org.mpris.MediaPlayer2.spotify"}) {
		t.Fatalf("expected spotify to be resumed, got %v", fb.resumedMedia)
	}

	wantHooks := []string{
		"start:Example Game:notify-start",
		"stop:Example Game:notify-stop",
		"start:Second Game:notify-start",
		"stop:Second Game:notify-stop",
	}
	if !reflect.DeepEqual(fb.hooks, wantHooks) {
		t.Fatalf("hooks = %v, want %v", fb.hooks, wantHooks)
	}
}

func TestSplitCommandArgs(t *testing.T) {
	got := splitCommandArgs(`pactl set-default-sink "alsa_output.usb headset"`)
	want := []string{"pactl", "set-default-sink", "alsa_output.usb headset"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseWiFiPowerSaveEnabled(t *testing.T) {
	if !parseWiFiPowerSaveEnabled("Power save: on\n") {
		t.Fatal("expected 'Power save: on' to be true")
	}
	if parseWiFiPowerSaveEnabled("Power save: off\n") {
		t.Fatal("expected 'Power save: off' to be false")
	}
	if parseWiFiPowerSaveEnabled("") {
		t.Fatal("expected empty output to be false")
	}
}

func TestActiveWiFiInterfaces(t *testing.T) {
	root := t.TempDir()
	// Active Wi-Fi interface
	if err := os.MkdirAll(filepath.Join(root, "wlp2s0", "wireless"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "wlp2s0", "operstate"), []byte("up\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Down Wi-Fi interface (should be skipped)
	if err := os.MkdirAll(filepath.Join(root, "wlp3s0", "wireless"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "wlp3s0", "operstate"), []byte("down\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Wired interface (no wireless dir, should be skipped)
	if err := os.MkdirAll(filepath.Join(root, "eth0"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "eth0", "operstate"), []byte("up\n"), 0644); err != nil {
		t.Fatal(err)
	}

	got := activeWiFiInterfaces(root)
	want := []string{"wlp2s0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("activeWiFiInterfaces = %v, want %v", got, want)
	}
}
