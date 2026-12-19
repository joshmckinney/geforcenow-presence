package gamepad

import (
	"encoding/binary"
	"log"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const (
	evKey     uint16 = 0x01
	btnSouth  uint16 = 0x130 // BTN_GAMEPAD / BTN_SOUTH (A / Cross)
	btnEast   uint16 = 0x131 // B / Circle
	btnNorth  uint16 = 0x133 // X / Square (Linux input-event-codes: BTN_X=0x133, BTN_Y=0x134)
	btnWest   uint16 = 0x134 // Y / Triangle
	btnTL     uint16 = 0x136 // Left Bumper / L1
	btnTR     uint16 = 0x137 // Right Bumper / R1
	btnSelect uint16 = 0x13a // Back / View / Share
	btnStart  uint16 = 0x13b // Start / Menu / Options
	btnMode   uint16 = 0x13c // Guide / Xbox / PS / Home
	btnThumbL uint16 = 0x13d // L3 / Left Stick Click
	btnThumbR uint16 = 0x13e // R3 / Right Stick Click

	chordCooldown = 350 * time.Millisecond
)

// Action represents a high-level shortcut triggered by a controller chord.
type Action string

const (
	ActionNone          Action = ""
	ActionToggleComms   Action = "comms"
	ActionToggleMicMute Action = "mic_mute"
	ActionTogglePause   Action = "toggle_pause"
)

// Bindings maps logical button names to the modifier and each chord action.
// Use "none" to disable an individual action.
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

// resolvedBindings holds compiled evdev key codes for fast event matching.
type resolvedBindings struct {
	modifier    uint16
	quickComms  uint16
	micMute     uint16
	togglePause uint16
}

// NormalizeButtonName converts a button name or alias to its canonical ID ("guide", "lb", etc.).
func NormalizeButtonName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "guide", "home", "mode", "xbox", "ps":
		return "guide"
	case "lb", "l1", "tl":
		return "lb"
	case "rb", "r1", "tr":
		return "rb"
	case "select", "back", "view", "share", "minus":
		return "select"
	case "start", "menu", "options", "plus":
		return "start"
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
	case "none", "disabled", "off":
		return "none"
	default:
		return ""
	}
}

// ButtonDisplayLabel returns a concise human-readable label for a canonical button name.
func ButtonDisplayLabel(name string) string {
	switch NormalizeButtonName(name) {
	case "guide":
		return "Guide / Home"
	case "lb":
		return "LB / L1"
	case "rb":
		return "RB / R1"
	case "select":
		return "Back / Select"
	case "start":
		return "Start / Menu"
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
	case "none":
		return "Disabled"
	default:
		return "Guide / Home"
	}
}

// ButtonCode translates a canonical button name (or alias) to its Linux evdev BTN_* code.
// Returns (0, false) for "none" or unrecognized names.
func ButtonCode(name string) (uint16, bool) {
	switch NormalizeButtonName(name) {
	case "guide":
		return btnMode, true
	case "lb":
		return btnTL, true
	case "rb":
		return btnTR, true
	case "select":
		return btnSelect, true
	case "start":
		return btnStart, true
	case "a":
		return btnSouth, true
	case "b":
		return btnEast, true
	case "x":
		return btnNorth, true
	case "y":
		return btnWest, true
	case "l3":
		return btnThumbL, true
	case "r3":
		return btnThumbR, true
	default:
		return 0, false
	}
}

func resolveBindings(b Bindings) resolvedBindings {
	def := DefaultBindings()
	modName := NormalizeButtonName(b.Modifier)
	if modName == "" || modName == "none" {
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

	modCode, _ := ButtonCode(modName)
	commsCode, _ := ButtonCode(commsName)
	muteCode, _ := ButtonCode(muteName)
	pauseCode, _ := ButtonCode(pauseName)

	// Disallow binding an action to the same key as the modifier itself.
	if commsCode == modCode {
		commsCode = 0
	}
	if muteCode == modCode {
		muteCode = 0
	}
	if pauseCode == modCode {
		pauseCode = 0
	}

	return resolvedBindings{
		modifier:    modCode,
		quickComms:  commsCode,
		micMute:     muteCode,
		togglePause: pauseCode,
	}
}

// ChordDetector translates raw Linux evdev key events into debounced gamepad chord actions.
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
	if next.modifier != d.bindings.modifier {
		d.modHeld = false
	}
	d.bindings = next
}

// Feed processes a single evdev event and returns any triggered chord action.
func (d *ChordDetector) Feed(evType, code uint16, value int32) Action {
	if evType != evKey {
		return ActionNone
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if code == d.bindings.modifier {
		d.modHeld = value != 0
		return ActionNone
	}

	// Only fire on initial key-down (value == 1; ignore release 0 and repeat 2)
	if !d.modHeld || value != 1 {
		return ActionNone
	}

	var act Action
	switch {
	case d.bindings.quickComms != 0 && code == d.bindings.quickComms:
		act = ActionToggleComms
	case d.bindings.micMute != 0 && code == d.bindings.micMute:
		act = ActionToggleMicMute
	case d.bindings.togglePause != 0 && code == d.bindings.togglePause:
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

// DiscoverGamepads returns /dev/input/event* device paths that advertise gamepad buttons.
func DiscoverGamepads() []string {
	return discoverGamepadsInSysfs("/sys/class/input", "/dev/input")
}

func discoverGamepadsInSysfs(sysInputDir, devInputDir string) []string {
	entries, err := os.ReadDir(sysInputDir)
	if err != nil {
		return nil
	}

	var devices []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "event") {
			continue
		}
		capPath := filepath.Join(sysInputDir, name, "device", "capabilities", "key")
		data, err := os.ReadFile(capPath)
		if err != nil {
			continue
		}
		mask := string(data)
		if hasKeyBit(mask, int(btnSouth), bits.UintSize) &&
			hasKeyBit(mask, int(btnTL), bits.UintSize) &&
			hasKeyBit(mask, int(btnTR), bits.UintSize) &&
			(hasKeyBit(mask, int(btnMode), bits.UintSize) || hasKeyBit(mask, int(btnSelect), bits.UintSize)) {
			devices = append(devices, filepath.Join(devInputDir, name))
		}
	}
	sort.Strings(devices)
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
	stop     chan struct{}
	detector *ChordDetector
}

// Listener monitors connected Linux gamepads for shortcut chords.
type Listener struct {
	enabled atomic.Bool
	handler func(Action)

	mu       sync.Mutex
	bindings Bindings
	active   map[string]*activeDevice
}

// New creates a new Gamepad chord listener with custom bindings.
func New(enabled bool, bindings Bindings, handler func(Action)) *Listener {
	l := &Listener{
		handler:  handler,
		bindings: bindings,
		active:   make(map[string]*activeDevice),
	}
	l.enabled.Store(enabled)
	return l
}

// SetBindings updates button bindings live across all currently attached controllers.
func (l *Listener) SetBindings(b Bindings) {
	l.mu.Lock()
	l.bindings = b
	for _, dev := range l.active {
		dev.detector.SetBindings(b)
	}
	l.mu.Unlock()
	log.Printf("🎮 Gamepad bindings updated (Modifier=%s, Comms=%s, MicMute=%s, Pause=%s)",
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
		log.Println("🎮 Gamepad shortcuts disabled")
	} else {
		log.Println("🎮 Gamepad shortcuts enabled")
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
}

func (l *Listener) scanAndAttach(globalStop <-chan struct{}) {
	devices := DiscoverGamepads()
	for _, devPath := range devices {
		l.mu.Lock()
		_, exists := l.active[devPath]
		if exists {
			l.mu.Unlock()
			continue
		}
		dev := &activeDevice{
			stop:     make(chan struct{}),
			detector: NewChordDetectorWithBindings(l.bindings),
		}
		l.active[devPath] = dev
		l.mu.Unlock()

		go l.watchDevice(devPath, dev, globalStop)
	}
}

func (l *Listener) watchDevice(devPath string, dev *activeDevice, globalStop <-chan struct{}) {
	defer func() {
		l.mu.Lock()
		if cur, ok := l.active[devPath]; ok && cur == dev {
			delete(l.active, devPath)
		}
		l.mu.Unlock()
	}()

	fd, err := unix.Open(devPath, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	defer func() { _ = unix.Close(fd) }()

	log.Printf("🎮 Gamepad connected for shortcuts: %s", devPath)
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
			log.Printf("🎮 Gamepad disconnected: %s", devPath)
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
