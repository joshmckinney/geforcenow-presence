package comms

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/sys/unix"
)

const (
	wlDisplayID          uint32 = 1
	wlRegistryID         uint32 = 2
	wlSyncCallbackID     uint32 = 3
	wlCompositorID       uint32 = 4
	wlShmID              uint32 = 5
	wlLayerShellID       uint32 = 6
	wlSurfaceID          uint32 = 7
	wlInputRegionID      uint32 = 8
	wlLayerSurfaceID     uint32 = 9
	wlShmPoolID          uint32 = 10
	wlBufferID           uint32 = 11
	wlShmFormatARGB8888  uint32 = 0
	wlLayerOverlay       uint32 = 3 // ZWLR_LAYER_SHELL_V1_LAYER_OVERLAY (above fullscreen games)
	wlAnchorTop          uint32 = 1
	wlKeyboardNone       uint32 = 0
	osdDisplayDuration          = 1800 * time.Millisecond
	osdProtocolTimeoutMs        = 600
)

var (
	activeOSDMu     sync.Mutex
	activeOSDCancel chan struct{}
)

type osdStyle struct {
	accentR, accentG, accentB uint8
	kind                      string // "mic_muted", "mic_live", "paused", "resumed", "info"
}

func classifyOSDStyle(label, iconName string) osdStyle {
	lowerIcon := strings.ToLower(iconName)
	lowerLabel := strings.ToLower(label)

	switch {
	case strings.Contains(lowerIcon, "muted") || strings.Contains(lowerLabel, "muted"):
		return osdStyle{accentR: 239, accentG: 68, accentB: 68, kind: "mic_muted"}
	case strings.Contains(lowerIcon, "microphone") || strings.Contains(lowerLabel, "mic"):
		return osdStyle{accentR: 34, accentG: 197, accentB: 94, kind: "mic_live"}
	case strings.Contains(lowerIcon, "pause") || strings.Contains(lowerLabel, "paused"):
		return osdStyle{accentR: 245, accentG: 158, accentB: 11, kind: "paused"}
	case strings.Contains(lowerIcon, "start") || strings.Contains(lowerLabel, "resumed"):
		return osdStyle{accentR: 34, accentG: 197, accentB: 94, kind: "resumed"}
	default:
		return osdStyle{accentR: 59, accentG: 130, accentB: 246, kind: "info"}
	}
}

func isRenderableASCII(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

func waylandSocketPath() string {
	display := os.Getenv("WAYLAND_DISPLAY")
	if display == "" {
		return ""
	}
	if filepath.IsAbs(display) {
		return display
	}
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return filepath.Join(runtimeDir, display)
}

// showWaylandLayerOSD displays a click-through overlay pill on ZWLR_LAYER_SHELL_V1_LAYER_OVERLAY,
// ensuring visibility directly on top of fullscreen games on Niri, Hyprland, Sway, and KDE Wayland.
// Returns true if the overlay surface was successfully committed.
func showWaylandLayerOSD(label, iconName string, blocking bool) bool {
	sockPath := waylandSocketPath()
	if sockPath == "" {
		return false
	}
	text := strings.TrimSpace(label)
	if !isRenderableASCII(text) {
		return false
	}

	style := classifyOSDStyle(text, iconName)

	// Cancel any currently visible OSD immediately so toggles replace cleanly.
	activeOSDMu.Lock()
	if activeOSDCancel != nil {
		close(activeOSDCancel)
		activeOSDCancel = nil
	}
	cancelCh := make(chan struct{})
	activeOSDCancel = cancelCh
	activeOSDMu.Unlock()

	session, err := startWaylandOSDSession(sockPath, text, style)
	if err != nil {
		activeOSDMu.Lock()
		if activeOSDCancel == cancelCh {
			activeOSDCancel = nil
		}
		activeOSDMu.Unlock()
		return false
	}

	holdAndClose := func() {
		defer session.Close()
		timer := time.NewTimer(osdDisplayDuration)
		defer timer.Stop()
		select {
		case <-cancelCh:
		case <-timer.C:
		}
		activeOSDMu.Lock()
		if activeOSDCancel == cancelCh {
			activeOSDCancel = nil
		}
		activeOSDMu.Unlock()
	}

	if blocking {
		holdAndClose()
	} else {
		go holdAndClose()
	}

	return true
}

type wlOSDSession struct {
	sockFD    int
	memFD     int
	pixels    []byte
	committed bool
}

func (s *wlOSDSession) Close() {
	if s.sockFD >= 0 {
		if s.committed {
			_ = wlSendMsg(s.sockFD, wlLayerSurfaceID, 7, nil, -1) // zwlr_layer_surface_v1.destroy
			_ = wlSendMsg(s.sockFD, wlSurfaceID, 0, nil, -1)      // wl_surface.destroy
			_ = wlSendMsg(s.sockFD, wlBufferID, 0, nil, -1)       // wl_buffer.destroy
			_ = wlSendMsg(s.sockFD, wlShmPoolID, 1, nil, -1)      // wl_shm_pool.destroy
		}
		_ = unix.Close(s.sockFD)
		s.sockFD = -1
	}
	if s.pixels != nil {
		_ = unix.Munmap(s.pixels)
		s.pixels = nil
	}
	if s.memFD >= 0 {
		_ = unix.Close(s.memFD)
		s.memFD = -1
	}
}

func startWaylandOSDSession(sockPath, text string, style osdStyle) (*wlOSDSession, error) {
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := unix.Connect(fd, &unix.SockaddrUnix{Name: sockPath}); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}

	sess := &wlOSDSession{sockFD: fd, memFD: -1}
	ok := false
	defer func() {
		if !ok {
			sess.Close()
		}
	}()

	// 1. Discover globals via wl_display.get_registry + wl_display.sync
	if err := wlSendMsg(fd, wlDisplayID, 1, wlUint32(wlRegistryID), -1); err != nil {
		return nil, err
	}
	if err := wlSendMsg(fd, wlDisplayID, 0, wlUint32(wlSyncCallbackID), -1); err != nil {
		return nil, err
	}

	type wlGlobal struct {
		name    uint32
		version uint32
	}
	globals := make(map[string]wlGlobal)
	reader := &wlReader{fd: fd}
	synced := false
	for !synced {
		objID, opcode, payload, err := reader.nextMessage(osdProtocolTimeoutMs)
		if err != nil {
			return nil, err
		}
		if objID == wlRegistryID && opcode == 0 {
			name, iface, ver, parsed := parseRegistryGlobal(payload)
			if parsed {
				globals[iface] = wlGlobal{name: name, version: ver}
			}
		} else if objID == wlSyncCallbackID && opcode == 0 {
			synced = true
		} else if objID == wlDisplayID && opcode == 0 {
			return nil, fmt.Errorf("wayland display protocol error")
		}
	}

	comp, hasComp := globals["wl_compositor"]
	shm, hasShm := globals["wl_shm"]
	layerShell, hasLayer := globals["zwlr_layer_shell_v1"]
	if !hasComp || !hasShm || !hasLayer {
		return nil, fmt.Errorf("compositor lacks required wl_compositor/wl_shm/zwlr_layer_shell_v1")
	}

	// 2. Bind globals
	if err := wlBindGlobal(fd, comp.name, "wl_compositor", minUint32(comp.version, 4), wlCompositorID); err != nil {
		return nil, err
	}
	if err := wlBindGlobal(fd, shm.name, "wl_shm", 1, wlShmID); err != nil {
		return nil, err
	}
	if err := wlBindGlobal(fd, layerShell.name, "zwlr_layer_shell_v1", minUint32(layerShell.version, 4), wlLayerShellID); err != nil {
		return nil, err
	}

	width, height := measureOSDPill(text)

	// 3. Create surface + empty input region (100% click-through)
	if err := wlSendMsg(fd, wlCompositorID, 0, wlUint32(wlSurfaceID), -1); err != nil {
		return nil, err
	}
	if err := wlSendMsg(fd, wlCompositorID, 1, wlUint32(wlInputRegionID), -1); err != nil {
		return nil, err
	}
	if err := wlSendMsg(fd, wlSurfaceID, 5, wlUint32(wlInputRegionID), -1); err != nil {
		return nil, err
	}
	if err := wlSendMsg(fd, wlInputRegionID, 0, nil, -1); err != nil {
		return nil, err
	}

	// 4. Create OVERLAY-layer surface anchored top-center
	var getLayerArgs []byte
	getLayerArgs = append(getLayerArgs, wlUint32(wlLayerSurfaceID)...)
	getLayerArgs = append(getLayerArgs, wlUint32(wlSurfaceID)...)
	getLayerArgs = append(getLayerArgs, wlUint32(0)...) // default focused output
	getLayerArgs = append(getLayerArgs, wlUint32(wlLayerOverlay)...)
	getLayerArgs = append(getLayerArgs, wlString("geforcenow-osd")...)
	if err := wlSendMsg(fd, wlLayerShellID, 0, getLayerArgs, -1); err != nil {
		return nil, err
	}

	// set_size(w, h)
	var sizeArgs []byte
	sizeArgs = append(sizeArgs, wlUint32(uint32(width))...)
	sizeArgs = append(sizeArgs, wlUint32(uint32(height))...)
	if err := wlSendMsg(fd, wlLayerSurfaceID, 0, sizeArgs, -1); err != nil {
		return nil, err
	}
	// set_anchor(TOP)
	if err := wlSendMsg(fd, wlLayerSurfaceID, 1, wlUint32(wlAnchorTop), -1); err != nil {
		return nil, err
	}
	// set_exclusive_zone(-1)
	if err := wlSendMsg(fd, wlLayerSurfaceID, 2, wlInt32(-1), -1); err != nil {
		return nil, err
	}
	// set_margin(top=28, right=0, bottom=0, left=0)
	var marginArgs []byte
	marginArgs = append(marginArgs, wlInt32(28)...)
	marginArgs = append(marginArgs, wlInt32(0)...)
	marginArgs = append(marginArgs, wlInt32(0)...)
	marginArgs = append(marginArgs, wlInt32(0)...)
	if err := wlSendMsg(fd, wlLayerSurfaceID, 3, marginArgs, -1); err != nil {
		return nil, err
	}
	// set_keyboard_interactivity(NONE)
	if err := wlSendMsg(fd, wlLayerSurfaceID, 4, wlUint32(wlKeyboardNone), -1); err != nil {
		return nil, err
	}
	// Initial empty commit to trigger compositor configure event
	if err := wlSendMsg(fd, wlSurfaceID, 6, nil, -1); err != nil {
		return nil, err
	}

	// 5. Wait for zwlr_layer_surface_v1.configure
	var configureSerial uint32
	configured := false
	for !configured {
		objID, opcode, payload, err := reader.nextMessage(osdProtocolTimeoutMs)
		if err != nil {
			return nil, err
		}
		if objID == wlLayerSurfaceID && opcode == 0 && len(payload) >= 12 {
			configureSerial = binary.LittleEndian.Uint32(payload[0:4])
			confW := int(binary.LittleEndian.Uint32(payload[4:8]))
			confH := int(binary.LittleEndian.Uint32(payload[8:12]))
			if confW > 0 && confW <= 2048 {
				width = confW
			}
			if confH > 0 && confH <= 512 {
				height = confH
			}
			configured = true
		} else if objID == wlLayerSurfaceID && opcode == 1 {
			return nil, fmt.Errorf("layer surface closed before configure")
		} else if objID == wlDisplayID && opcode == 0 {
			return nil, fmt.Errorf("wayland protocol error awaiting configure")
		}
	}

	// ack_configure(serial)
	if err := wlSendMsg(fd, wlLayerSurfaceID, 6, wlUint32(configureSerial), -1); err != nil {
		return nil, err
	}

	// 6. Allocate shared memory buffer and render the OSD pill
	stride := width * 4
	bufSize := stride * height
	memFD, err := unix.MemfdCreate("geforcenow-osd", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	sess.memFD = memFD
	if err := unix.Ftruncate(memFD, int64(bufSize)); err != nil {
		return nil, err
	}
	pixels, err := unix.Mmap(memFD, 0, bufSize, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	sess.pixels = pixels

	renderOSDPill(pixels, width, height, text, style)

	// wl_shm.create_pool(poolID, memFD, bufSize)
	var poolArgs []byte
	poolArgs = append(poolArgs, wlUint32(wlShmPoolID)...)
	poolArgs = append(poolArgs, wlInt32(int32(bufSize))...)
	if err := wlSendMsg(fd, wlShmID, 0, poolArgs, memFD); err != nil {
		return nil, err
	}

	// wl_shm_pool.create_buffer(bufID, offset=0, width, height, stride, format=ARGB8888)
	var bufArgs []byte
	bufArgs = append(bufArgs, wlUint32(wlBufferID)...)
	bufArgs = append(bufArgs, wlInt32(0)...)
	bufArgs = append(bufArgs, wlInt32(int32(width))...)
	bufArgs = append(bufArgs, wlInt32(int32(height))...)
	bufArgs = append(bufArgs, wlInt32(int32(stride))...)
	bufArgs = append(bufArgs, wlUint32(wlShmFormatARGB8888)...)
	if err := wlSendMsg(fd, wlShmPoolID, 0, bufArgs, -1); err != nil {
		return nil, err
	}

	// wl_surface.attach(buffer, 0, 0), damage(0, 0, w, h), commit()
	var attachArgs []byte
	attachArgs = append(attachArgs, wlUint32(wlBufferID)...)
	attachArgs = append(attachArgs, wlInt32(0)...)
	attachArgs = append(attachArgs, wlInt32(0)...)
	if err := wlSendMsg(fd, wlSurfaceID, 1, attachArgs, -1); err != nil {
		return nil, err
	}
	var damageArgs []byte
	damageArgs = append(damageArgs, wlInt32(0)...)
	damageArgs = append(damageArgs, wlInt32(0)...)
	damageArgs = append(damageArgs, wlInt32(int32(width))...)
	damageArgs = append(damageArgs, wlInt32(int32(height))...)
	if err := wlSendMsg(fd, wlSurfaceID, 2, damageArgs, -1); err != nil {
		return nil, err
	}
	if err := wlSendMsg(fd, wlSurfaceID, 6, nil, -1); err != nil {
		return nil, err
	}

	sess.committed = true
	ok = true
	return sess, nil
}

func wlBindGlobal(fd int, name uint32, iface string, version, newID uint32) error {
	var args []byte
	args = append(args, wlUint32(name)...)
	args = append(args, wlString(iface)...)
	args = append(args, wlUint32(version)...)
	args = append(args, wlUint32(newID)...)
	return wlSendMsg(fd, wlRegistryID, 0, args, -1)
}

func wlSendMsg(fd int, objID uint32, opcode uint16, payload []byte, attachFD int) error {
	totalLen := 8 + len(payload)
	msg := make([]byte, totalLen)
	binary.LittleEndian.PutUint32(msg[0:4], objID)
	binary.LittleEndian.PutUint32(msg[4:8], (uint32(totalLen)<<16)|uint32(opcode))
	copy(msg[8:], payload)

	var oob []byte
	if attachFD >= 0 {
		oob = unix.UnixRights(attachFD)
	}
	_, err := unix.SendmsgN(fd, msg, oob, nil, 0)
	return err
}

func wlUint32(v uint32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return b
}

func wlInt32(v int32) []byte {
	return wlUint32(uint32(v))
}

func wlString(s string) []byte {
	rawLen := len(s) + 1
	padded := (rawLen + 3) &^ 3
	b := make([]byte, 4+padded)
	binary.LittleEndian.PutUint32(b[0:4], uint32(rawLen))
	copy(b[4:], s)
	return b
}

func minUint32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}

type wlReader struct {
	fd  int
	buf []byte
}

func (r *wlReader) ensure(n int, timeoutMs int) error {
	pollFds := []unix.PollFd{{Fd: int32(r.fd), Events: unix.POLLIN}}
	tmp := make([]byte, 4096)
	for len(r.buf) < n {
		ready, err := unix.Poll(pollFds, timeoutMs)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return err
		}
		if ready <= 0 {
			return fmt.Errorf("wayland read timeout")
		}
		got, err := unix.Read(r.fd, tmp)
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			return err
		}
		if got == 0 {
			return fmt.Errorf("wayland connection closed")
		}
		r.buf = append(r.buf, tmp[:got]...)
	}
	return nil
}

func (r *wlReader) nextMessage(timeoutMs int) (objID uint32, opcode uint16, payload []byte, err error) {
	if err := r.ensure(8, timeoutMs); err != nil {
		return 0, 0, nil, err
	}
	objID = binary.LittleEndian.Uint32(r.buf[0:4])
	sizeOp := binary.LittleEndian.Uint32(r.buf[4:8])
	opcode = uint16(sizeOp & 0xffff)
	msgLen := int(sizeOp >> 16)
	if msgLen < 8 || msgLen > 65536 {
		return 0, 0, nil, fmt.Errorf("invalid wayland message length: %d", msgLen)
	}
	if err := r.ensure(msgLen, timeoutMs); err != nil {
		return 0, 0, nil, err
	}
	payload = make([]byte, msgLen-8)
	copy(payload, r.buf[8:msgLen])
	r.buf = r.buf[msgLen:]
	return objID, opcode, payload, nil
}

func parseRegistryGlobal(payload []byte) (name uint32, iface string, version uint32, ok bool) {
	if len(payload) < 12 {
		return 0, "", 0, false
	}
	name = binary.LittleEndian.Uint32(payload[0:4])
	rawStrLen := binary.LittleEndian.Uint32(payload[4:8])
	maxStrLen := uint32(len(payload) - 12)
	if rawStrLen == 0 || rawStrLen > maxStrLen {
		return 0, "", 0, false
	}
	strLen := int(rawStrLen)
	padded := (strLen + 3) &^ 3
	if 8+padded+4 > len(payload) {
		return 0, "", 0, false
	}
	iface = strings.TrimRight(string(payload[8:8+strLen]), "\x00")
	version = binary.LittleEndian.Uint32(payload[8+padded : 12+padded])
	return name, iface, version, true
}

// --- Software Pill Renderer (ARGB8888 premultiplied alpha) ---

const (
	osdFontScale = 2
	osdGlyphStep = 6 * osdFontScale // 5px glyph + 1px spacing, scaled 2x = 12px per char
	osdHeight    = 48
)

func measureOSDPill(text string) (int, int) {
	upper := strings.ToUpper(strings.TrimSpace(text))
	textW := len(upper) * osdGlyphStep
	w := 56 + textW + 24 // left icon area (56px) + text + right padding (24px)
	if w < 220 {
		w = 220
	}
	if w > 520 {
		w = 520
	}
	return w, osdHeight
}

func setPremulPixel(buf []byte, width, height, x, y int, r, g, b, a uint8) {
	if x < 0 || y < 0 || x >= width || y >= height {
		return
	}
	off := (y*width + x) * 4
	alpha := uint32(a)
	pr := uint8((uint32(r) * alpha) / 255)
	pg := uint8((uint32(g) * alpha) / 255)
	pb := uint8((uint32(b) * alpha) / 255)
	buf[off+0] = pb
	buf[off+1] = pg
	buf[off+2] = pr
	buf[off+3] = a
}

func blendPixel(buf []byte, width, height, x, y int, r, g, b, a uint8) {
	if x < 0 || y < 0 || x >= width || y >= height || a == 0 {
		return
	}
	if a == 255 {
		setPremulPixel(buf, width, height, x, y, r, g, b, 255)
		return
	}
	off := (y*width + x) * 4
	sa := float64(a) / 255.0
	inv := 1.0 - sa

	db := float64(buf[off+0])
	dg := float64(buf[off+1])
	dr := float64(buf[off+2])
	da := float64(buf[off+3])

	outB := float64(b)*sa + db*inv
	outG := float64(g)*sa + dg*inv
	outR := float64(r)*sa + dr*inv
	outA := float64(a) + da*inv

	buf[off+0] = uint8(math.Min(255, outB))
	buf[off+1] = uint8(math.Min(255, outG))
	buf[off+2] = uint8(math.Min(255, outR))
	buf[off+3] = uint8(math.Min(255, outA))
}

func roundedRectSDF(px, py, cx, cy, hw, hh, radius float64) float64 {
	qx := math.Abs(px-cx) - (hw - radius)
	qy := math.Abs(py-cy) - (hh - radius)
	outDist := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	inDist := math.Min(math.Max(qx, qy), 0)
	return outDist + inDist - radius
}

func renderOSDPill(buf []byte, width, height int, text string, style osdStyle) {
	clear(buf)

	cx := float64(width) / 2.0
	cy := float64(height) / 2.0
	hw := float64(width)/2.0 - 1.5
	hh := float64(height)/2.0 - 1.5
	radius := hh

	// 1. Draw anti-aliased dark translucent pill with colored 1.5px border
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			d := roundedRectSDF(float64(x)+0.5, float64(y)+0.5, cx, cy, hw, hh, radius)
			if d > 1.0 {
				continue
			}
			coverage := clamp01(0.5 - d)
			if d >= -1.8 {
				// Subtle colored accent ring on outer border
				borderMix := clamp01((d + 1.8) / 1.0)
				r := uint8(18*(1-borderMix) + float64(style.accentR)*borderMix)
				g := uint8(20*(1-borderMix) + float64(style.accentG)*borderMix)
				b := uint8(26*(1-borderMix) + float64(style.accentB)*borderMix)
				a := uint8(232.0 * coverage)
				setPremulPixel(buf, width, height, x, y, r, g, b, a)
			} else {
				a := uint8(228.0 * coverage)
				setPremulPixel(buf, width, height, x, y, 18, 20, 26, a)
			}
		}
	}

	// 2. Draw crisp status icon badge on left side
	iconCX := 28.0
	iconCY := float64(height) / 2.0
	drawOSDIcon(buf, width, height, iconCX, iconCY, style)

	// 3. Draw crisp 2x bitmap text
	upper := strings.ToUpper(strings.TrimSpace(text))
	textX := 54
	textY := (height - 7*osdFontScale) / 2
	for _, ch := range upper {
		if textX+5*osdFontScale > width-14 {
			break
		}
		drawGlyph(buf, width, height, textX, textY, ch, 245, 247, 250)
		textX += osdGlyphStep
	}
}

func drawOSDIcon(buf []byte, width, height int, cx, cy float64, style osdStyle) {
	// Soft circular accent halo behind the icon
	for y := int(cy - 14); y <= int(cy+14); y++ {
		for x := int(cx - 14); x <= int(cx+14); x++ {
			dist := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			if dist <= 13.0 {
				cov := clamp01(13.0 - dist)
				blendPixel(buf, width, height, x, y, style.accentR, style.accentG, style.accentB, uint8(52*cov))
			}
		}
	}

	switch style.kind {
	case "mic_muted", "mic_live":
		// Capsule body
		drawFilledRect(buf, width, height, int(cx)-3, int(cy)-8, 6, 9, style.accentR, style.accentG, style.accentB)
		// Rounded top/bottom caps
		drawFilledRect(buf, width, height, int(cx)-2, int(cy)-9, 4, 11, style.accentR, style.accentG, style.accentB)
		// Stand stem + base
		drawFilledRect(buf, width, height, int(cx)-1, int(cy)+3, 2, 4, style.accentR, style.accentG, style.accentB)
		drawFilledRect(buf, width, height, int(cx)-4, int(cy)+7, 8, 2, style.accentR, style.accentG, style.accentB)
		// Cradle sides
		drawFilledRect(buf, width, height, int(cx)-5, int(cy)-2, 2, 5, style.accentR, style.accentG, style.accentB)
		drawFilledRect(buf, width, height, int(cx)+3, int(cy)-2, 2, 5, style.accentR, style.accentG, style.accentB)
		drawFilledRect(buf, width, height, int(cx)-4, int(cy)+2, 8, 2, style.accentR, style.accentG, style.accentB)
		if style.kind == "mic_muted" {
			// Crisp diagonal slash
			for i := -9; i <= 9; i++ {
				px := int(cx) + i
				py := int(cy) + i
				setPremulPixel(buf, width, height, px, py, 255, 255, 255, 255)
				setPremulPixel(buf, width, height, px+1, py, 255, 255, 255, 255)
				setPremulPixel(buf, width, height, px, py+1, 255, 255, 255, 255)
			}
		}
	case "paused":
		drawFilledRect(buf, width, height, int(cx)-5, int(cy)-7, 4, 14, style.accentR, style.accentG, style.accentB)
		drawFilledRect(buf, width, height, int(cx)+1, int(cy)-7, 4, 14, style.accentR, style.accentG, style.accentB)
	case "resumed":
		// Play triangle
		for row := -7; row <= 7; row++ {
			span := (7 - int(math.Abs(float64(row)))) * 2
			drawFilledRect(buf, width, height, int(cx)-4, int(cy)+row, span+2, 1, style.accentR, style.accentG, style.accentB)
		}
	default:
		// Solid status dot
		for y := int(cy - 6); y <= int(cy+6); y++ {
			for x := int(cx - 6); x <= int(cx+6); x++ {
				if math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) <= 5.5 {
					setPremulPixel(buf, width, height, x, y, style.accentR, style.accentG, style.accentB, 255)
				}
			}
		}
	}
}

func drawFilledRect(buf []byte, width, height, x0, y0, w, h int, r, g, b uint8) {
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			setPremulPixel(buf, width, height, x, y, r, g, b, 255)
		}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func drawGlyph(buf []byte, width, height, x0, y0 int, ch rune, r, g, b uint8) {
	rows, ok := font5x7[ch]
	if !ok {
		return
	}
	for row := 0; row < 7; row++ {
		bits := rows[row]
		for col := 0; col < 5; col++ {
			if (bits & (1 << uint(4-col))) != 0 {
				drawFilledRect(buf, width, height, x0+col*osdFontScale, y0+row*osdFontScale, osdFontScale, osdFontScale, r, g, b)
			}
		}
	}
}

// Compact 5x7 uppercase ASCII bitmap font (each byte encodes 5 columns, MSB=left).
var font5x7 = map[rune][7]uint8{
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	'/': {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
	':': {0x00, 0x04, 0x04, 0x00, 0x04, 0x04, 0x00},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C},
	'!': {0x04, 0x04, 0x04, 0x04, 0x04, 0x00, 0x04},
	'+': {0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00},
	'(': {0x02, 0x04, 0x08, 0x08, 0x08, 0x04, 0x02},
	')': {0x08, 0x04, 0x02, 0x02, 0x02, 0x04, 0x08},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x1F, 0x02, 0x04, 0x06, 0x01, 0x11, 0x0E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1C, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1C},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'J': {0x07, 0x02, 0x02, 0x02, 0x02, 0x12, 0x0C},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x11, 0x19, 0x15, 0x13, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
}
