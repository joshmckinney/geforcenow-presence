package detector

import (
	"bufio"
	"embed"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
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

// Detector detects the GeForce NOW Flatpak process and game being played.
type Detector struct {
	lastMethod       string
	extensionChecked bool
	extensionReady   bool
}

// New creates a new Detector. Ensures the GNOME Shell extension is installed.
func New() *Detector {
	d := &Detector{}
	d.ensureExtension()
	return d
}

func (d *Detector) IsGFNRunning() bool {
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

		// cmdline uses null bytes as separators.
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
		exeBase := filepath.Base(exePath)

		// Check if it's a zygote/helper - they always have --type=... as an argument
		isTypeArgument := false
		for i := 1; i < len(cleanParts); i++ {
			if strings.HasPrefix(cleanParts[i], "--type=") {
				isTypeArgument = true
				break
			}
		}

		// Check for GeForceNOW main process
		// Note: We used to require len(cleanParts) > 1 to avoid "ghost" processes,
		// but it turns out the main launcher itself can sometimes have no arguments.
		isGFNMain := strings.EqualFold(exeBase, gfnProcessName) && !isTypeArgument

		// Check for Flatpak/bwrap wrapper
		cmdStrForWrapper := strings.ToLower(string(cmdline))
		isFlatpakWrapper := strings.Contains(cmdStrForWrapper, "com.nvidia.geforcenow") &&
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

// GetActiveGame detects the currently active game from the GFN window title.
func (d *Detector) GetActiveGame() string {
	if !d.IsGFNRunning() {
		return ""
	}

	title := d.getGFNWindowTitle()
	if title == "" {
		return ""
	}

	if strings.Contains(title, "Application Launch failed") ||
		strings.Contains(title, "Application resource corrupted") {
		log.Printf("⚠️ GFN error detected: %s", title)
		return ""
	}

	return cleanTitle(title)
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
	if lowerClean == "" || lowerClean == "geforce now" || lowerClean == "games" ||
		lowerClean == "geforce now - games" || lowerClean == "geforcenow" || lowerClean == "geforcenow-presence" {
		return ""
	}

	return clean
}

// getGFNWindowTitle tries methods in order of reliability on Wayland.
func (d *Detector) getGFNWindowTitle() string {
	// Method 1: Our GNOME Shell extension D-Bus (Wayland native, most reliable on GNOME)
	if d.extensionReady {
		if title := d.getGFNTitleExtension(); title != "" {
			if d.lastMethod != "extension" {
				log.Println("🔍 Window detection: using GNOME Shell extension D-Bus")
				d.lastMethod = "extension"
			}
			return title
		}
	}

	// Method 2: Niri IPC (Wayland native on Niri)
	if title := d.getGFNTitleNiri(); title != "" {
		if d.lastMethod != "niri" {
			log.Println("🔍 Window detection: using Niri IPC")
			d.lastMethod = "niri"
		}
		return title
	}

	// Method 3: Hyprland IPC (Wayland native on Hyprland)
	if title := d.getGFNTitleHyprland(); title != "" {
		if d.lastMethod != "hyprland" {
			log.Println("🔍 Window detection: using Hyprland IPC")
			d.lastMethod = "hyprland"
		}
		return title
	}

	// Method 4: xprop (XWayland / X11)
	if title := d.getGFNTitleXprop(); title != "" {
		if d.lastMethod != "xprop" {
			log.Println("🔍 Window detection: using xprop")
			d.lastMethod = "xprop"
		}
		return title
	}

	// Method 5: xdotool (X11)
	if title := d.getGFNTitleXdotool(); title != "" {
		if d.lastMethod != "xdotool" {
			log.Println("🔍 Window detection: using xdotool")
			d.lastMethod = "xdotool"
		}
		return title
	}

	// If no method worked and extension wasn't ready, remind user
	if !d.extensionReady && d.lastMethod != "none" {
		if isGNOME() {
			log.Println("⚠️ Cannot detect GFN window title. Please log out and back in to activate the GNOME Shell extension, then restart this program.")
		} else {
			log.Println("⚠️ Cannot detect GFN window title yet (waiting for an active GeForce NOW window).")
		}
		d.lastMethod = "none"
	}

	return ""
}

func isGNOME() bool {
	if os.Getenv("NIRI_SOCKET") != "" || os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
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

// ensureExtension installs and enables the GNOME Shell extension.
func (d *Detector) ensureExtension() {
	// Only relevant on GNOME
	if !isGNOME() {
		return
	}

	extDir := filepath.Join(os.Getenv("HOME"), ".local", "share", "gnome-shell", "extensions", extensionUUID)

	// Check if already installed with correct version
	installed := false
	if _, err := os.Stat(filepath.Join(extDir, "extension.js")); err == nil {
		installed = true
	}

	if !installed {
		log.Println("📦 Installing GNOME Shell extension for window title detection...")
		if err := os.MkdirAll(extDir, 0755); err != nil {
			log.Printf("❌ Failed to create extension directory: %v", err)
			return
		}

		// Copy embedded files
		for _, name := range []string{"extension.js", "metadata.json"} {
			data, err := extensionFiles.ReadFile(name)
			if err != nil {
				log.Printf("❌ Failed to read embedded %s: %v", name, err)
				return
			}
			if err := os.WriteFile(filepath.Join(extDir, name), data, 0644); err != nil {
				log.Printf("❌ Failed to write %s: %v", name, err)
				return
			}
		}

		// Enable the extension
		cmd := exec.Command("gnome-extensions", "enable", extensionUUID)
		if out, err := cmd.CombinedOutput(); err != nil {
			log.Printf("⚠️ gnome-extensions enable: %s (%v)", string(out), err)
		}

		log.Println("✅ Extension installed. It will activate after you log out and back in (or restart GNOME Shell).")
	} else {
		// Make sure it's enabled
		cmd := exec.Command("gnome-extensions", "enable", extensionUUID)
		_, _ = cmd.CombinedOutput() // best effort
	}

	// Test if the extension's D-Bus service is available right now
	d.extensionReady = d.testExtensionDBus()
	if d.extensionReady {
		log.Println("✅ GNOME Shell extension D-Bus is active")
	} else {
		log.Println("⚠️ GNOME Shell extension installed but not yet active (requires session restart)")
	}
	d.extensionChecked = true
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

// getGFNTitleExtension calls our GNOME Shell extension via D-Bus.
func (d *Detector) getGFNTitleExtension() string {
	cmd := exec.Command("gdbus", "call",
		"--session",
		"--dest", "org.gnome.Shell",
		"--object-path", "/com/geforcenow/WindowTitles",
		"--method", "com.geforcenow.WindowTitles.GetGFNTitle",
	)
	out, err := cmd.Output()
	if err != nil {
		// Extension might have been unloaded
		if d.extensionReady {
			d.extensionReady = false
			log.Println("⚠️ GNOME Shell extension D-Bus lost, falling back to other methods")
		}
		return ""
	}

	return parseGDBusStringResult(string(out))
}

// getGFNTitleXprop enumerates all X11/XWayland windows.
func (d *Detector) getGFNTitleXprop() string {
	cmd := exec.Command("xprop", "-root", "_NET_CLIENT_LIST")
	cmd.Env = append(os.Environ(), "DISPLAY=:0")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}

	line := strings.TrimSpace(string(out))
	parts := strings.SplitN(line, "#", 2)
	if len(parts) < 2 {
		return ""
	}

	windowIDs := strings.Split(parts[1], ",")
	for _, wid := range windowIDs {
		wid = strings.TrimSpace(wid)
		if wid == "" {
			continue
		}

		classCmd := exec.Command("xprop", "-id", wid, "WM_CLASS")
		classCmd.Env = append(os.Environ(), "DISPLAY=:0")
		classOut, err := classCmd.Output()
		if err != nil {
			continue
		}

		classStr := strings.ToLower(string(classOut))
		if (!strings.Contains(classStr, "geforce") && !strings.Contains(classStr, "geforcenow")) || strings.Contains(classStr, "geforcenow-presence") {
			continue
		}

		titleCmd := exec.Command("xprop", "-id", wid, "_NET_WM_NAME")
		titleCmd.Env = append(os.Environ(), "DISPLAY=:0")
		titleOut, err := titleCmd.Output()
		if err != nil {
			continue
		}

		title := parseXpropString(string(titleOut))
		if title != "" {
			return title
		}
	}
	return ""
}

// getGFNTitleXdotool uses xdotool (X11/XWayland).
func (d *Detector) getGFNTitleXdotool() string {
	cmd := exec.Command("xdotool", "search", "--class", "geforce")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}

	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		wid := strings.TrimSpace(scanner.Text())
		if wid == "" {
			continue
		}
		nameCmd := exec.Command("xdotool", "getwindowname", wid)
		nameOut, err := nameCmd.Output()
		if err != nil {
			continue
		}
		title := strings.TrimSpace(string(nameOut))
		if title != "" && !strings.Contains(strings.ToLower(title), "geforcenow-presence") {
			return title
		}
	}
	return ""
}

type niriWindow struct {
	Title string `json:"title"`
	AppID string `json:"app_id"`
}

// getGFNTitleNiri uses Niri's IPC CLI (`niri msg -j windows`).
func (d *Detector) getGFNTitleNiri() string {
	socket := os.Getenv("NIRI_SOCKET")
	if socket == "" {
		runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
		if runtimeDir != "" {
			if matches, err := filepath.Glob(filepath.Join(runtimeDir, "niri.*.sock")); err == nil && len(matches) > 0 {
				socket = matches[0]
			}
		}
	}
	if socket == "" {
		return ""
	}

	cmd := exec.Command("niri", "msg", "-j", "windows")
	cmd.Env = append(os.Environ(), "NIRI_SOCKET="+socket)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}

	return parseNiriWindowsJSON(out)
}

func parseNiriWindowsJSON(data []byte) string {
	var windows []niriWindow
	if err := json.Unmarshal(data, &windows); err != nil {
		return ""
	}

	var fallback string
	for _, w := range windows {
		appID := strings.ToLower(w.AppID)
		if (!strings.Contains(appID, "geforce") && !strings.Contains(appID, "geforcenow")) || strings.Contains(appID, "geforcenow-presence") {
			continue
		}
		title := strings.TrimSpace(w.Title)
		if title == "" {
			continue
		}
		if cleanTitle(title) != "" {
			return title
		}
		if fallback == "" {
			fallback = title
		}
	}
	return fallback
}

// getGFNTitleHyprland uses Hyprland's IPC.
func (d *Detector) getGFNTitleHyprland() string {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return ""
	}

	cmd := exec.Command("hyprctl", "clients", "-j")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}

	outStr := string(out)
	if !strings.Contains(strings.ToLower(outStr), "geforce") {
		return ""
	}

	lines := strings.Split(outStr, "\n")
	inGFN := false
	for _, line := range lines {
		lower := strings.ToLower(line)
		if strings.Contains(lower, `"class":`) && (strings.Contains(lower, "geforce") || strings.Contains(lower, "geforcenow")) {
			inGFN = true
		}
		if inGFN && strings.Contains(lower, `"title"`) {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				title := strings.TrimSpace(parts[1])
				title = strings.Trim(title, `",`)
				return title
			}
		}
	}
	return ""
}

// parseGDBusStringResult parses gdbus output like: ('Some Title',)
func parseGDBusStringResult(output string) string {
	output = strings.TrimSpace(output)
	// Format: ('title',)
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
