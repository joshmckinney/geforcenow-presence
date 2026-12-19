package comms

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// MicStatus describes the current default microphone state via PipeWire or PulseAudio.
type MicStatus struct {
	Available      bool    `json:"available"`
	Muted          bool    `json:"muted"`
	Volume         float64 `json:"volume,omitempty"`
	Backend        string  `json:"backend,omitempty"`
	VoiceAppActive string  `json:"voice_app_active,omitempty"`
}

// GetMicStatus queries the default audio source mute/volume state via PipeWire (wpctl) or PulseAudio (pactl).
func GetMicStatus() MicStatus {
	if _, err := exec.LookPath("wpctl"); err == nil {
		if out, err := exec.Command("wpctl", "get-volume", "@DEFAULT_AUDIO_SOURCE@").Output(); err == nil {
			vol, muted, ok := parseWpctlVolume(string(out))
			if ok {
				return MicStatus{
					Available:      true,
					Muted:          muted,
					Volume:         vol,
					Backend:        "pipewire (wpctl)",
					VoiceAppActive: DetectActiveVoiceApp(),
				}
			}
		}
	}

	if _, err := exec.LookPath("pactl"); err == nil {
		if out, err := exec.Command("pactl", "get-source-mute", "@DEFAULT_SOURCE@").Output(); err == nil {
			if muted, ok := parsePactlMute(string(out)); ok {
				return MicStatus{
					Available:      true,
					Muted:          muted,
					Backend:        "pulseaudio (pactl)",
					VoiceAppActive: DetectActiveVoiceApp(),
				}
			}
		}
	}

	return MicStatus{Available: false}
}

// ToggleMicMute toggles the default microphone mute state via PipeWire (wpctl) or PulseAudio (pactl).
// Returns the new muted state.
func ToggleMicMute() (bool, error) {
	if _, err := exec.LookPath("wpctl"); err == nil {
		if err := exec.Command("wpctl", "set-mute", "@DEFAULT_AUDIO_SOURCE@", "toggle").Run(); err == nil {
			out, err := exec.Command("wpctl", "get-volume", "@DEFAULT_AUDIO_SOURCE@").Output()
			if err != nil {
				return false, fmt.Errorf("wpctl get-volume after toggle: %w", err)
			}
			_, muted, ok := parseWpctlVolume(string(out))
			if !ok {
				return false, fmt.Errorf("unexpected wpctl output: %q", strings.TrimSpace(string(out)))
			}
			return muted, nil
		}
	}

	if _, err := exec.LookPath("pactl"); err == nil {
		if err := exec.Command("pactl", "set-source-mute", "@DEFAULT_SOURCE@", "toggle").Run(); err == nil {
			out, err := exec.Command("pactl", "get-source-mute", "@DEFAULT_SOURCE@").Output()
			if err != nil {
				return false, fmt.Errorf("pactl get-source-mute after toggle: %w", err)
			}
			muted, ok := parsePactlMute(string(out))
			if !ok {
				return false, fmt.Errorf("unexpected pactl output: %q", strings.TrimSpace(string(out)))
			}
			return muted, nil
		}
	}

	return false, fmt.Errorf("neither wpctl (PipeWire) nor pactl (PulseAudio) is available")
}

// DetectActiveVoiceApp inspects PipeWire/PulseAudio capture streams to check whether Discord,
// Vesktop, or another voice client is actively capturing the microphone.
func DetectActiveVoiceApp() string {
	if _, err := exec.LookPath("pactl"); err == nil {
		if out, err := exec.Command("pactl", "list", "source-outputs").Output(); err == nil {
			if app := parseActiveVoiceAppPactl(string(out)); app != "" {
				return app
			}
		}
	}
	if _, err := exec.LookPath("wpctl"); err == nil {
		if out, err := exec.Command("wpctl", "status").Output(); err == nil {
			if app := parseActiveVoiceAppWpctl(string(out)); app != "" {
				return app
			}
		}
	}
	return ""
}

func parseWpctlVolume(output string) (volume float64, muted bool, ok bool) {
	trimmed := strings.TrimSpace(output)
	if !strings.HasPrefix(trimmed, "Volume:") {
		return 0, false, false
	}
	fields := strings.Fields(trimmed)
	if len(fields) < 2 {
		return 0, false, false
	}
	vol, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return 0, false, false
	}
	muted = strings.Contains(strings.ToUpper(trimmed), "[MUTED]")
	return vol, muted, true
}

func parsePactlMute(output string) (muted bool, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(output))
	if strings.Contains(lower, "mute: yes") {
		return true, true
	}
	if strings.Contains(lower, "mute: no") {
		return false, true
	}
	return false, false
}

func parseActiveVoiceAppPactl(output string) string {
	voiceHints := []struct {
		substr string
		label  string
	}{
		{"vesktop", "Vesktop"},
		{"discord", "Discord"},
		{"equibop", "Equibop"},
		{"legcord", "Legcord"},
		{"armcord", "ArmCord"},
		{"webcord", "WebCord"},
		{"dorion", "Dorion"},
		{"webrtc", "Voice Chat (WebRTC)"},
	}

	lower := strings.ToLower(output)
	for _, h := range voiceHints {
		if strings.Contains(lower, h.substr) {
			return h.label
		}
	}
	return ""
}

func parseActiveVoiceAppWpctl(output string) string {
	// Only inspect lines inside the "Streams:" section under Audio so sinks/sources don't false-match.
	inStreams := false
	voiceHints := []struct {
		substr string
		label  string
	}{
		{"vesktop", "Vesktop"},
		{"discord", "Discord"},
		{"equibop", "Equibop"},
		{"legcord", "Legcord"},
		{"webrtc", "Voice Chat (WebRTC)"},
	}

	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasSuffix(trimmed, "Streams:") {
			inStreams = true
			continue
		}
		if inStreams && (strings.HasPrefix(trimmed, "Video") || strings.HasPrefix(trimmed, "Settings")) {
			inStreams = false
			continue
		}
		if !inStreams {
			continue
		}
		lower := strings.ToLower(trimmed)
		for _, h := range voiceHints {
			if strings.Contains(lower, h.substr) {
				return h.label
			}
		}
	}
	return ""
}
