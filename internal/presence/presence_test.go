package presence

import (
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/joshmckinney/geforcenow-presence/internal/config"
	"github.com/joshmckinney/geforcenow-presence/internal/i18n"
)

func TestResolveGFNStatus(t *testing.T) {
	memFS := fstest.MapFS{
		"en.json": &fstest.MapFile{Data: []byte(`{"presence_playing_on_gfn": "Playing on GeForce NOW"}`)},
		"de.json": &fstest.MapFile{Data: []byte(`{"presence_playing_on_gfn": "Spielt auf GeForce NOW"}`)},
	}
	i18n.SetFallbackFS(memFS)
	t.Cleanup(func() {
		i18n.SetFallbackFS(nil)
		i18n.LoadLocale("", "en")
	})

	i18n.LoadLocale("", "de")

	t.Run("disabled returns empty even with custom text", func(t *testing.T) {
		got := resolveGFNStatus(config.AppSettings{
			ShowPlayingOnGFN: false,
			CustomGFNStatus:  "Custom Status",
		})
		if got != "" {
			t.Fatalf("resolveGFNStatus() = %q, want empty", got)
		}
	})

	t.Run("enabled uses localized default", func(t *testing.T) {
		got := resolveGFNStatus(config.AppSettings{
			ShowPlayingOnGFN: true,
		})
		if got != "Spielt auf GeForce NOW" {
			t.Fatalf("resolveGFNStatus() = %q, want %q", got, "Spielt auf GeForce NOW")
		}
	})

	t.Run("custom override takes precedence over locale", func(t *testing.T) {
		got := resolveGFNStatus(config.AppSettings{
			ShowPlayingOnGFN: true,
			CustomGFNStatus:  "  Playing on GeForce NOW Ultimate  ",
		})
		if got != "Playing on GeForce NOW Ultimate" {
			t.Fatalf("resolveGFNStatus() = %q, want %q", got, "Playing on GeForce NOW Ultimate")
		}
	})
}

func TestIsGameIgnored(t *testing.T) {
	ignored := []string{"  PuzzlePop ", "Secret Game"}
	if !isGameIgnored("puzzlepop", ignored) {
		t.Error("expected case-insensitive match for PuzzlePop")
	}
	if isGameIgnored("Neon Horizon 2099", ignored) {
		t.Error("expected Neon Horizon 2099 not to be ignored")
	}
}

func TestResolveDefaultClientIDAndGameOverrides(t *testing.T) {
	if got := resolveDefaultClientID(config.AppSettings{}); got != defaultClientID {
		t.Errorf("default client ID = %q, want %q", got, defaultClientID)
	}
	if got := resolveDefaultClientID(config.AppSettings{CustomClientID: " 999888777 "}); got != "999888777" {
		t.Errorf("custom client ID = %q, want 999888777", got)
	}

	overrides := map[string]string{
		"Iron Bastion - Standard Edition": "Iron Bastion",
	}
	if got := applyGameOverride("iron bastion - standard edition", overrides); got != "Iron Bastion" {
		t.Errorf("applyGameOverride() = %q, want Iron Bastion", got)
	}
	if got := applyGameOverride("Riftway 2", overrides); got != "Riftway 2" {
		t.Errorf("applyGameOverride(unmatched) = %q, want Riftway 2", got)
	}
}

func TestUpdateStateEmitsOnDirectGameSwitch(t *testing.T) {
	m := &Manager{}
	var emitted []StatusSnapshot
	m.SetOnStatusChange(func(snap StatusSnapshot) {
		emitted = append(emitted, snap)
	})

	// Simulate playing Game A
	m.mu.Lock()
	m.lastGame = "Neon Horizon 2099"
	m.startTime = time.Now().Unix()
	m.mu.Unlock()
	m.updateState("playing", "Neon Horizon 2099")

	// Same state + same game should NOT re-emit
	m.updateState("playing", "Neon Horizon 2099")

	// Direct switch to Game B while still "playing" MUST emit
	m.mu.Lock()
	m.lastGame = "Ashen Crown"
	m.mu.Unlock()
	m.updateState("playing", "Ashen Crown")

	if len(emitted) != 2 {
		t.Fatalf("expected 2 status change emissions, got %d: %+v", len(emitted), emitted)
	}
	if emitted[0].Game != "Neon Horizon 2099" || emitted[1].Game != "Ashen Crown" {
		t.Errorf("unexpected emitted games: %+v", emitted)
	}
}

func TestManagerSnapshotConcurrentAccess(t *testing.T) {
	m := &Manager{}
	var wg sync.WaitGroup

	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			m.SetPaused(i%2 == 0)
			m.mu.Lock()
			m.lastGame = "Neon Horizon 2099"
			m.lastClientID = "123456"
			m.overrideGame = "Override"
			m.mu.Unlock()
			m.updateState("playing", "Neon Horizon 2099")
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_ = m.Snapshot()
			_ = m.IsPaused()
		}
	}()
	wg.Wait()
}
