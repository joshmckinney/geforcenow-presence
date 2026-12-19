package comms

import "testing"

func TestIsCommsWindow(t *testing.T) {
	tests := []struct {
		appID  string
		title  string
		pref   string
		expect bool
	}{
		{"vesktop", "#general - Vesktop", "auto", true},
		{"dev.vencord.Vesktop", "Vesktop", "vesktop", true},
		{"discord", "Discord", "auto", true},
		{"equibop", "Equibop", "auto", true},
		{"firefox", "GeForce NOW - Mozilla Firefox", "auto", false},
		{"geforcenow-presence", "Discord", "auto", false},
		{"custom-chat", "Custom Chat", "custom-chat", true},
	}

	for _, tc := range tests {
		got := IsCommsWindow(tc.appID, tc.title, tc.pref)
		if got != tc.expect {
			t.Errorf("IsCommsWindow(%q, %q, %q) = %v, want %v", tc.appID, tc.title, tc.pref, got, tc.expect)
		}
	}
}

func TestSelectToggleTarget(t *testing.T) {
	windows := []Window{
		{ID: "1", AppID: "com.nvidia.geforcenow", Title: "Example Game on GeForce NOW", Focused: true},
		{ID: "2", AppID: "dev.vencord.Vesktop", Title: "Vesktop", Focused: false},
		{ID: "3", AppID: "discord", Title: "Discord", Focused: false},
	}

	// From GFN -> switches to preferred Vesktop
	id, label, ok := SelectToggleTarget(windows, "vesktop", "")
	if !ok || id != "2" || label != "comms" {
		t.Fatalf("expected comms window 2, got id=%q label=%q ok=%v", id, label, ok)
	}

	// From focused Vesktop -> returns to GFN
	windows[0].Focused = false
	windows[1].Focused = true
	id, label, ok = SelectToggleTarget(windows, "vesktop", "")
	if !ok || id != "1" || label != "gfn" {
		t.Fatalf("expected gfn window 1, got id=%q label=%q ok=%v", id, label, ok)
	}

	// From focused Vesktop with no GFN -> returns to previously focused window
	noGFN := []Window{
		{ID: "10", AppID: "firefox", Title: "Docs", Focused: false},
		{ID: "2", AppID: "dev.vencord.Vesktop", Title: "Vesktop", Focused: true},
	}
	id, label, ok = SelectToggleTarget(noGFN, "auto", "10")
	if !ok || id != "10" || label != "previous" {
		t.Fatalf("expected previous window 10, got id=%q label=%q ok=%v", id, label, ok)
	}

	// No Discord/Vesktop running
	id, label, ok = SelectToggleTarget([]Window{{ID: "1", AppID: "com.nvidia.geforcenow", Focused: true}}, "auto", "")
	if ok || label != "not_found" || id != "" {
		t.Fatalf("expected not_found, got id=%q label=%q ok=%v", id, label, ok)
	}
}

func TestParseWpctlVolume(t *testing.T) {
	vol, muted, ok := parseWpctlVolume("Volume: 0.85 [MUTED]\n")
	if !ok || !muted || vol != 0.85 {
		t.Fatalf("got vol=%v muted=%v ok=%v", vol, muted, ok)
	}

	vol, muted, ok = parseWpctlVolume("Volume: 1.00")
	if !ok || muted || vol != 1.0 {
		t.Fatalf("got vol=%v muted=%v ok=%v", vol, muted, ok)
	}

	if _, _, ok := parseWpctlVolume("unexpected output"); ok {
		t.Fatal("expected parse failure for unexpected output")
	}
}

func TestParsePactlMute(t *testing.T) {
	if muted, ok := parsePactlMute("Mute: yes\n"); !ok || !muted {
		t.Fatalf("expected muted=true ok=true, got %v %v", muted, ok)
	}
	if muted, ok := parsePactlMute("Mute: no\n"); !ok || muted {
		t.Fatalf("expected muted=false ok=true, got %v %v", muted, ok)
	}
	if _, ok := parsePactlMute("garbage"); ok {
		t.Fatal("expected ok=false")
	}
}

func TestParseActiveVoiceApp(t *testing.T) {
	pactlOut := `
Source Output #42
	Properties:
		application.name = "Vesktop"
		media.name = "RecordStream"
`
	if got := parseActiveVoiceAppPactl(pactlOut); got != "Vesktop" {
		t.Fatalf("got %q, want Vesktop", got)
	}

	wpctlOut := `PipeWire 'pipewire-0'
Audio
 ├─ Devices:
 │      44. Built-in Audio
 ├─ Streams:
 │      72. WEBRTC VoiceEngine
 │             74. input_FL
Video
`
	if got := parseActiveVoiceAppWpctl(wpctlOut); got != "Voice Chat (WebRTC)" {
		t.Fatalf("got %q, want Voice Chat (WebRTC)", got)
	}
}

func TestComputeNiriOverlayGeometry(t *testing.T) {
	w, h, x, y := computeNiriOverlayGeometry(1536, 864)
	if w != 1105 || h != 673 {
		t.Fatalf("unexpected dimensions %dx%d", w, h)
	}
	if x != (1536-w)/2 || y < 24 {
		t.Fatalf("unexpected centered coords (%d, %d)", x, y)
	}

	// Fallback when output size unavailable
	fw, fh, fx, fy := computeNiriOverlayGeometry(0, 0)
	if fw <= 0 || fh <= 0 || fx <= 0 || fy <= 0 {
		t.Fatalf("invalid fallback geometry: %dx%d @ (%d,%d)", fw, fh, fx, fy)
	}
}
