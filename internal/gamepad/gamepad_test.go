package gamepad

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestChordDetector(t *testing.T) {
	now := time.Unix(1000, 0)
	d := NewChordDetector()
	d.nowFunc = func() time.Time { return now }

	// Pressing LB without Guide does nothing
	if act := d.Feed(evKey, btnTL, 1); act != ActionNone {
		t.Fatalf("expected ActionNone without Guide, got %v", act)
	}

	// Hold Guide + press LB -> Comms
	if act := d.Feed(evKey, btnMode, 1); act != ActionNone {
		t.Fatalf("expected ActionNone on Guide down, got %v", act)
	}
	if act := d.Feed(evKey, btnTL, 1); act != ActionToggleComms {
		t.Fatalf("expected ActionToggleComms, got %v", act)
	}

	// Key repeat (value 2) or release (0) does not re-trigger
	if act := d.Feed(evKey, btnTL, 2); act != ActionNone {
		t.Fatalf("expected ActionNone on repeat, got %v", act)
	}
	if act := d.Feed(evKey, btnTL, 0); act != ActionNone {
		t.Fatalf("expected ActionNone on release, got %v", act)
	}

	// Immediate re-press within cooldown is debounced
	now = now.Add(100 * time.Millisecond)
	if act := d.Feed(evKey, btnTL, 1); act != ActionNone {
		t.Fatalf("expected ActionNone during cooldown, got %v", act)
	}

	// Press RB while Guide still held -> Mic Mute
	if act := d.Feed(evKey, btnTR, 1); act != ActionToggleMicMute {
		t.Fatalf("expected ActionToggleMicMute, got %v", act)
	}

	// Press Back/Select while Guide still held -> Pause toggle
	if act := d.Feed(evKey, btnSelect, 1); act != ActionTogglePause {
		t.Fatalf("expected ActionTogglePause, got %v", act)
	}

	// After cooldown, Guide+LB fires again
	now = now.Add(500 * time.Millisecond)
	if act := d.Feed(evKey, btnTL, 1); act != ActionToggleComms {
		t.Fatalf("expected ActionToggleComms after cooldown, got %v", act)
	}

	// Release Guide -> LB stops firing
	d.Feed(evKey, btnMode, 0)
	now = now.Add(500 * time.Millisecond)
	if act := d.Feed(evKey, btnTL, 1); act != ActionNone {
		t.Fatalf("expected ActionNone after Guide release, got %v", act)
	}
}

func TestCustomBindingsAndLiveUpdate(t *testing.T) {
	now := time.Unix(2000, 0)
	d := NewChordDetectorWithBindings(Bindings{
		Modifier:    "select",
		QuickComms:  "x",
		MicMute:     "y",
		TogglePause: "none",
	})
	d.nowFunc = func() time.Time { return now }

	// Old Guide+LB must NOT trigger anymore
	d.Feed(evKey, btnMode, 1)
	if act := d.Feed(evKey, btnTL, 1); act != ActionNone {
		t.Fatalf("expected old Guide+LB to be ignored, got %v", act)
	}
	d.Feed(evKey, btnMode, 0)

	// New Select+X -> QuickComms, Select+Y -> MicMute
	d.Feed(evKey, btnSelect, 1)
	if act := d.Feed(evKey, btnNorth, 1); act != ActionToggleComms {
		t.Fatalf("expected Select+X -> ActionToggleComms, got %v", act)
	}
	if act := d.Feed(evKey, btnWest, 1); act != ActionToggleMicMute {
		t.Fatalf("expected Select+Y -> ActionToggleMicMute, got %v", act)
	}

	// Disabled TogglePause must not fire
	if act := d.Feed(evKey, btnStart, 1); act != ActionNone {
		t.Fatalf("expected ActionNone for unbound button, got %v", act)
	}

	// Live update resets held modifier and applies new mapping
	now = now.Add(500 * time.Millisecond)
	d.SetBindings(Bindings{
		Modifier:    "l3",
		QuickComms:  "r3",
		MicMute:     "l3", // Same as modifier -> auto-disabled
		TogglePause: "start",
	})
	d.Feed(evKey, btnThumbL, 1)
	if act := d.Feed(evKey, btnThumbR, 1); act != ActionToggleComms {
		t.Fatalf("expected L3+R3 -> ActionToggleComms, got %v", act)
	}
	if act := d.Feed(evKey, btnStart, 1); act != ActionTogglePause {
		t.Fatalf("expected L3+Start -> ActionTogglePause, got %v", act)
	}
}

func TestHasKeyBit(t *testing.T) {
	// Real Xbox controller capabilities/key bitmask on 64-bit Linux:
	// bits 304 (BTN_SOUTH), 310 (BTN_TL), 311 (BTN_TR), 314 (BTN_SELECT), 316 (BTN_MODE)
	// Word 4 (bits 256..319): bit 48 (304), 54 (310), 55 (311), 58 (314), 60 (316)
	word4 := (uint64(1) << 48) | (uint64(1) << 54) | (uint64(1) << 55) | (uint64(1) << 58) | (uint64(1) << 60)
	mask := fmt.Sprintf("%x 0 0 0 0", word4)
	if !hasKeyBit(mask, int(btnSouth), 64) {
		t.Fatal("expected btnSouth set")
	}
	if !hasKeyBit(mask, int(btnTL), 64) {
		t.Fatal("expected btnTL set")
	}
	if !hasKeyBit(mask, int(btnTR), 64) {
		t.Fatal("expected btnTR set")
	}
	if !hasKeyBit(mask, int(btnSelect), 64) {
		t.Fatal("expected btnSelect set")
	}
	if !hasKeyBit(mask, int(btnMode), 64) {
		t.Fatal("expected btnMode set")
	}
	if hasKeyBit("0 0 0 0", int(btnMode), 64) {
		t.Fatal("expected btnMode unset on zero mask")
	}
}

func TestDiscoverGamepadsInSysfs(t *testing.T) {
	tmp := t.TempDir()
	// Gamepad event3
	gpCap := filepath.Join(tmp, "event3", "device", "capabilities")
	if err := os.MkdirAll(gpCap, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gpCap, "key"), []byte("14c1000000000000 0 0 0 0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Keyboard event1 (no gamepad bits)
	kbCap := filepath.Join(tmp, "event1", "device", "capabilities")
	if err := os.MkdirAll(kbCap, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kbCap, "key"), []byte("120013 0 0\n"), 0644); err != nil {
		t.Fatal(err)
	}

	got := discoverGamepadsInSysfs(tmp, "/dev/input")
	if len(got) != 1 || got[0] != "/dev/input/event3" {
		t.Fatalf("got %v, want [/dev/input/event3]", got)
	}
}

func TestDecodeInputEvent(t *testing.T) {
	sz := inputEventSize()
	buf := make([]byte, sz)
	off := sz - 8
	binary.LittleEndian.PutUint16(buf[off:off+2], evKey)
	binary.LittleEndian.PutUint16(buf[off+2:off+4], btnTR)
	binary.LittleEndian.PutUint32(buf[off+4:off+8], 1)

	evType, code, val, ok := decodeInputEvent(buf)
	if !ok || evType != evKey || code != btnTR || val != 1 {
		t.Fatalf("got (%d, %d, %d, %v), want (%d, %d, 1, true)", evType, code, val, ok, evKey, btnTR)
	}
}

func TestBluetoothCodesAndCustomRawBindings(t *testing.T) {
	now := time.Unix(3000, 0)
	d := NewChordDetector()
	d.nowFunc = func() time.Time { return now }

	// Bluetooth Xbox controllers often emit KEY_HOMEPAGE (0xac) for Guide and KEY_BACK (0x9e) for View/Back.
	if act := d.Feed(evKey, keyHomepage, 1); act != ActionNone {
		t.Fatalf("expected ActionNone on Bluetooth Guide down, got %v", act)
	}
	if act := d.Feed(evKey, btnTL, 1); act != ActionToggleComms {
		t.Fatalf("expected ActionToggleComms for KEY_HOMEPAGE+LB, got %v", act)
	}
	if act := d.Feed(evKey, keyBack, 1); act != ActionTogglePause {
		t.Fatalf("expected ActionTogglePause for KEY_HOMEPAGE+KEY_BACK, got %v", act)
	}
	d.Feed(evKey, keyHomepage, 0)

	// Single-button mode (modifier == "none") with Share button and raw evdev hex/decimal codes.
	now = now.Add(500 * time.Millisecond)
	d.SetBindings(Bindings{
		Modifier:    "none",
		QuickComms:  "share",
		MicMute:     "0x2c0",
		TogglePause: "code:158",
	})
	if act := d.Feed(evKey, keyRecord, 1); act != ActionToggleComms {
		t.Fatalf("expected ActionToggleComms on single-press Share, got %v", act)
	}
	if act := d.Feed(evKey, btnTriggerHappy1, 1); act != ActionToggleMicMute {
		t.Fatalf("expected ActionToggleMicMute on single-press raw 0x2c0, got %v", act)
	}
	if act := d.Feed(evKey, keyBack, 1); act != ActionTogglePause {
		t.Fatalf("expected ActionTogglePause on single-press raw code:158, got %v", act)
	}

	// Verify normalization and display labels for raw codes.
	if got := NormalizeButtonName("0xac"); got != "code:172" {
		t.Fatalf("NormalizeButtonName(0xac) = %q, want code:172", got)
	}
	if got := ButtonDisplayLabel("code:172"); got != "Code 172 (0xac)" {
		t.Fatalf("ButtonDisplayLabel(code:172) = %q, want Code 172 (0xac)", got)
	}
	if got := CodeName(keyHomepage); got != "guide" {
		t.Fatalf("CodeName(keyHomepage) = %q, want guide", got)
	}
	if got := CodeName(0x2c5); got != "code:709" {
		t.Fatalf("CodeName(0x2c5) = %q, want code:709", got)
	}
}

func TestDiscoverBluetoothGamepadAndSiblingConsumerNode(t *testing.T) {
	tmp := t.TempDir()
	writeNode := func(ev, name, bus, uniq, keyMask string) {
		devDir := filepath.Join(tmp, ev, "device")
		if err := os.MkdirAll(filepath.Join(devDir, "capabilities"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(devDir, "id"), 0755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(devDir, "name"), []byte(name+"\n"), 0644)
		_ = os.WriteFile(filepath.Join(devDir, "id", "bustype"), []byte(bus+"\n"), 0644)
		_ = os.WriteFile(filepath.Join(devDir, "uniq"), []byte(uniq+"\n"), 0644)
		_ = os.WriteFile(filepath.Join(devDir, "capabilities", "key"), []byte(keyMask+"\n"), 0644)
	}

	// Bluetooth gamepad with BTN_SOUTH(304), BTN_TL(310), BTN_TR(311), BTN_START(315) — no BTN_MODE!
	// Word 4 (bits 256..319): bits 48, 54, 55, 59
	gpWord4 := (uint64(1) << 48) | (uint64(1) << 54) | (uint64(1) << 55) | (uint64(1) << 59)
	writeNode("event5", "Xbox Wireless Controller", "0005", "c8:3f:26:aa:bb:cc", fmt.Sprintf("%x 0 0 0 0", gpWord4))

	// Sibling Consumer Control node with same Bluetooth MAC advertising KEY_HOMEPAGE(172) and KEY_RECORD(167).
	// Word 2 (bits 128..191): bit 44 (172) and bit 39 (167)
	ccWord2 := (uint64(1) << 44) | (uint64(1) << 39)
	writeNode("event6", "Xbox Wireless Controller Consumer Control", "0005", "c8:3f:26:aa:bb:cc", fmt.Sprintf("%x 0 0", ccWord2))

	// Unrelated keyboard with KEY_A(30) + KEY_HOMEPAGE(172) must NOT be matched even if uniq matched.
	kbWord0 := uint64(1) << 30
	writeNode("event7", "Fake Keyboard", "0005", "c8:3f:26:aa:bb:cc", fmt.Sprintf("%x 0 %x", ccWord2, kbWord0))

	infos := discoverGamepadInfosInSysfs(tmp, "/dev/input", func(p string) (bool, string) {
		if p == "/dev/input/event6" {
			return false, "permission denied"
		}
		return true, ""
	})
	if len(infos) != 2 {
		t.Fatalf("got %d devices (%+v), want 2", len(infos), infos)
	}
	if infos[0].Path != "/dev/input/event5" || infos[0].Bus != "bluetooth" || infos[0].IsSibling || !infos[0].Readable {
		t.Fatalf("unexpected primary device: %+v", infos[0])
	}
	if infos[1].Path != "/dev/input/event6" || infos[1].Bus != "bluetooth" || !infos[1].IsSibling || infos[1].Readable {
		t.Fatalf("unexpected sibling device: %+v", infos[1])
	}
	if infos[0].GroupKey != infos[1].GroupKey || infos[0].GroupKey != "c8:3f:26:aa:bb:cc" {
		t.Fatalf("expected shared GroupKey, got %q and %q", infos[0].GroupKey, infos[1].GroupKey)
	}
}
