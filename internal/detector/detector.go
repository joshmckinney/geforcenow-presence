package detector

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const (
	gfnProcessName = "GeForceNOW"
	extensionUUID  = "window-title-server@geforcenow-presence"
)

var (
	trademarkRe = regexp.MustCompile(`[®™]`)
)

//go:embed extension.js metadata.json
var extensionFiles embed.FS

// windowInfo represents a desktop window's class/app_id and title.
type windowInfo struct {
	AppID string `json:"app_id"`
	Title string `json:"title"`
}

// Detector detects the GeForce NOW Flatpak/browser/PWA process and game being played.
type Detector struct {
	mu               sync.RWMutex
	lastMethod       string
	extensionChecked bool
	extensionReady   bool
	detectBrowser    bool
}

// New creates a new Detector. Ensures the GNOME Shell extension is installed.
func New() *Detector {
	d := &Detector{detectBrowser: true}
	d.ensureExtension()
	return d
}

// NewReadOnly creates a Detector for diagnostics without installing or modifying system files.
func NewReadOnly() *Detector {
	d := &Detector{detectBrowser: true}
	if isGNOME() {
		d.extensionReady = d.testExtensionDBus()
		d.extensionChecked = true
	}
	return d
}

// SetDetectBrowser toggles browser/PWA GeForce NOW window detection.
func (d *Detector) SetDetectBrowser(enabled bool) {
	d.mu.Lock()
	d.detectBrowser = enabled
	d.mu.Unlock()
}

// DetectBrowserEnabled returns whether browser/PWA GFN detection is enabled.
func (d *Detector) DetectBrowserEnabled() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.detectBrowser
}

// LastMethod returns the last window detection backend that succeeded (e.g. "niri", "hyprland", "sway", "extension", "kwin", "xprop", "xdotool").
func (d *Detector) LastMethod() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.lastMethod
}

// IsNativeGFNRunning checks /proc for the official GeForce NOW Flatpak or binary.
func (d *Detector) IsNativeGFNRunning() bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}

	for _, entry := range entries {
		if !entry.IsDir() || entry.Name()[0] < '0' || entry.Name()[0] > '9' {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil {
			continue
		}

		// cmdline uses null bytes as separators; Electron may also rewrite argv[0] with spaces.
		parts := strings.Split(string(cmdline), "\x00")
		var cleanParts []string
		for _, p := range parts {
			if p != "" {
				cleanParts = append(cleanParts, p)
			}
		}
		if len(cleanParts) == 0 {
			continue
		}

		exePath := cleanParts[0]
		if idx := strings.Index(exePath, " --"); idx > 0 {
			extraFlags := strings.Fields(exePath[idx+1:])
			exePath = strings.TrimSpace(exePath[:idx])
			cleanParts = append([]string{exePath}, append(extraFlags, cleanParts[1:]...)...)
		}
		exeBase := filepath.Base(exePath)

		// Check if it's a zygote/helper - they always have --type=... as an argument
		isTypeArgument := false
		for i := 1; i < len(cleanParts); i++ {
			if strings.HasPrefix(cleanParts[i], "--type=") {
				isTypeArgument = true
				break
			}
		}

		// Check for official or 3rd-party native GeForce NOW main process
		exeBaseLower := strings.ToLower(exeBase)
		isGFNMain := !isTypeArgument && (strings.EqualFold(exeBase, gfnProcessName) ||
			exeBaseLower == "geforcenow-electron" ||
			exeBaseLower == "geforce-infinity")

		// Check for Flatpak/bwrap wrapper
		cmdStrForWrapper := strings.ToLower(string(cmdline))
		isFlatpakWrapper := (strings.Contains(cmdStrForWrapper, "com.nvidia.geforcenow") ||
			strings.Contains(cmdStrForWrapper, "io.github.hmlendea.geforcenow-electron")) &&
			(strings.Contains(exeBase, "flatpak") || strings.Contains(exeBase, "bwrap")) &&
			!strings.Contains(strings.ToLower(exeBase), "spawn")

		// Exclusions:
		// 1. This application itself
		// 2. The dummy process launcher directory
		if isGFNMain || isFlatpakWrapper {
			if strings.Contains(cmdStrForWrapper, "geforcenow-presence") ||
				strings.Contains(cmdStrForWrapper, "geforcenow-presence-dummies") {
				continue
			}
			return true
		}
	}
	return false
}

// IsGFNRunning returns true if the native GeForce NOW app is running, or (when enabled)
// a browser/PWA GeForce NOW window is open.
func (d *Detector) IsGFNRunning() bool {
	if d.IsNativeGFNRunning() {
		return true
	}
	if d.DetectBrowserEnabled() {
		_, found := d.detectGFNWindow()
		return found
	}
	return false
}

// DetectState performs a single-pass check returning whether GFN is running and the active game name.
func (d *Detector) DetectState() (running bool, game string) {
	nativeRunning := d.IsNativeGFNRunning()
	detectBrowser := d.DetectBrowserEnabled()
	if !nativeRunning && !detectBrowser {
		return false, ""
	}

	title, found := d.detectGFNWindow()
	if !nativeRunning && !found {
		return false, ""
	}

	if title == "" {
		return true, ""
	}

	if strings.Contains(title, "Application Launch failed") ||
		strings.Contains(title, "Application resource corrupted") {
		log.Printf("Warning: GFN error detected: %s", title)
		return true, ""
	}

	return true, cleanTitle(title)
}

// GetActiveGame detects the currently active game from the GFN window title.
func (d *Detector) GetActiveGame() string {
	_, game := d.DetectState()
	return game
}

var localizedGFNSuffixes = []string{
	" auf", // German
	" sur", // French
	" via", // English/Generic
	" on",  // English
	" en",  // Spanish/French
	" in",  // English/German/Italian/Dutch
	" no",  // Portuguese
	" em",  // Portuguese
	" su",  // Italian
	" op",  // Dutch
	" på",  // Swedish
	" na",  // Polish
	" w",   // Polish
	" на",  // Russian/Ukrainian
	" в",   // Russian/Ukrainian
	" -",
	" –",
	" —",
	" |",
	" :",
	" ·",
	" •",
	"—",
	"–",
	"|",
}

var localizedGFNPrefixes = []string{
	"で",
	"에서",
	"'da",
	"’da",
	"上玩",
	"上",
}

var browserAppIDHints = []string{
	"chrome",
	"chromium",
	"brave",
	"msedge",
	"microsoft-edge",
	"firefox",
	"librewolf",
	"zen",
	"vivaldi",
	"opera",
	"thorium",
	"floorp",
	"waterfox",
}

var browserTitleSuffixes = []string{
	" - google chrome",
	" — google chrome",
	" - chromium",
	" — chromium",
	" - brave",
	" — brave",
	" - microsoft edge",
	" — microsoft edge",
	" - microsoft\u200b edge",
	" — mozilla firefox",
	" - mozilla firefox",
	" — firefox",
	" - firefox",
	" — librewolf",
	" - librewolf",
	" — zen browser",
	" - zen browser",
	" - vivaldi",
	" — vivaldi",
	" - opera",
	" — opera",
	" - thorium",
	" — floorp",
	" - floorp",
	" — waterfox",
	" - waterfox",
}

func trimSuffixFold(s, suffix string) (string, bool) {
	sr := []rune(s)
	sufr := []rune(suffix)
	if len(sr) < len(sufr) {
		return s, false
	}
	tail := string(sr[len(sr)-len(sufr):])
	if strings.EqualFold(tail, suffix) {
		return string(sr[:len(sr)-len(sufr)]), true
	}
	return s, false
}

func trimPrefixFold(s, prefix string) (string, bool) {
	sr := []rune(s)
	prer := []rune(prefix)
	if len(sr) < len(prer) {
		return s, false
	}
	head := string(sr[:len(prer)])
	if strings.EqualFold(head, prefix) {
		return string(sr[len(prer):]), true
	}
	return s, false
}

func isNativeGFNAppID(appID string) bool {
	lower := strings.ToLower(appID)
	if strings.Contains(lower, "geforcenow-presence") {
		return false
	}
	return strings.Contains(lower, "geforce") || strings.Contains(lower, "geforcenow")
}

func isBrowserAppID(appID string) bool {
	lower := strings.ToLower(appID)
	if strings.Contains(lower, "geforcenow-presence") {
		return false
	}
	for _, hint := range browserAppIDHints {
		if strings.Contains(lower, hint) {
			return true
		}
	}
	return false
}

func isGFNPWAAppID(appID string) bool {
	lower := strings.ToLower(appID)
	return strings.Contains(lower, "play.geforcenow.com")
}

func stripBrowserSuffix(title string) string {
	clean := strings.TrimSpace(title)
	// Strip Chromium/Edge profile suffixes like " - Google Chrome (Work)" or " - Brave"
	for _, suffix := range browserTitleSuffixes {
		if trimmed, ok := trimSuffixFold(clean, suffix); ok {
			return strings.TrimSpace(trimmed)
		}
	}
	// Handle Chrome/Edge "and N more pages - Profile - Microsoft Edge" or trailing browser name after " - "
	lower := strings.ToLower(clean)
	for _, marker := range []string{" - google chrome", " - microsoft edge", " - brave", " - chromium", " - vivaldi", " — mozilla firefox"} {
		if idx := strings.LastIndex(lower, marker); idx > 0 {
			candidate := strings.TrimSpace(clean[:idx])
			// Strip optional Edge " and N more pages - Profile" suffix
			if strings.Contains(strings.ToLower(candidate), "geforce now") {
				return candidate
			}
		}
	}
	return clean
}

// extractBrowserGFNTitle checks whether a browser or PWA window is an active GeForce NOW session.
// Returns the normalized title (suitable for cleanTitle) and true if the window is GFN.
func extractBrowserGFNTitle(appID, title string) (string, bool) {
	if strings.Contains(strings.ToLower(appID), "geforcenow-presence") ||
		strings.Contains(strings.ToLower(title), "geforcenow-presence") {
		return "", false
	}

	isPWA := isGFNPWAAppID(appID)
	if !isPWA && !isBrowserAppID(appID) {
		return "", false
	}

	stripped := stripBrowserSuffix(title)
	if isPWA {
		return stripped, true
	}

	lower := strings.ToLower(stripped)
	if !strings.Contains(lower, "geforce now") {
		return "", false
	}

	// Exact GFN lobby tab (e.g. "GeForce NOW", "NVIDIA GeForce NOW")
	if lower == "geforce now" || lower == "nvidia geforce now" || lower == "geforce now - games" {
		return stripped, true
	}

	// Strict match: must end with "<prep/sep> GeForce NOW" OR start with "GeForce NOW<CJK/TR prefix>"
	// so unrelated tabs like "GeForce NOW review - Reddit" or "GitHub - geforcenow-presence" are rejected.
	if strings.HasSuffix(lower, "geforce now") {
		before := strings.TrimSpace(stripped[:len(stripped)-len("geforce now")])
		if before == "" {
			return stripped, true
		}
		for _, suffix := range localizedGFNSuffixes {
			if _, ok := trimSuffixFold(before, suffix); ok {
				return stripped, true
			}
		}
		return "", false
	}

	if strings.HasPrefix(lower, "geforce now") {
		rest := strings.TrimSpace(stripped[len("geforce now"):])
		for _, prefix := range localizedGFNPrefixes {
			if _, ok := trimPrefixFold(rest, prefix); ok {
				return stripped, true
			}
		}
	}

	return "", false
}

// selectGFNWindow picks the best GeForce NOW window across native Flatpak and browser/PWA windows.
// Returns (title, found). An active game window is preferred over a lobby window.
func selectGFNWindow(windows []windowInfo, detectBrowser bool) (string, bool) {
	var nativeLobby string
	var nativeFound bool
	var browserGame string
	var browserLobby string
	var browserFound bool

	for _, w := range windows {
		title := strings.TrimSpace(w.Title)

		if isNativeGFNAppID(w.AppID) {
			nativeFound = true
			if title != "" && cleanTitle(title) != "" {
				return title, true
			}
			if nativeLobby == "" && title != "" {
				nativeLobby = title
			}
			continue
		}

		if detectBrowser {
			if normalized, ok := extractBrowserGFNTitle(w.AppID, title); ok {
				browserFound = true
				if normalized != "" && cleanTitle(normalized) != "" {
					if browserGame == "" {
						browserGame = normalized
					}
				} else if browserLobby == "" {
					browserLobby = normalized
				}
			}
		}
	}

	if browserGame != "" {
		return browserGame, true
	}
	if nativeFound {
		return nativeLobby, true
	}
	if browserFound {
		return browserLobby, true
	}
	return "", false
}

func cleanTitle(title string) string {
	clean := strings.TrimSpace(title)

	// Find "GeForce NOW" in the title and strip the GFN wrapper and localized prepositions.
	lower := strings.ToLower(clean)
	gfnIdx := strings.Index(lower, "geforce now")
	if gfnIdx > 0 {
		// Take everything before "GeForce NOW"
		clean = strings.TrimSpace(clean[:gfnIdx])

		// Strip trailing localized prepositions and separators: " on", " auf", " sur", " -", etc.
		for _, suffix := range localizedGFNSuffixes {
			if trimmed, ok := trimSuffixFold(clean, suffix); ok {
				clean = trimmed
				break
			}
		}

		// Strip parenthetical tags like "- W2 " at the end
		if idx := strings.LastIndex(clean, " - "); idx > 0 {
			// Check if what follows looks like a tag (e.g., "W2", "S1")
			after := strings.TrimSpace(clean[idx+3:])
			if len(after) <= 4 {
				clean = clean[:idx]
			}
		}
	} else if gfnIdx == 0 {
		// Handle localized titles where "GeForce NOW" precedes the game name (e.g. JA/KO/TR/ZH).
		rest := strings.TrimSpace(clean[len("geforce now"):])
		for _, prefix := range localizedGFNPrefixes {
			if after, ok := trimPrefixFold(rest, prefix); ok {
				clean = strings.TrimSpace(after)
				break
			}
		}
	}

	// Strip trademark symbols
	clean = trademarkRe.ReplaceAllString(clean, "")
	clean = strings.TrimSpace(clean)

	// Ignore generic titles
	lowerClean := strings.ToLower(clean)
	if lowerClean == "" || lowerClean == "geforce now" || lowerClean == "nvidia geforce now" ||
		lowerClean == "nvidia" || lowerClean == "games" ||
		lowerClean == "geforce now - games" || lowerClean == "geforcenow" || lowerClean == "geforcenow-presence" {
		return ""
	}

	return clean
}

func (d *Detector) setMethod(method, logMsg string) {
	d.mu.Lock()
	changed := d.lastMethod != method
	d.lastMethod = method
	d.mu.Unlock()
	if changed && logMsg != "" {
		log.Println(logMsg)
	}
}

// detectGFNWindow tries compositor backends in order of reliability on Wayland/X11.
func (d *Detector) detectGFNWindow() (string, bool) {
	detectBrowser := d.DetectBrowserEnabled()

	// Method 1: GNOME Shell extension D-Bus (Wayland native on GNOME)
	d.mu.RLock()
	extReady := d.extensionReady
	d.mu.RUnlock()
	if extReady {
		if windows, ok := d.getWindowsExtension(); ok {
			if title, found := selectGFNWindow(windows, detectBrowser); found {
				d.setMethod("extension", "Window detection: using GNOME Shell extension D-Bus")
				return title, true
			}
		}
	}

	// Method 2: Niri IPC (Wayland native on Niri)
	if windows, ok := d.getWindowsNiri(); ok {
		if title, found := selectGFNWindow(windows, detectBrowser); found {
			d.setMethod("niri", "Window detection: using Niri IPC")
			return title, true
		}
	}

	// Method 3: Hyprland IPC (Wayland native on Hyprland)
	if windows, ok := d.getWindowsHyprland(); ok {
		if title, found := selectGFNWindow(windows, detectBrowser); found {
			d.setMethod("hyprland", "Window detection: using Hyprland IPC")
			return title, true
		}
	}

	// Method 4: Sway IPC (Wayland native on Sway)
	if windows, ok := d.getWindowsSway(); ok {
		if title, found := selectGFNWindow(windows, detectBrowser); found {
			d.setMethod("sway", "Window detection: using Sway IPC")
			return title, true
		}
	}

	// Method 5: KDE Plasma KWin Wayland via kdotool
	if windows, ok := d.getWindowsKWin(); ok {
		if title, found := selectGFNWindow(windows, detectBrowser); found {
			d.setMethod("kwin", "Window detection: using KDE KWin (kdotool)")
			return title, true
		}
	}

	// Method 6: xprop (XWayland / X11)
	if windows, ok := d.getWindowsXprop(); ok {
		if title, found := selectGFNWindow(windows, detectBrowser); found {
			d.setMethod("xprop", "Window detection: using xprop")
			return title, true
		}
	}

	// Method 7: xdotool (X11)
	if windows, ok := d.getWindowsXdotool(); ok {
		if title, found := selectGFNWindow(windows, detectBrowser); found {
			d.setMethod("xdotool", "Window detection: using xdotool")
			return title, true
		}
	}

	// If no method worked and extension wasn't ready, remind user once
	d.mu.RLock()
	last := d.lastMethod
	extReady = d.extensionReady
	d.mu.RUnlock()
	if !extReady && last != "none" && d.IsNativeGFNRunning() {
		if isGNOME() {
			d.setMethod("none", "Warning: Cannot detect GFN window title. Please log out and back in to activate the GNOME Shell extension, then restart this program.")
		} else {
			d.setMethod("none", "Warning: Cannot detect GFN window title yet (waiting for an active GeForce NOW window).")
		}
	}

	return "", false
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

// ensureExtension installs or updates and enables the GNOME Shell extension.
func (d *Detector) ensureExtension() {
	if !isGNOME() {
		return
	}

	extDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "gnome-shell", "extensions", extensionUUID)

	needsInstall := false
	for _, name := range []string{"extension.js", "metadata.json"} {
		embeddedData, err := extensionFiles.ReadFile(name)
		if err != nil {
			log.Printf("Failed to read embedded %s: %v", name, err)
			return
		}
		existingData, err := os.ReadFile(filepath.Join(extDir, name))
		if err != nil || !bytes.Equal(existingData, embeddedData) {
			needsInstall = true
			break
		}
	}

	if needsInstall {
		log.Println("Installing/updating GNOME Shell extension for window title detection...")
		if err := os.MkdirAll(extDir, 0755); err != nil {
			log.Printf("Failed to create extension directory: %v", err)
			return
		}

		for _, name := range []string{"extension.js", "metadata.json"} {
			data, err := extensionFiles.ReadFile(name)
			if err != nil {
				log.Printf("Failed to read embedded %s: %v", name, err)
				return
			}
			if err := os.WriteFile(filepath.Join(extDir, name), data, 0644); err != nil {
				log.Printf("Failed to write %s: %v", name, err)
				return
			}
		}

		cmd := exec.Command("gnome-extensions", "enable", extensionUUID)
		if out, err := cmd.CombinedOutput(); err != nil {
			log.Printf("Warning: gnome-extensions enable: %s (%v)", string(out), err)
		}

		log.Println("Extension installed. It will activate after you log out and back in (or restart GNOME Shell).")
	} else {
		cmd := exec.Command("gnome-extensions", "enable", extensionUUID)
		_, _ = cmd.CombinedOutput()
	}

	ready := d.testExtensionDBus()
	d.mu.Lock()
	d.extensionReady = ready
	d.extensionChecked = true
	d.mu.Unlock()
	if ready {
		log.Println("GNOME Shell extension D-Bus is active")
	} else {
		log.Println("Warning: GNOME Shell extension installed but not yet active (requires session restart)")
	}
}

// testExtensionDBus checks if our extension's D-Bus service responds.
func (d *Detector) testExtensionDBus() bool {
	cmd := exec.Command("gdbus", "call",
		"--session",
		"--dest", "org.gnome.Shell",
		"--object-path", "/com/geforcenow/WindowTitles",
		"--method", "com.geforcenow.WindowTitles.GetGFNTitle",
	)
	_, err := cmd.Output()
	return err == nil
}

// getWindowsExtension calls our GNOME Shell extension via D-Bus.
// Prefers GetWindowTitles (supports browser/PWA), falling back to legacy GetGFNTitle.
func (d *Detector) getWindowsExtension() ([]windowInfo, bool) {
	cmd := exec.Command("gdbus", "call",
		"--session",
		"--dest", "org.gnome.Shell",
		"--object-path", "/com/geforcenow/WindowTitles",
		"--method", "com.geforcenow.WindowTitles.GetWindowTitles",
	)
	if out, err := cmd.Output(); err == nil {
		jsonStr := parseGDBusStringResult(string(out))
		var windows []windowInfo
		if err := json.Unmarshal([]byte(jsonStr), &windows); err == nil {
			return windows, true
		}
	}

	// Fallback to legacy GetGFNTitle (for sessions that haven't reloaded the updated extension yet)
	legacyCmd := exec.Command("gdbus", "call",
		"--session",
		"--dest", "org.gnome.Shell",
		"--object-path", "/com/geforcenow/WindowTitles",
		"--method", "com.geforcenow.WindowTitles.GetGFNTitle",
	)
	out, err := legacyCmd.Output()
	if err != nil {
		d.mu.Lock()
		wasReady := d.extensionReady
		d.extensionReady = false
		d.mu.Unlock()
		if wasReady {
			log.Println("Warning: GNOME Shell extension D-Bus lost, falling back to other methods")
		}
		return nil, false
	}

	title := parseGDBusStringResult(string(out))
	if title == "" {
		return nil, true
	}
	return []windowInfo{{AppID: "GeForceNOW", Title: title}}, true
}

func x11Env() []string {
	env := os.Environ()
	if os.Getenv("DISPLAY") == "" {
		env = append(env, "DISPLAY=:0")
	}
	return env
}

// getWindowsXprop enumerates X11/XWayland windows.
func (d *Detector) getWindowsXprop() ([]windowInfo, bool) {
	env := x11Env()
	cmd := exec.Command("xprop", "-root", "_NET_CLIENT_LIST")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}

	line := strings.TrimSpace(string(out))
	parts := strings.SplitN(line, "#", 2)
	if len(parts) < 2 {
		return nil, false
	}

	detectBrowser := d.DetectBrowserEnabled()
	var windows []windowInfo
	windowIDs := strings.Split(parts[1], ",")
	for _, wid := range windowIDs {
		wid = strings.TrimSpace(wid)
		if wid == "" {
			continue
		}

		classCmd := exec.Command("xprop", "-id", wid, "WM_CLASS")
		classCmd.Env = env
		classOut, err := classCmd.Output()
		if err != nil {
			continue
		}

		classStr := string(classOut)
		if !isNativeGFNAppID(classStr) && (!detectBrowser || (!isBrowserAppID(classStr) && !isGFNPWAAppID(classStr))) {
			continue
		}

		titleCmd := exec.Command("xprop", "-id", wid, "_NET_WM_NAME")
		titleCmd.Env = env
		titleOut, err := titleCmd.Output()
		if err != nil {
			continue
		}

		title := parseXpropString(string(titleOut))
		windows = append(windows, windowInfo{AppID: classStr, Title: title})
	}
	return windows, true
}

// getWindowsXdotool uses xdotool (X11/XWayland).
func (d *Detector) getWindowsXdotool() ([]windowInfo, bool) {
	if _, err := exec.LookPath("xdotool"); err != nil {
		return nil, false
	}

	var windows []windowInfo
	env := x11Env()

	searchClasses := []string{"geforce"}
	if d.DetectBrowserEnabled() {
		searchClasses = append(searchClasses, "play.geforcenow.com", "chrome", "chromium", "brave", "edge", "firefox", "vivaldi")
	}

	seen := make(map[string]bool)
	for _, cls := range searchClasses {
		cmd := exec.Command("xdotool", "search", "--class", cls)
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(strings.NewReader(string(out)))
		for scanner.Scan() {
			wid := strings.TrimSpace(scanner.Text())
			if wid == "" || seen[wid] {
				continue
			}
			seen[wid] = true

			nameCmd := exec.Command("xdotool", "getwindowname", wid)
			nameCmd.Env = env
			nameOut, err := nameCmd.Output()
			if err != nil {
				continue
			}
			title := strings.TrimSpace(string(nameOut))
			if title != "" {
				windows = append(windows, windowInfo{AppID: cls, Title: title})
			}
		}
	}
	return windows, true
}

// getWindowsKWin queries KDE Plasma KWin on Wayland via kdotool if available.
func (d *Detector) getWindowsKWin() ([]windowInfo, bool) {
	if _, err := exec.LookPath("kdotool"); err != nil {
		return nil, false
	}

	queries := []struct {
		flag  string
		query string
		appID string
	}{
		{"--class", "geforce", "GeForceNOW"},
	}
	if d.DetectBrowserEnabled() {
		queries = append(queries,
			struct{ flag, query, appID string }{"--class", "play.geforcenow.com", "play.geforcenow.com"},
			struct{ flag, query, appID string }{"--name", "GeForce NOW", "chromium"},
		)
	}

	seen := make(map[string]bool)
	var windows []windowInfo
	for _, q := range queries {
		cmd := exec.Command("kdotool", "search", q.flag, q.query)
		out, err := cmd.Output()
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(strings.NewReader(string(out)))
		for scanner.Scan() {
			wid := strings.TrimSpace(scanner.Text())
			if wid == "" || seen[wid] {
				continue
			}
			seen[wid] = true

			nameOut, err := exec.Command("kdotool", "getwindowname", wid).Output()
			if err != nil {
				continue
			}
			appID := q.appID
			if clsOut, err := exec.Command("kdotool", "getwindowclassname", wid).Output(); err == nil {
				if c := strings.TrimSpace(string(clsOut)); c != "" {
					appID = c
				}
			}
			windows = append(windows, windowInfo{
				AppID: appID,
				Title: strings.TrimSpace(string(nameOut)),
			})
		}
	}
	return windows, true
}

func findNiriSocket() string {
	socket := os.Getenv("NIRI_SOCKET")
	if socket != "" {
		return socket
	}
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir != "" {
		if matches, err := filepath.Glob(filepath.Join(runtimeDir, "niri.*.sock")); err == nil && len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

// getWindowsNiri uses Niri's IPC CLI (`niri msg -j windows`).
func (d *Detector) getWindowsNiri() ([]windowInfo, bool) {
	socket := findNiriSocket()
	if socket == "" {
		return nil, false
	}

	cmd := exec.Command("niri", "msg", "-j", "windows")
	cmd.Env = append(os.Environ(), "NIRI_SOCKET="+socket)
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}

	windows, err := decodeNiriWindowsJSON(out)
	if err != nil {
		return nil, false
	}
	return windows, true
}

func decodeNiriWindowsJSON(data []byte) ([]windowInfo, error) {
	var windows []windowInfo
	if err := json.Unmarshal(data, &windows); err != nil {
		return nil, err
	}
	return windows, nil
}

func parseNiriWindowsJSON(data []byte) string {
	windows, err := decodeNiriWindowsJSON(data)
	if err != nil {
		return ""
	}
	title, _ := selectGFNWindow(windows, false)
	return title
}

type hyprClient struct {
	Class        string `json:"class"`
	InitialClass string `json:"initialClass"`
	Title        string `json:"title"`
}

// getWindowsHyprland uses Hyprland's IPC (`hyprctl clients -j`).
func (d *Detector) getWindowsHyprland() ([]windowInfo, bool) {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return nil, false
	}

	cmd := exec.Command("hyprctl", "clients", "-j")
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}

	windows, err := decodeHyprlandClientsJSON(out)
	if err != nil {
		return nil, false
	}
	return windows, true
}

func decodeHyprlandClientsJSON(data []byte) ([]windowInfo, error) {
	var clients []hyprClient
	if err := json.Unmarshal(data, &clients); err != nil {
		return nil, err
	}
	windows := make([]windowInfo, 0, len(clients))
	for _, c := range clients {
		appID := c.Class
		if appID == "" {
			appID = c.InitialClass
		}
		windows = append(windows, windowInfo{
			AppID: appID,
			Title: c.Title,
		})
	}
	return windows, nil
}

type swayNode struct {
	Name             string `json:"name"`
	AppID            string `json:"app_id"`
	WindowProperties *struct {
		Class    string `json:"class"`
		Instance string `json:"instance"`
	} `json:"window_properties"`
	Nodes         []swayNode `json:"nodes"`
	FloatingNodes []swayNode `json:"floating_nodes"`
}

// getWindowsSway uses Sway's IPC (`swaymsg -t get_tree`).
func (d *Detector) getWindowsSway() ([]windowInfo, bool) {
	if os.Getenv("SWAYSOCK") == "" {
		return nil, false
	}

	cmd := exec.Command("swaymsg", "-t", "get_tree")
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}

	windows, err := decodeSwayTreeJSON(out)
	if err != nil {
		return nil, false
	}
	return windows, true
}

func decodeSwayTreeJSON(data []byte) ([]windowInfo, error) {
	var root swayNode
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	var windows []windowInfo
	var walk func(n swayNode)
	walk = func(n swayNode) {
		appID := n.AppID
		if appID == "" && n.WindowProperties != nil {
			if n.WindowProperties.Class != "" {
				appID = n.WindowProperties.Class
			} else {
				appID = n.WindowProperties.Instance
			}
		}
		if appID != "" && n.Name != "" {
			windows = append(windows, windowInfo{AppID: appID, Title: n.Name})
		}
		for _, child := range n.Nodes {
			walk(child)
		}
		for _, child := range n.FloatingNodes {
			walk(child)
		}
	}
	walk(root)
	return windows, nil
}

// parseGDBusStringResult parses gdbus output like: ('Some Title',)
func parseGDBusStringResult(output string) string {
	output = strings.TrimSpace(output)
	start := strings.Index(output, "'")
	if start < 0 {
		return ""
	}
	end := strings.LastIndex(output, "'")
	if end <= start {
		return ""
	}
	title := output[start+1 : end]
	title = strings.ReplaceAll(title, "\\'", "'")
	return strings.TrimSpace(title)
}

// parseXpropString extracts string from: _NET_WM_NAME(UTF8_STRING) = "title"
func parseXpropString(output string) string {
	idx := strings.Index(output, "= \"")
	if idx < 0 {
		return ""
	}
	rest := output[idx+3:]
	endIdx := strings.LastIndex(rest, "\"")
	if endIdx < 0 {
		return ""
	}
	return rest[:endIdx]
}
