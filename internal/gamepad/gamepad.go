package gamepad

import (
	"encoding/binary"
	"fmt"
	"log"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const (
	evKey uint16 = 0x01

	// Standard Linux evdev keyboard/consumer codes emitted by Bluetooth HID controllers
	// (e.g., Xbox One/Series over hid-generic/hid-microsoft without xpadneo).
	keyA        uint16 = 0x1e // KEY_A (used to exclude full keyboards when matching sibling consumer nodes)
	keyBack     uint16 = 0x9e // KEY_BACK (158) — Bluetooth View / Back
	keyRecord   uint16 = 0xa7 // KEY_RECORD (167) — Xbox Series X|S Share button
	keyHomepage uint16 = 0xac // KEY_HOMEPAGE (172) — Bluetooth Guide / Xbox / Home

	// Standard Linux evdev gamepad button codes (input-event-codes.h).
	btnSouth         uint16 = 0x130 // BTN_GAMEPAD / BTN_SOUTH (A / Cross)
	btnEast          uint16 = 0x131 // B / Circle
	btnNorth         uint16 = 0x133 // X / Square (Linux input-event-codes: BTN_X=0x133, BTN_Y=0x134)
	btnWest          uint16 = 0x134 // Y / Triangle
	btnTL            uint16 = 0x136 // Left Bumper / L1
	btnTR            uint16 = 0x137 // Right Bumper / R1
	btnTL2           uint16 = 0x138 // Left Trigger / L2 (digital)
	btnTR2           uint16 = 0x139 // Right Trigger / R2 (digital)
	btnSelect        uint16 = 0x13a // Back / View / Share
	btnStart         uint16 = 0x13b // Start / Menu / Options
	btnMode          uint16 = 0x13c // Guide / Xbox / PS / Home
	btnThumbL        uint16 = 0x13d // L3 / Left Stick Click
	btnThumbR        uint16 = 0x13e // R3 / Right Stick Click
	btnDPadUp        uint16 = 0x220 // BTN_DPAD_UP
	btnDPadDown      uint16 = 0x221 // BTN_DPAD_DOWN
	btnDPadLeft      uint16 = 0x222 // BTN_DPAD_LEFT
	btnDPadRight     uint16 = 0x223 // BTN_DPAD_RIGHT
	btnTriggerHappy1 uint16 = 0x2c0 // BTN_TRIGGER_HAPPY1 (Back Paddle 1)
	btnTriggerHappy2 uint16 = 0x2c1 // BTN_TRIGGER_HAPPY2 (Back Paddle 2)
	btnTriggerHappy3 uint16 = 0x2c2 // BTN_TRIGGER_HAPPY3 (Back Paddle 3)
	btnTriggerHappy4 uint16 = 0x2c3 // BTN_TRIGGER_HAPPY4 (Back Paddle 4)

	maxEvdevKeyCode uint16 = 0x2ff // KEY_MAX in Linux input-event-codes.h

	chordCooldown = 350 * time.Millisecond
)

// Action represents a high-level shortcut triggered by a controller chord or single button.
type Action string

const (
	ActionNone          Action = ""
	ActionToggleComms   Action = "comms"
	ActionToggleMicMute Action = "mic_mute"
	ActionTogglePause   Action = "toggle_pause"
)

// Bindings maps logical button names (or raw evdev codes like "code:172" / "0xac")
// to the modifier and each shortcut action. Use "none" to disable an individual action,
// or set Modifier to "none" for single-button (no-modifier) triggers.
type Bindings struct {
	Modifier    string
	QuickComms  string
	MicMute     string
	TogglePause string
}

// DefaultBindings returns the default Guide + LB / RB / Back bindings.
func DefaultBindings() Bindings {
	return Bindings{
		Modifier:    "guide",
		QuickComms:  "lb",
		MicMute:     "rb",
		TogglePause: "select",
	}
}

// DeviceInfo describes a discovered Linux evdev gamepad (or sibling HID consumer node).
type DeviceInfo struct {
	Path      string
	Name      string
	Bus       string // "usb", "bluetooth", "virtual", "other"
	GroupKey  string // shared physical controller identity (e.g. Bluetooth MAC) or Path
	IsSibling bool   // true for a companion Consumer Control node sharing GroupKey with a gamepad
	Readable  bool
	Err       string
}

// resolvedBindings holds compiled evdev key code sets for fast event matching.
type resolvedBindings struct {
	modifier    []uint16
	quickComms  []uint16
	micMute     []uint16
	togglePause []uint16
}

func parseRawCode(s string) (uint16, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.HasPrefix(s, "code:"):
		s = strings.TrimPrefix(s, "code:")
	case strings.HasPrefix(s, "ev:"):
		s = strings.TrimPrefix(s, "ev:")
	case strings.HasPrefix(s, "0x"):
		// allow bare hex like "0xac"
	default:
		return 0, false
	}
	v, err := strconv.ParseUint(s, 0, 16)
	if err != nil || v == 0 || uint16(v) > maxEvdevKeyCode {
		return 0, false
	}
	return uint16(v), true
}

// NormalizeButtonName converts a button name, alias, or raw evdev code to its canonical ID
// ("guide", "lb", "share", "code:172", "none", etc.).
func NormalizeButtonName(name string) string {
	raw := strings.ToLower(strings.TrimSpace(name))
	switch raw {
	case "guide", "home", "mode", "xbox", "ps", "homepage":
		return "guide"
	case "lb", "l1", "tl":
		return "lb"
	case "rb", "r1", "tr":
		return "rb"
	case "lt", "l2", "tl2":
		return "lt"
	case "rt", "r2", "tr2":
		return "rt"
	case "select", "back", "view", "minus":
		return "select"
	case "start", "menu", "options", "plus":
		return "start"
	case "share", "capture", "record":
		return "share"
	case "a", "south", "cross":
		return "a"
	case "b", "east", "circle":
		return "b"
	case "x", "square":
		return "x"
	case "y", "triangle":
		return "y"
	case "l3", "ls", "thumbl":
		return "l3"
	case "r3", "rs", "thumbr":
		return "r3"
	case "dpad_up", "up":
		return "dpad_up"
	case "dpad_down", "down":
		return "dpad_down"
	case "dpad_left", "left":
		return "dpad_left"
	case "dpad_right", "right":
		return "dpad_right"
	case "paddle1", "p1", "l4":
		return "paddle1"
	case "paddle2", "p2", "r4":
		return "paddle2"
	case "paddle3", "p3", "l5":
		return "paddle3"
	case "paddle4", "p4", "r5":
		return "paddle4"
	case "none", "disabled", "off":
		return "none"
	default:
		if code, ok := parseRawCode(raw); ok {
			return fmt.Sprintf("code:%d", code)
		}
		return ""
	}
}

// ButtonDisplayLabel returns a concise human-readable label for a canonical button name or raw code.
func ButtonDisplayLabel(name string) string {
	norm := NormalizeButtonName(name)
	switch norm {
	case "guide":
		return "Guide / Home"
	case "lb":
		return "LB / L1"
	case "rb":
		return "RB / R1"
	case "lt":
		return "LT / L2"
	case "rt":
		return "RT / R2"
	case "select":
		return "Back / Select"
	case "start":
		return "Start / Menu"
	case "share":
		return "Share / Capture"
	case "a":
		return "A / Cross"
	case "b":
		return "B / Circle"
	case "x":
		return "X / Square"
	case "y":
		return "Y / Triangle"
	case "l3":
		return "L3"
	case "r3":
		return "R3"
	case "dpad_up":
		return "D-Pad Up"
	case "dpad_down":
		return "D-Pad Down"
	case "dpad_left":
		return "D-Pad Left"
	case "dpad_right":
		return "D-Pad Right"
	case "paddle1":
		return "Paddle 1 (L4)"
	case "paddle2":
		return "Paddle 2 (R4)"
	case "paddle3":
		return "Paddle 3 (L5)"
	case "paddle4":
		return "Paddle 4 (R5)"
	case "none":
		return "Disabled"
	default:
		if code, ok := parseRawCode(norm); ok {
			return fmt.Sprintf("Code %d (0x%x)", code, code)
		}
		return "Guide / Home"
	}
}

// ButtonCodes translates a canonical button name, alias, or raw evdev code ("code:172", "0xac")
// to all matching Linux evdev KEY_*/BTN_* codes. Logical buttons like "guide" and "select"
// return both standard xpad codes and Bluetooth HID fallback codes.
func ButtonCodes(name string) []uint16 {
	norm := NormalizeButtonName(name)
	switch norm {
	case "guide":
		return []uint16{btnMode, keyHomepage}
	case "lb":
		return []uint16{btnTL}
	case "rb":
		return []uint16{btnTR}
	case "lt":
		return []uint16{btnTL2}
	case "rt":
		return []uint16{btnTR2}
	case "select":
		return []uint16{btnSelect, keyBack}
	case "start":
		return []uint16{btnStart}
	case "share":
		return []uint16{keyRecord}
	case "a":
		return []uint16{btnSouth}
	case "b":
		return []uint16{btnEast}
	case "x":
		return []uint16{btnNorth}
	case "y":
		return []uint16{btnWest}
	case "l3":
		return []uint16{btnThumbL}
	case "r3":
		return []uint16{btnThumbR}
	case "dpad_up":
		return []uint16{btnDPadUp}
	case "dpad_down":
		return []uint16{btnDPadDown}
	case "dpad_left":
		return []uint16{btnDPadLeft}
	case "dpad_right":
		return []uint16{btnDPadRight}
	case "paddle1":
		return []uint16{btnTriggerHappy1}
	case "paddle2":
		return []uint16{btnTriggerHappy2}
	case "paddle3":
		return []uint16{btnTriggerHappy3}
	case "paddle4":
		return []uint16{btnTriggerHappy4}
	default:
		if code, ok := parseRawCode(norm); ok {
			return []uint16{code}
		}
		return nil
	}
}

// ButtonCode translates a canonical button name (or alias / raw code) to its primary Linux evdev code.
// Returns (0, false) for "none" or unrecognized names.
func ButtonCode(name string) (uint16, bool) {
	codes := ButtonCodes(name)
	if len(codes) == 0 {
		return 0, false
	}
	return codes[0], true
}

// CodeName returns the canonical button name (e.g. "guide", "lb") for a known evdev code,
// or "code:<dec>" for any other key/button code.
func CodeName(code uint16) string {
	switch code {
	case btnMode, keyHomepage:
		return "guide"
	case btnTL:
		return "lb"
	case btnTR:
		return "rb"
	case btnTL2:
		return "lt"
	case btnTR2:
		return "rt"
	case btnSelect, keyBack:
		return "select"
	case btnStart:
		return "start"
	case keyRecord:
		return "share"
	case btnSouth:
		return "a"
	case btnEast:
		return "b"
	case btnNorth:
		return "x"
	case btnWest:
		return "y"
	case btnThumbL:
		return "l3"
	case btnThumbR:
		return "r3"
	case btnDPadUp:
		return "dpad_up"
	case btnDPadDown:
		return "dpad_down"
	case btnDPadLeft:
		return "dpad_left"
	case btnDPadRight:
		return "dpad_right"
	case btnTriggerHappy1:
		return "paddle1"
	case btnTriggerHappy2:
		return "paddle2"
	case btnTriggerHappy3:
		return "paddle3"
	case btnTriggerHappy4:
		return "paddle4"
	default:
		return fmt.Sprintf("code:%d", code)
	}
}

func overlapsCodes(a, b []uint16) bool {
	for _, c := range a {
		if slices.Contains(b, c) {
			return true
		}
	}
	return false
}

func resolveBindings(b Bindings) resolvedBindings {
	def := DefaultBindings()
	modName := NormalizeButtonName(b.Modifier)
	if modName == "" {
		modName = def.Modifier
	}
	commsName := NormalizeButtonName(b.QuickComms)
	if commsName == "" {
		commsName = def.QuickComms
	}
	muteName := NormalizeButtonName(b.MicMute)
	if muteName == "" {
		muteName = def.MicMute
	}
	pauseName := NormalizeButtonName(b.TogglePause)
	if pauseName == "" {
		pauseName = def.TogglePause
	}

	var modCodes []uint16
	if modName != "none" {
		modCodes = ButtonCodes(modName)
	}
	commsCodes := ButtonCodes(commsName)
	muteCodes := ButtonCodes(muteName)
	pauseCodes := ButtonCodes(pauseName)

	// Disallow binding an action to the same key as the modifier itself.
	if len(modCodes) > 0 {
		if overlapsCodes(commsCodes, modCodes) {
			commsCodes = nil
		}
		if overlapsCodes(muteCodes, modCodes) {
			muteCodes = nil
		}
		if overlapsCodes(pauseCodes, modCodes) {
			pauseCodes = nil
		}
	}

	return resolvedBindings{
		modifier:    modCodes,
		quickComms:  commsCodes,
		micMute:     muteCodes,
		togglePause: pauseCodes,
	}
}

// ChordDetector translates raw Linux evdev key events into debounced gamepad shortcut actions.
type ChordDetector struct {
	mu       sync.Mutex
	bindings resolvedBindings
	modHeld  bool
	lastFire map[Action]time.Time
	nowFunc  func() time.Time
}

// NewChordDetector creates a new chord state machine using default bindings.
func NewChordDetector() *ChordDetector {
	return NewChordDetectorWithBindings(DefaultBindings())
}

// NewChordDetectorWithBindings creates a new chord state machine with custom bindings.
func NewChordDetectorWithBindings(b Bindings) *ChordDetector {
	return &ChordDetector{
		bindings: resolveBindings(b),
		lastFire: make(map[Action]time.Time),
		nowFunc:  time.Now,
	}
}

// SetBindings updates the chord bindings live on an existing detector.
func (d *ChordDetector) SetBindings(b Bindings) {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := resolveBindings(b)
	if !slices.Equal(next.modifier, d.bindings.modifier) {
		d.modHeld = false
	}
	d.bindings = next
}

// Feed processes a single evdev event and returns any triggered shortcut action.
func (d *ChordDetector) Feed(evType, code uint16, value int32) Action {
	if evType != evKey {
		return ActionNone
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.bindings.modifier) > 0 {
		if slices.Contains(d.bindings.modifier, code) {
			d.modHeld = value != 0
			return ActionNone
		}
		// Only fire on initial key-down while modifier is held (ignore release 0 and repeat 2)
		if !d.modHeld || value != 1 {
			return ActionNone
		}
	} else {
		// Single-button mode (modifier == "none"): fire on initial key-down
		if value != 1 {
			return ActionNone
		}
	}

	var act Action
	switch {
	case slices.Contains(d.bindings.quickComms, code):
		act = ActionToggleComms
	case slices.Contains(d.bindings.micMute, code):
		act = ActionToggleMicMute
	case slices.Contains(d.bindings.togglePause, code):
		act = ActionTogglePause
	default:
		return ActionNone
	}

	now := d.nowFunc()
	if prev, ok := d.lastFire[act]; ok && now.Sub(prev) < chordCooldown {
		return ActionNone
	}
	d.lastFire[act] = now
	return act
}

// hasKeyBit checks whether a Linux sysfs capabilities/key bitmask string includes bitIndex.
// Sysfs formats bitmasks as space-separated hex words (most-significant word first),
// where each word is bits.UintSize bits wide (64 on 64-bit kernels, 32 on 32-bit kernels).
func hasKeyBit(maskStr string, bitIndex int, wordBits int) bool {
	if bitIndex < 0 || wordBits <= 0 {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(maskStr))
	if len(fields) == 0 {
		return false
	}

	wordFromLSB := bitIndex / wordBits
	bitInWord := bitIndex % wordBits
	if wordFromLSB >= len(fields) {
		return false
	}

	wordIdx := len(fields) - 1 - wordFromLSB
	val, err := strconv.ParseUint(fields[wordIdx], 16, 64)
	if err != nil {
		return false
	}
	return (val & (uint64(1) << uint(bitInWord))) != 0
}

func busTypeLabel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "0003", "3":
		return "usb"
	case "0005", "5":
		return "bluetooth"
	case "0006", "6":
		return "virtual"
	default:
		return "other"
	}
}

func readSysfsTrim(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// DiscoverGamepadInfos returns metadata and readability for all detected Linux gamepads
// (and any companion HID Consumer Control event nodes sharing the same Bluetooth MAC/uniq).
func DiscoverGamepadInfos() []DeviceInfo {
	return discoverGamepadInfosInSysfs("/sys/class/input", "/dev/input", checkReadable)
}

func checkReadable(devPath string) (bool, string) {
	if err := unix.Access(devPath, unix.R_OK); err != nil {
		return false, err.Error()
	}
	return true, ""
}

// DiscoverGamepads returns /dev/input/event* device paths that advertise gamepad buttons.
func DiscoverGamepads() []string {
	infos := DiscoverGamepadInfos()
	paths := make([]string, 0, len(infos))
	for _, info := range infos {
		if !info.IsSibling {
			paths = append(paths, info.Path)
		}
	}
	return paths
}

func discoverGamepadsInSysfs(sysInputDir, devInputDir string) []string {
	infos := discoverGamepadInfosInSysfs(sysInputDir, devInputDir, nil)
	paths := make([]string, 0, len(infos))
	for _, info := range infos {
		if !info.IsSibling {
			paths = append(paths, info.Path)
		}
	}
	return paths
}

type rawSysfsNode struct {
	path string
	name string
	bus  string
	uniq string
	mask string
}

func discoverGamepadInfosInSysfs(sysInputDir, devInputDir string, accessFn func(string) (bool, string)) []DeviceInfo {
	entries, err := os.ReadDir(sysInputDir)
	if err != nil {
		return nil
	}

	var nodes []rawSysfsNode
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "event") {
			continue
		}
		devDir := filepath.Join(sysInputDir, name, "device")
		mask := readSysfsTrim(filepath.Join(devDir, "capabilities", "key"))
		if mask == "" {
			continue
		}
		nodes = append(nodes, rawSysfsNode{
			path: filepath.Join(devInputDir, name),
			name: readSysfsTrim(filepath.Join(devDir, "name")),
			bus:  busTypeLabel(readSysfsTrim(filepath.Join(devDir, "id", "bustype"))),
			uniq: strings.ToLower(readSysfsTrim(filepath.Join(devDir, "uniq"))),
			mask: mask,
		})
	}

	var devices []DeviceInfo
	gamepadUniqs := make(map[string]bool)
	included := make(map[string]bool)

	// Pass 1: primary gamepad nodes (wired xpad, Bluetooth HID, DualSense, Switch Pro, uinput).
	for _, n := range nodes {
		isGamepad := hasKeyBit(n.mask, int(btnSouth), bits.UintSize) &&
			hasKeyBit(n.mask, int(btnTL), bits.UintSize) &&
			hasKeyBit(n.mask, int(btnTR), bits.UintSize) &&
			(hasKeyBit(n.mask, int(btnMode), bits.UintSize) ||
				hasKeyBit(n.mask, int(btnSelect), bits.UintSize) ||
				hasKeyBit(n.mask, int(btnStart), bits.UintSize) ||
				hasKeyBit(n.mask, int(keyHomepage), bits.UintSize) ||
				hasKeyBit(n.mask, int(keyBack), bits.UintSize))
		if !isGamepad {
			continue
		}

		groupKey := n.path
		if n.uniq != "" {
			groupKey = n.uniq
			gamepadUniqs[n.uniq] = true
		}

		readable := true
		errStr := ""
		if accessFn != nil {
			readable, errStr = accessFn(n.path)
		}

		devices = append(devices, DeviceInfo{
			Path:     n.path,
			Name:     n.name,
			Bus:      n.bus,
			GroupKey: groupKey,
			Readable: readable,
			Err:      errStr,
		})
		included[n.path] = true
	}

	// Pass 2: sibling Consumer Control nodes sharing a Bluetooth/HID uniq with a discovered gamepad.
	// Some Bluetooth controllers report Guide (KEY_HOMEPAGE), Back (KEY_BACK), or Share (KEY_RECORD)
	// on a separate evdev node from the main gamepad axes/buttons.
	for _, n := range nodes {
		if included[n.path] || n.uniq == "" || !gamepadUniqs[n.uniq] {
			continue
		}
		// Exclude full keyboards (KEY_A) while allowing Consumer Control companion nodes.
		if hasKeyBit(n.mask, int(keyA), bits.UintSize) {
			continue
		}
		hasConsumerBtn := hasKeyBit(n.mask, int(keyHomepage), bits.UintSize) ||
			hasKeyBit(n.mask, int(keyBack), bits.UintSize) ||
			hasKeyBit(n.mask, int(keyRecord), bits.UintSize) ||
			hasKeyBit(n.mask, int(btnMode), bits.UintSize)
		if !hasConsumerBtn {
			continue
		}

		readable := true
		errStr := ""
		if accessFn != nil {
			readable, errStr = accessFn(n.path)
		}

		devices = append(devices, DeviceInfo{
			Path:      n.path,
			Name:      n.name,
			Bus:       n.bus,
			GroupKey:  n.uniq,
			IsSibling: true,
			Readable:  readable,
			Err:       errStr,
		})
		included[n.path] = true
	}

	sort.Slice(devices, func(i, j int) bool {
		return devices[i].Path < devices[j].Path
	})
	return devices
}

// inputEventSize returns the size in bytes of Linux struct input_event on this architecture.
func inputEventSize() int {
	if bits.UintSize == 64 {
		return 24 // 16-byte timeval + 2 (type) + 2 (code) + 4 (value)
	}
	return 16 // 8-byte timeval + 2 (type) + 2 (code) + 4 (value)
}

func decodeInputEvent(buf []byte) (evType, code uint16, value int32, ok bool) {
	sz := inputEventSize()
	if len(buf) < sz {
		return 0, 0, 0, false
	}
	off := sz - 8
	evType = binary.LittleEndian.Uint16(buf[off : off+2])
	code = binary.LittleEndian.Uint16(buf[off+2 : off+4])
	value = int32(binary.LittleEndian.Uint32(buf[off+4 : off+8]))
	return evType, code, value, true
}

type activeDevice struct {
	info     DeviceInfo
	stop     chan struct{}
	detector *ChordDetector
}

// Listener monitors connected Linux gamepads for shortcut chords.
type Listener struct {
	enabled atomic.Bool
	handler func(Action)

	mu            sync.Mutex
	bindings      Bindings
	active        map[string]*activeDevice
	groupDetector map[string]*ChordDetector
	openErrLogged map[string]bool
}

// New creates a new Gamepad chord listener with custom bindings.
func New(enabled bool, bindings Bindings, handler func(Action)) *Listener {
	l := &Listener{
		handler:       handler,
		bindings:      bindings,
		active:        make(map[string]*activeDevice),
		groupDetector: make(map[string]*ChordDetector),
		openErrLogged: make(map[string]bool),
	}
	l.enabled.Store(enabled)
	return l
}

// SetBindings updates button bindings live across all currently attached controllers.
func (l *Listener) SetBindings(b Bindings) {
	l.mu.Lock()
	l.bindings = b
	seen := make(map[*ChordDetector]bool)
	for _, dev := range l.active {
		if !seen[dev.detector] {
			dev.detector.SetBindings(b)
			seen[dev.detector] = true
		}
	}
	l.mu.Unlock()
	log.Printf("Gamepad bindings updated (Modifier=%s, Comms=%s, MicMute=%s, Pause=%s)",
		ButtonDisplayLabel(b.Modifier),
		ButtonDisplayLabel(b.QuickComms),
		ButtonDisplayLabel(b.MicMute),
		ButtonDisplayLabel(b.TogglePause),
	)
}

// SetEnabled enables or disables gamepad chord listening live.
func (l *Listener) SetEnabled(enabled bool) {
	prev := l.enabled.Swap(enabled)
	if prev == enabled {
		return
	}
	if !enabled {
		l.stopAllDevices()
		log.Println("Gamepad shortcuts disabled")
	} else {
		log.Println("Gamepad shortcuts enabled")
	}
}

// Run watches for connected gamepads until stop is closed.
func (l *Listener) Run(stop <-chan struct{}) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	defer l.stopAllDevices()

	if l.enabled.Load() {
		l.scanAndAttach(stop)
	}

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if l.enabled.Load() {
				l.scanAndAttach(stop)
			}
		}
	}
}

func (l *Listener) stopAllDevices() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for path, dev := range l.active {
		close(dev.stop)
		delete(l.active, path)
	}
	clear(l.groupDetector)
}

func (l *Listener) scanAndAttach(globalStop <-chan struct{}) {
	devices := DiscoverGamepadInfos()
	present := make(map[string]bool, len(devices))
	for _, info := range devices {
		present[info.Path] = true
	}

	l.mu.Lock()
	for path := range l.openErrLogged {
		if !present[path] {
			delete(l.openErrLogged, path)
		}
	}
	l.mu.Unlock()

	for _, info := range devices {
		l.mu.Lock()
		if _, exists := l.active[info.Path]; exists {
			l.mu.Unlock()
			continue
		}
		det := l.groupDetector[info.GroupKey]
		if det == nil {
			det = NewChordDetectorWithBindings(l.bindings)
			l.groupDetector[info.GroupKey] = det
		}
		dev := &activeDevice{
			info:     info,
			stop:     make(chan struct{}),
			detector: det,
		}
		l.active[info.Path] = dev
		l.mu.Unlock()

		go l.watchDevice(info, dev, globalStop)
	}
}

func (l *Listener) cleanupGroupDetectorLocked(groupKey string) {
	for _, dev := range l.active {
		if dev.info.GroupKey == groupKey {
			return
		}
	}
	delete(l.groupDetector, groupKey)
}

func (l *Listener) watchDevice(info DeviceInfo, dev *activeDevice, globalStop <-chan struct{}) {
	defer func() {
		l.mu.Lock()
		if cur, ok := l.active[info.Path]; ok && cur == dev {
			delete(l.active, info.Path)
			l.cleanupGroupDetectorLocked(info.GroupKey)
		}
		l.mu.Unlock()
	}()

	fd, err := unix.Open(info.Path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		l.mu.Lock()
		if !l.openErrLogged[info.Path] {
			l.openErrLogged[info.Path] = true
			log.Printf("Warning: cannot open gamepad %s (%s, bus=%s): %v — check input group or udev permissions", info.Path, info.Name, info.Bus, err)
		}
		l.mu.Unlock()
		return
	}
	defer func() { _ = unix.Close(fd) }()

	l.mu.Lock()
	delete(l.openErrLogged, info.Path)
	l.mu.Unlock()

	role := "gamepad"
	if info.IsSibling {
		role = "gamepad companion"
	}
	log.Printf("Gamepad connected for shortcuts (%s): %s (%s, bus=%s)", role, info.Path, info.Name, info.Bus)

	evSize := inputEventSize()
	buf := make([]byte, evSize*16)
	pollFds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}

	for {
		select {
		case <-dev.stop:
			return
		case <-globalStop:
			return
		default:
		}

		n, err := unix.Poll(pollFds, 250)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return
		}
		if n <= 0 {
			continue
		}
		if pollFds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			log.Printf("Gamepad disconnected: %s (%s)", info.Path, info.Name)
			return
		}
		if pollFds[0].Revents&unix.POLLIN == 0 {
			continue
		}

		readN, err := unix.Read(fd, buf)
		if err != nil {
			if err == unix.EAGAIN || err == unix.EINTR {
				continue
			}
			return
		}

		for offset := 0; offset+evSize <= readN; offset += evSize {
			evType, code, val, ok := decodeInputEvent(buf[offset : offset+evSize])
			if !ok {
				continue
			}
			if act := dev.detector.Feed(evType, code, val); act != ActionNone && l.enabled.Load() && l.handler != nil {
				go l.handler(act)
			}
		}
	}
}

// ListenRawEvents opens all readable discovered gamepad nodes and streams key press/release
// events to onEvent until stop is closed. Useful for CLI diagnostics and custom code discovery.
func ListenRawEvents(stop <-chan struct{}, onEvent func(info DeviceInfo, code uint16, name string, value int32)) (opened []DeviceInfo, denied []DeviceInfo) {
	infos := DiscoverGamepadInfos()
	var wg sync.WaitGroup

	for _, info := range infos {
		fd, err := unix.Open(info.Path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err != nil {
			info.Readable = false
			info.Err = err.Error()
			denied = append(denied, info)
			continue
		}
		info.Readable = true
		opened = append(opened, info)

		wg.Add(1)
		go func(devInfo DeviceInfo, devFD int) {
			defer wg.Done()
			defer func() { _ = unix.Close(devFD) }()

			evSize := inputEventSize()
			buf := make([]byte, evSize*16)
			pollFds := []unix.PollFd{{Fd: int32(devFD), Events: unix.POLLIN}}

			for {
				select {
				case <-stop:
					return
				default:
				}

				n, err := unix.Poll(pollFds, 200)
				if err != nil {
					if err == unix.EINTR {
						continue
					}
					return
				}
				if n <= 0 {
					continue
				}
				if pollFds[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
					return
				}
				if pollFds[0].Revents&unix.POLLIN == 0 {
					continue
				}

				readN, err := unix.Read(devFD, buf)
				if err != nil {
					if err == unix.EAGAIN || err == unix.EINTR {
						continue
					}
					return
				}

				for offset := 0; offset+evSize <= readN; offset += evSize {
					evType, code, val, ok := decodeInputEvent(buf[offset : offset+evSize])
					if !ok || evType != evKey {
						continue
					}
					if onEvent != nil {
						onEvent(devInfo, code, CodeName(code), val)
					}
				}
			}
		}(info, fd)
	}

	if len(opened) > 0 {
		<-stop
		wg.Wait()
	}
	return opened, denied
}
