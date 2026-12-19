package comms

import "testing"

func TestClassifyOSDStyle(t *testing.T) {
	if got := classifyOSDStyle("Microphone Muted", "microphone-sensitivity-muted-symbolic").kind; got != "mic_muted" {
		t.Fatalf("got %q, want mic_muted", got)
	}
	if got := classifyOSDStyle("Microphone Live", "audio-input-microphone-symbolic").kind; got != "mic_live" {
		t.Fatalf("got %q, want mic_live", got)
	}
	if got := classifyOSDStyle("Discord Presence Paused", "media-playback-pause-symbolic").kind; got != "paused" {
		t.Fatalf("got %q, want paused", got)
	}
	if got := classifyOSDStyle("Discord Presence Resumed", "media-playback-start-symbolic").kind; got != "resumed" {
		t.Fatalf("got %q, want resumed", got)
	}
}

func TestParseRegistryGlobal(t *testing.T) {
	var payload []byte
	payload = append(payload, wlUint32(42)...)
	payload = append(payload, wlString("zwlr_layer_shell_v1")...)
	payload = append(payload, wlUint32(4)...)

	name, iface, ver, ok := parseRegistryGlobal(payload)
	if !ok || name != 42 || iface != "zwlr_layer_shell_v1" || ver != 4 {
		t.Fatalf("got (%d, %q, %d, %v)", name, iface, ver, ok)
	}

	// Reject truncated or oversized string length payloads without overflowing
	bad := append(wlUint32(1), wlUint32(0xffffffff)...)
	bad = append(bad, wlUint32(1)...)
	if _, _, _, ok := parseRegistryGlobal(bad); ok {
		t.Fatal("expected parseRegistryGlobal to reject oversized strLen")
	}
}

func TestRenderOSDPill(t *testing.T) {
	w, h := measureOSDPill("Microphone Muted")
	if w < 220 || h != osdHeight {
		t.Fatalf("unexpected pill dimensions: %dx%d", w, h)
	}
	buf := make([]byte, w*h*4)
	renderOSDPill(buf, w, h, "Microphone Muted", classifyOSDStyle("Microphone Muted", "muted"))

	nonZero := 0
	for i := 3; i < len(buf); i += 4 {
		if buf[i] > 0 {
			nonZero++
		}
	}
	if nonZero == 0 {
		t.Fatal("expected rendered pill to have visible non-transparent pixels")
	}
}

func TestIsRenderableASCII(t *testing.T) {
	if !isRenderableASCII("Microphone Muted") {
		t.Fatal("expected ASCII label to be renderable")
	}
	if isRenderableASCII("Микрофон выключен") {
		t.Fatal("expected non-ASCII label to fall back to notification daemon")
	}
}
