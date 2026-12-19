package gamemode

import (
	"reflect"
	"testing"
)

type fakeBackend struct {
	idleAcquired  int
	idleReleased  int
	powerAcquired int
	powerReleased int
	playingMedia  []string
	resumedMedia  []string
	hooks         []string
}

func (f *fakeBackend) acquireIdleInhibit(_ string) (func(), error) {
	f.idleAcquired++
	return func() { f.idleReleased++ }, nil
}

func (f *fakeBackend) acquirePowerProfile(_ string) (func(), error) {
	f.powerAcquired++
	return func() { f.powerReleased++ }, nil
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
		OnGameStartCommand:      "notify-start",
		OnGameStopCommand:       "notify-stop",
	}

	ctrl.Activate("Example Game", cfg)
	if !ctrl.IsActive() {
		t.Fatal("expected controller to be active")
	}
	// Idempotent repeat call for same game
	ctrl.Activate("Example Game", cfg)
	if fb.idleAcquired != 1 || fb.powerAcquired != 1 {
		t.Fatalf("expected 1 acquire each, got idle=%d power=%d", fb.idleAcquired, fb.powerAcquired)
	}

	// Switch game while active should fire stop for old + start for new without re-acquiring holds
	ctrl.Activate("Second Game", cfg)
	if fb.idleAcquired != 1 || fb.powerAcquired != 1 {
		t.Fatalf("holds should stay active across game switch, got idle=%d power=%d", fb.idleAcquired, fb.powerAcquired)
	}

	// Live config toggle off should release immediately
	cfgOff := cfg
	cfgOff.InhibitIdle = false
	cfgOff.PerformancePowerProfile = false
	ctrl.SyncConfig(cfgOff)
	if fb.idleReleased != 1 || fb.powerReleased != 1 {
		t.Fatalf("expected live release, got idle=%d power=%d", fb.idleReleased, fb.powerReleased)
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
