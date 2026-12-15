package main

import (
	"testing"

	"github.com/joshmckinney/geforcenow-presence/internal/dbussvc"
)

func TestFormatElapsed(t *testing.T) {
	tests := []struct {
		secs int64
		want string
	}{
		{0, ""},
		{-5, ""},
		{45, "45s"},
		{60, "1m"},
		{3599, "59m"},
		{3600, "1h 0m"},
		{4320, "1h 12m"},
	}

	for _, tt := range tests {
		if got := formatElapsed(tt.secs); got != tt.want {
			t.Errorf("formatElapsed(%d) = %q, want %q", tt.secs, got, tt.want)
		}
	}
}

func TestFormatWaybarStatus(t *testing.T) {
	playing := formatWaybarStatus(dbussvc.Status{
		State:       "playing",
		Game:        "Neon Horizon 2099",
		ElapsedSecs: 4320,
	})
	if playing.Class != "playing" || playing.Text != "Neon Horizon 2099 (1h 12m)" {
		t.Errorf("unexpected playing Waybar payload: %+v", playing)
	}

	paused := formatWaybarStatus(dbussvc.Status{State: "paused", Paused: true})
	if paused.Class != "paused" || paused.Text != "GFN Paused" {
		t.Errorf("unexpected paused Waybar payload: %+v", paused)
	}

	disconnected := formatWaybarStatus(dbussvc.Status{State: "disconnected"})
	if disconnected.Class != "disconnected" || disconnected.Text != "" {
		t.Errorf("expected empty text for disconnected Waybar payload, got %+v", disconnected)
	}
}

func TestMaybeRunCLIDaemonFlagsFallThrough(t *testing.T) {
	if handled, _ := maybeRunCLI([]string{"--delay", "5"}); handled {
		t.Error("expected --delay daemon flag not to be intercepted by CLI subcommands")
	}
	if handled, _ := maybeRunCLI([]string{"--interval", "10"}); handled {
		t.Error("expected --interval daemon flag not to be intercepted by CLI subcommands")
	}
	if handled, code := maybeRunCLI([]string{"version"}); !handled || code != 0 {
		t.Errorf("expected version command to be handled with code 0, got handled=%v code=%d", handled, code)
	}
}
