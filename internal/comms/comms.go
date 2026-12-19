package comms

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
)

var commsAppHints = []string{
	"vesktop",
	"discord",
	"equibop",
	"legcord",
	"armcord",
	"webcord",
	"dorion",
}

// Window represents a desktop window with an opaque compositor-specific ID.
type Window struct {
	ID      string
	AppID   string
	Title   string
	Focused bool
}

var (
	prevWindowMu sync.Mutex
	prevWindowID string
	niriFloatMu  sync.Mutex
	niriFloat    *niriFloatingState
	osdNotifyID  atomic.Uint32
)

type niriFloatingState struct {
	WindowID         string
	OrigWorkspaceIdx int
	WasFloating      bool
}

// IsCommsWindow reports whether a window belongs to Discord, Vesktop, or another supported client.
func IsCommsWindow(appID, title, preferredClient string) bool {
	lowerApp := strings.ToLower(strings.TrimSpace(appID))
	lowerTitle := strings.ToLower(strings.TrimSpace(title))
	if strings.Contains(lowerApp, "geforcenow-presence") || strings.Contains(lowerTitle, "geforcenow-presence") {
		return false
	}

	pref := strings.ToLower(strings.TrimSpace(preferredClient))
	if pref != "" && pref != "auto" {
		if strings.Contains(lowerApp, pref) || strings.Contains(lowerTitle, pref) {
			return true
		}
	}

	for _, hint := range commsAppHints {
		if strings.Contains(lowerApp, hint) {
			return true
		}
		if lowerTitle == hint || strings.HasSuffix(lowerTitle, " - "+hint) || strings.HasSuffix(lowerTitle, " — "+hint) {
			return true
		}
	}
	return false
}

// IsGFNWindow reports whether a window is a native or browser/PWA GeForce NOW session.
func IsGFNWindow(appID, title string) bool {
	lowerApp := strings.ToLower(strings.TrimSpace(appID))
	lowerTitle := strings.ToLower(strings.TrimSpace(title))
	if strings.Contains(lowerApp, "geforcenow-presence") || strings.Contains(lowerTitle, "geforcenow-presence") {
		return false
	}
	return strings.Contains(lowerApp, "geforce") ||
		strings.Contains(lowerApp, "geforcenow") ||
		strings.Contains(lowerApp, "play.geforcenow.com") ||
		strings.Contains(lowerTitle, "geforce now")
}

// SelectToggleTarget decides which window to focus when toggling Quick-Comms.
// Returns (windowIDToFocus, targetLabel, ok). targetLabel is "comms", "gfn", or "previous".
func SelectToggleTarget(windows []Window, preferredClient, lastNonCommsID string) (string, string, bool) {
	pref := strings.ToLower(strings.TrimSpace(preferredClient))

	var commsWin *Window
	if pref != "" && pref != "auto" {
		for i := range windows {
			lowerApp := strings.ToLower(windows[i].AppID)
			if !strings.Contains(lowerApp, "geforcenow-presence") && strings.Contains(lowerApp, pref) {
				commsWin = &windows[i]
				break
			}
		}
	}
	if commsWin == nil {
		for i := range windows {
			if IsCommsWindow(windows[i].AppID, windows[i].Title, preferredClient) {
				commsWin = &windows[i]
				break
			}
		}
	}
	if commsWin == nil {
		return "", "not_found", false
	}

	var gfnWin *Window
	var prevWin *Window
	for i := range windows {
		if windows[i].ID == commsWin.ID {
			continue
		}
		if gfnWin == nil && IsGFNWindow(windows[i].AppID, windows[i].Title) {
			gfnWin = &windows[i]
		}
		if lastNonCommsID != "" && windows[i].ID == lastNonCommsID {
			prevWin = &windows[i]
		}
	}

	if commsWin.Focused {
		if gfnWin != nil {
			return gfnWin.ID, "gfn", true
		}
		if prevWin != nil {
			return prevWin.ID, "previous", true
		}
		return "", "already_focused", false
	}

	return commsWin.ID, "comms", true
}

func recordFocusedBeforeComms(windows []Window, commsID string) {
	for _, w := range windows {
		if w.Focused && w.ID != "" && w.ID != commsID {
			prevWindowMu.Lock()
			prevWindowID = w.ID
			prevWindowMu.Unlock()
			return
		}
	}
}

func getPrevWindowID() string {
	prevWindowMu.Lock()
	defer prevWindowMu.Unlock()
	return prevWindowID
}

// ToggleComms switches focus between GeForce NOW (or the active window) and Discord/Vesktop.
// On GNOME Wayland it uses the bundled Shell extension to float/pin Vesktop above fullscreen GFN.
// Returns the focused target ("comms", "gfn", "previous", "hidden") or an error.
func ToggleComms(preferredClient string) (string, error) {
	// 1. GNOME Shell extension (Wayland native — supports floating above fullscreen GFN)
	if isGNOME() {
		if target, ok := toggleCommsGNOME(preferredClient); ok {
			if target == "not_found" {
				return "", fmt.Errorf("no running Discord/Vesktop window found")
			}
			return target, nil
		}
	}

	// 2. Niri IPC
	if os.Getenv("NIRI_SOCKET") != "" {
		return toggleCommsNiri(preferredClient)
	}

	// 3. Hyprland IPC
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		return toggleCommsHyprland(preferredClient)
	}

	// 4. Sway IPC
	if os.Getenv("SWAYSOCK") != "" {
		return toggleCommsSway(preferredClient)
	}

	// 5. KDE Plasma KWin (kdotool)
	if _, err := exec.LookPath("kdotool"); err == nil {
		return toggleCommsKWin(preferredClient)
	}

	// 6. X11 / XWayland (xdotool)
	if _, err := exec.LookPath("xdotool"); err == nil {
		return toggleCommsXdotool(preferredClient)
	}

	return "", fmt.Errorf("no supported compositor backend available for Quick-Comms")
}

func isGNOME() bool {
	if os.Getenv("NIRI_SOCKET") != "" || os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" || os.Getenv("SWAYSOCK") != "" {
		return false
	}
	if session := strings.ToLower(os.Getenv("XDG_SESSION_DESKTOP")); session != "" {
		return strings.Contains(session, "gnome")
	}
	if desktop := strings.ToLower(os.Getenv("DESKTOP_SESSION")); desktop != "" {
		return strings.Contains(desktop, "gnome")
	}
	return strings.Contains(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), "gnome")
}

func toggleCommsGNOME(preferredClient string) (string, bool) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return "", false
	}
	defer func() { _ = conn.Close() }()

	obj := conn.Object("org.gnome.Shell", "/com/geforcenow/WindowTitles")
	var target string
	if err := obj.Call("com.geforcenow.WindowTitles.ToggleComms", 0, preferredClient).Store(&target); err != nil {
		return "", false
	}
	return target, true
}

type niriWindowJSON struct {
	ID          uint64 `json:"id"`
	AppID       string `json:"app_id"`
	Title       string `json:"title"`
	WorkspaceID uint64 `json:"workspace_id"`
	IsFocused   bool   `json:"is_focused"`
	IsFloating  bool   `json:"is_floating"`
}

type niriWorkspaceJSON struct {
	ID        uint64 `json:"id"`
	Idx       int    `json:"idx"`
	Output    string `json:"output"`
	IsActive  bool   `json:"is_active"`
	IsFocused bool   `json:"is_focused"`
}

type niriOutputJSON struct {
	Logical *struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"logical"`
}

// computeNiriOverlayGeometry calculates centered floating modal dimensions and top-left coordinates
// for a given Niri logical output size.
func computeNiriOverlayGeometry(outW, outH int) (width, height, posX, posY int) {
	if outW <= 0 || outH <= 0 {
		return 1000, 680, 140, 80
	}
	width = int(float64(outW) * 0.72)
	if width < 640 && outW >= 640 {
		width = 640
	}
	if width > 1400 {
		width = 1400
	}
	if width > outW-40 {
		width = outW - 40
	}

	height = int(float64(outH) * 0.78)
	if height < 480 && outH >= 480 {
		height = 480
	}
	if height > 960 {
		height = 960
	}
	if height > outH-60 {
		height = outH - 60
	}

	posX = (outW - width) / 2
	if posX < 16 {
		posX = 16
	}
	posY = (outH-height)/2 - 16
	if posY < 24 {
		posY = 24
	}
	return width, height, posX, posY
}

func getNiriOutputLogicalSize(outputName string) (int, int) {
	out, err := exec.Command("niri", "msg", "-j", "outputs").Output()
	if err != nil {
		return 0, 0
	}
	var outputs map[string]niriOutputJSON
	if err := json.Unmarshal(out, &outputs); err != nil {
		return 0, 0
	}
	if outputName != "" {
		if o, ok := outputs[outputName]; ok && o.Logical != nil {
			return o.Logical.Width, o.Logical.Height
		}
	}
	for _, o := range outputs {
		if o.Logical != nil && o.Logical.Width > 0 && o.Logical.Height > 0 {
			return o.Logical.Width, o.Logical.Height
		}
	}
	return 0, 0
}

func toggleCommsNiri(preferredClient string) (string, error) {
	out, err := exec.Command("niri", "msg", "-j", "windows").Output()
	if err != nil {
		return "", fmt.Errorf("niri msg windows failed: %w", err)
	}

	var raw []niriWindowJSON
	if err := json.Unmarshal(out, &raw); err != nil {
		return "", fmt.Errorf("parse niri windows: %w", err)
	}

	wsByID := make(map[uint64]niriWorkspaceJSON)
	activeWsIdx := 0
	activeOutput := ""
	if wsOut, err := exec.Command("niri", "msg", "-j", "workspaces").Output(); err == nil {
		var workspaces []niriWorkspaceJSON
		if json.Unmarshal(wsOut, &workspaces) == nil {
			for _, ws := range workspaces {
				wsByID[ws.ID] = ws
				if ws.IsFocused || (ws.IsActive && activeWsIdx == 0) {
					activeWsIdx = ws.Idx
					activeOutput = ws.Output
				}
			}
		}
	}

	rawByID := make(map[string]niriWindowJSON, len(raw))
	windows := make([]Window, 0, len(raw))
	for _, w := range raw {
		idStr := strconv.FormatUint(w.ID, 10)
		rawByID[idStr] = w
		windows = append(windows, Window{
			ID:      idStr,
			AppID:   w.AppID,
			Title:   w.Title,
			Focused: w.IsFocused,
		})
	}

	targetID, label, ok := SelectToggleTarget(windows, preferredClient, getPrevWindowID())
	if !ok {
		if label == "not_found" {
			return "", fmt.Errorf("no running Discord/Vesktop window found")
		}
		return label, nil
	}

	if label == "comms" {
		recordFocusedBeforeComms(windows, targetID)

		commsRaw := rawByID[targetID]
		origWsIdx := wsByID[commsRaw.WorkspaceID].Idx

		destWsIdx := activeWsIdx
		destOutput := activeOutput
		if destWsIdx == 0 {
			for _, w := range raw {
				if w.IsFocused {
					ws := wsByID[w.WorkspaceID]
					destWsIdx = ws.Idx
					destOutput = ws.Output
					break
				}
			}
		}

		// Record original placement before moving/floating so toggling back restores it cleanly.
		niriFloatMu.Lock()
		if niriFloat == nil || niriFloat.WindowID != targetID {
			niriFloat = &niriFloatingState{
				WindowID:         targetID,
				OrigWorkspaceIdx: origWsIdx,
				WasFloating:      commsRaw.IsFloating,
			}
		}
		niriFloatMu.Unlock()

		outW, outH := getNiriOutputLogicalSize(destOutput)
		modalW, modalH, posX, posY := computeNiriOverlayGeometry(outW, outH)

		// Stage 1: Float, size, and center Vesktop BEFORE moving it onto GFN's workspace
		// so it never enters GFN's tiling strip or visibly reshapes on screen.
		if !commsRaw.IsFloating {
			_ = exec.Command("niri", "msg", "action", "move-window-to-floating", "--id", targetID).Run()
			_ = exec.Command("niri", "msg", "action", "set-window-width", "--id", targetID, strconv.Itoa(modalW)).Run()
			_ = exec.Command("niri", "msg", "action", "set-window-height", "--id", targetID, strconv.Itoa(modalH)).Run()
			_ = exec.Command("niri", "msg", "action", "move-floating-window", "--id", targetID, "-x", strconv.Itoa(posX), "-y", strconv.Itoa(posY)).Run()
		}

		// Stage 2: Move the already-floating overlay onto GFN's workspace (silently behind fullscreen GFN),
		// ensure centered placement, then focus it in one clean reveal.
		if destWsIdx > 0 && origWsIdx != destWsIdx {
			_ = exec.Command("niri", "msg", "action", "move-window-to-workspace", "--window-id", targetID, "--focus", "false", strconv.Itoa(destWsIdx)).Run()
			if !commsRaw.IsFloating {
				_ = exec.Command("niri", "msg", "action", "move-floating-window", "--id", targetID, "-x", strconv.Itoa(posX), "-y", strconv.Itoa(posY)).Run()
			}
		}

		if err := exec.Command("niri", "msg", "action", "focus-window", "--id", targetID).Run(); err != nil {
			return "", fmt.Errorf("niri focus-window failed: %w", err)
		}
		return label, nil
	}

	// Returning from comms:
	// Stage 1: Focus GeForce NOW FIRST so fullscreen GFN immediately covers the screen with zero flicker.
	if err := exec.Command("niri", "msg", "action", "focus-window", "--id", targetID).Run(); err != nil {
		return "", fmt.Errorf("niri focus-window failed: %w", err)
	}

	// Stage 2: Silently move Vesktop back to its original workspace FIRST, then re-tile off-screen
	// so it never tiles next to GFN or shifts GFN's layout/Waybar.
	niriFloatMu.Lock()
	saved := niriFloat
	niriFloat = nil
	niriFloatMu.Unlock()

	if saved != nil {
		if commsRaw, exists := rawByID[saved.WindowID]; exists {
			currWsIdx := wsByID[commsRaw.WorkspaceID].Idx
			if saved.OrigWorkspaceIdx > 0 && currWsIdx != saved.OrigWorkspaceIdx {
				_ = exec.Command("niri", "msg", "action", "move-window-to-workspace", "--window-id", saved.WindowID, "--focus", "false", strconv.Itoa(saved.OrigWorkspaceIdx)).Run()
			}
			if !saved.WasFloating && commsRaw.IsFloating {
				_ = exec.Command("niri", "msg", "action", "move-window-to-tiling", "--id", saved.WindowID).Run()
			}
		}
	}

	return label, nil
}

func toggleCommsHyprland(preferredClient string) (string, error) {
	out, err := exec.Command("hyprctl", "clients", "-j").Output()
	if err != nil {
		return "", fmt.Errorf("hyprctl clients failed: %w", err)
	}

	var clients []struct {
		Address      string `json:"address"`
		Class        string `json:"class"`
		InitialClass string `json:"initialClass"`
		Title        string `json:"title"`
		FocusHistory int    `json:"focusHistoryID"`
	}
	if err := json.Unmarshal(out, &clients); err != nil {
		return "", fmt.Errorf("parse hyprctl clients: %w", err)
	}

	activeAddr := ""
	if activeOut, err := exec.Command("hyprctl", "activewindow", "-j").Output(); err == nil {
		var active struct {
			Address string `json:"address"`
		}
		if json.Unmarshal(activeOut, &active) == nil {
			activeAddr = active.Address
		}
	}

	windows := make([]Window, 0, len(clients))
	for _, c := range clients {
		appID := c.Class
		if appID == "" {
			appID = c.InitialClass
		}
		focused := (activeAddr != "" && c.Address == activeAddr) || (activeAddr == "" && c.FocusHistory == 0)
		windows = append(windows, Window{
			ID:      c.Address,
			AppID:   appID,
			Title:   c.Title,
			Focused: focused,
		})
	}

	targetID, label, ok := SelectToggleTarget(windows, preferredClient, getPrevWindowID())
	if !ok {
		if label == "not_found" {
			return "", fmt.Errorf("no running Discord/Vesktop window found")
		}
		return label, nil
	}
	if label == "comms" {
		recordFocusedBeforeComms(windows, targetID)
	}

	if !isSafeWindowToken(targetID) {
		return "", fmt.Errorf("invalid hyprland window address: %q", targetID)
	}
	if err := exec.Command("hyprctl", "dispatch", "focuswindow", "address:"+targetID).Run(); err != nil {
		return "", fmt.Errorf("hyprctl focuswindow failed: %w", err)
	}
	return label, nil
}

type swayNode struct {
	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	AppID            string     `json:"app_id"`
	Focused          bool       `json:"focused"`
	WindowProperties *swayProps `json:"window_properties"`
	Nodes            []swayNode `json:"nodes"`
	FloatingNodes    []swayNode `json:"floating_nodes"`
}

type swayProps struct {
	Class string `json:"class"`
}

func collectSwayWindows(node swayNode, out *[]Window) {
	if node.ID != 0 && (node.AppID != "" || node.Name != "" || (node.WindowProperties != nil && node.WindowProperties.Class != "")) {
		appID := node.AppID
		if appID == "" && node.WindowProperties != nil {
			appID = node.WindowProperties.Class
		}
		if appID != "" {
			*out = append(*out, Window{
				ID:      strconv.FormatInt(node.ID, 10),
				AppID:   appID,
				Title:   node.Name,
				Focused: node.Focused,
			})
		}
	}
	for _, child := range node.Nodes {
		collectSwayWindows(child, out)
	}
	for _, child := range node.FloatingNodes {
		collectSwayWindows(child, out)
	}
}

func toggleCommsSway(preferredClient string) (string, error) {
	out, err := exec.Command("swaymsg", "-t", "get_tree").Output()
	if err != nil {
		return "", fmt.Errorf("swaymsg get_tree failed: %w", err)
	}

	var root swayNode
	if err := json.Unmarshal(out, &root); err != nil {
		return "", fmt.Errorf("parse sway tree: %w", err)
	}

	var windows []Window
	collectSwayWindows(root, &windows)

	targetID, label, ok := SelectToggleTarget(windows, preferredClient, getPrevWindowID())
	if !ok {
		if label == "not_found" {
			return "", fmt.Errorf("no running Discord/Vesktop window found")
		}
		return label, nil
	}
	if label == "comms" {
		recordFocusedBeforeComms(windows, targetID)
	}

	if err := exec.Command("swaymsg", fmt.Sprintf("[con_id=%s] focus", targetID)).Run(); err != nil {
		return "", fmt.Errorf("swaymsg focus failed: %w", err)
	}
	return label, nil
}

func toggleCommsKWin(preferredClient string) (string, error) {
	out, err := exec.Command("kdotool", "search", "--name", ".").Output()
	if err != nil {
		return "", fmt.Errorf("kdotool search failed: %w", err)
	}
	activeID := ""
	if activeOut, err := exec.Command("kdotool", "getactivewindow").Output(); err == nil {
		activeID = strings.TrimSpace(string(activeOut))
	}

	var windows []Window
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		id := strings.TrimSpace(line)
		if id == "" {
			continue
		}
		clsOut, _ := exec.Command("kdotool", "getwindowclassname", id).Output()
		titleOut, _ := exec.Command("kdotool", "getwindowname", id).Output()
		windows = append(windows, Window{
			ID:      id,
			AppID:   strings.TrimSpace(string(clsOut)),
			Title:   strings.TrimSpace(string(titleOut)),
			Focused: activeID != "" && id == activeID,
		})
	}

	targetID, label, ok := SelectToggleTarget(windows, preferredClient, getPrevWindowID())
	if !ok {
		if label == "not_found" {
			return "", fmt.Errorf("no running Discord/Vesktop window found")
		}
		return label, nil
	}
	if label == "comms" {
		recordFocusedBeforeComms(windows, targetID)
	}

	if !isSafeWindowToken(targetID) {
		return "", fmt.Errorf("invalid kdotool window ID: %q", targetID)
	}
	if err := exec.Command("kdotool", "windowactivate", targetID).Run(); err != nil {
		return "", fmt.Errorf("kdotool windowactivate failed: %w", err)
	}
	return label, nil
}

func toggleCommsXdotool(preferredClient string) (string, error) {
	out, err := exec.Command("xdotool", "search", "--onlyvisible", "--name", ".").Output()
	if err != nil {
		return "", fmt.Errorf("xdotool search failed: %w", err)
	}
	activeID := ""
	if activeOut, err := exec.Command("xdotool", "getactivewindow").Output(); err == nil {
		activeID = strings.TrimSpace(string(activeOut))
	}

	var windows []Window
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		id := strings.TrimSpace(line)
		if id == "" {
			continue
		}
		clsOut, _ := exec.Command("xdotool", "getwindowclassname", id).Output()
		titleOut, _ := exec.Command("xdotool", "getwindowname", id).Output()
		windows = append(windows, Window{
			ID:      id,
			AppID:   strings.TrimSpace(string(clsOut)),
			Title:   strings.TrimSpace(string(titleOut)),
			Focused: activeID != "" && id == activeID,
		})
	}

	targetID, label, ok := SelectToggleTarget(windows, preferredClient, getPrevWindowID())
	if !ok {
		if label == "not_found" {
			return "", fmt.Errorf("no running Discord/Vesktop window found")
		}
		return label, nil
	}
	if label == "comms" {
		recordFocusedBeforeComms(windows, targetID)
	}

	if !isSafeWindowToken(targetID) {
		return "", fmt.Errorf("invalid xdotool window ID: %q", targetID)
	}
	if err := exec.Command("xdotool", "windowactivate", targetID).Run(); err != nil {
		return "", fmt.Errorf("xdotool windowactivate failed: %w", err)
	}
	return label, nil
}

// ShowOSD displays an unobtrusive on-screen indicator for quick actions (mic mute, stealth toggle).
// Uses the native GNOME Shell OSD on GNOME, a pure-Go Wayland wlr-layer-shell OVERLAY surface
// on Niri/Hyprland/Sway/KDE Wayland (visible directly over fullscreen games), and falls back to
// an in-place replaceable Freedesktop notification on X11 or unsupported compositors.
func ShowOSD(title, body, iconName string) {
	showOSDInternal(title, body, iconName, false)
}

// ShowOSDBlocking displays the OSD and waits for the Wayland overlay display duration before
// returning. Use this in short-lived standalone CLI invocations where the process exits immediately.
func ShowOSDBlocking(title, body, iconName string) {
	showOSDInternal(title, body, iconName, true)
}

func showOSDInternal(title, body, iconName string, blocking bool) {
	if isGNOME() && showGNOMEOSD(body, iconName) {
		return
	}
	if showWaylandLayerOSD(body, iconName, blocking) {
		return
	}
	if sendReplaceableNotification(title, body, iconName) == nil {
		return
	}
	if _, err := exec.LookPath("notify-send"); err == nil {
		_ = exec.Command("notify-send", "-t", "1800", "-i", iconName, "--", title, body).Run()
	}
}

func isSafeWindowToken(id string) bool {
	if id == "" || strings.HasPrefix(id, "-") {
		return false
	}
	for _, r := range id {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func showGNOMEOSD(label, iconName string) bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()

	obj := conn.Object("org.gnome.Shell", "/com/geforcenow/WindowTitles")
	var ok bool
	if err := obj.Call("com.geforcenow.WindowTitles.ShowOSD", 0, label, iconName).Store(&ok); err != nil {
		return false
	}
	return ok
}

func sendReplaceableNotification(title, body, iconName string) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	if iconName == "" {
		iconName = "applications-games"
	}

	replaceID := osdNotifyID.Load()
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	var newID uint32
	call := obj.Call(
		"org.freedesktop.Notifications.Notify",
		0,
		"GeForce NOW Presence",
		replaceID,
		iconName,
		title,
		body,
		[]string{},
		map[string]dbus.Variant{
			"transient": dbus.MakeVariant(true),
			"urgency":   dbus.MakeVariant(byte(1)),
		},
		int32(1800),
	)
	if err := call.Store(&newID); err != nil {
		return err
	}
	if newID != 0 {
		osdNotifyID.Store(newID)
	}
	return nil
}
