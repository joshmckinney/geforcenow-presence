package presence

import (
	"testing"
	"testing/fstest"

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
	ignored := []string{"  HuniePop ", "Secret Game"}
	if !isGameIgnored("huniepop", ignored) {
		t.Error("expected case-insensitive match for HuniePop")
	}
	if isGameIgnored("Cyberpunk 2077", ignored) {
		t.Error("expected Cyberpunk 2077 not to be ignored")
	}
}
