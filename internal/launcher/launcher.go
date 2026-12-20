package launcher

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	gfnFlatpakID         = "com.nvidia.geforcenow"
	gfnElectronFlatpakID = "io.github.hmlendea.geforcenow-electron"
	gfnWebURL            = "https://play.geforcenow.com"
)

var discordBinaryNames = map[string]bool{
	"discord":            true,
	"discordcanary":      true,
	"discord-canary":     true,
	"discordptb":         true,
	"discord-ptb":        true,
	"discorddevelopment": true,
	"vesktop":            true,
	"vesktop.bin":        true,
	"equibop":            true,
	"equibop.bin":        true,
	"legcord":            true,
	"armcord":            true,
	"webcord":            true,
	"dorion":             true,
}

var discordFlatpakIDs = []string{
	"dev.vencord.vesktop",
	"com.discordapp.discord",
	"com.discordapp.discordcanary",
	"com.discordapp.discordptb",
	"io.github.equicord.equibop",
	"com.legcord.legcord",
	"xyz.armcord.armcord",
	"io.github.spacingbat3.webcord",
}

var electronClientHints = []string{
	"/vesktop",
	"/discord",
	"/equibop",
	"/legcord",
	"/armcord",
	"/webcord",
}

var pwaBrowserBins = []string{
	"google-chrome",
	"google-chrome-stable",
	"chromium",
	"chromium-browser",
	"brave",
	"brave-browser",
	"microsoft-edge",
	"microsoft-edge-stable",
	"vivaldi",
	"vivaldi-stable",
}

type discordClientSpec struct {
	id         string
	label      string
	binNames   []string
	binPaths   []string
	flatpakIDs []string
}

var discordClients = []discordClientSpec{
	{
		id:         "vesktop",
		label:      "Vesktop",
		binNames:   []string{"vesktop"},
		binPaths:   []string{"/usr/bin/vesktop", "/usr/local/bin/vesktop"},
		flatpakIDs: []string{"dev.vencord.Vesktop"},
	},
	{
		id:         "discord",
		label:      "Discord",
		binNames:   []string{"Discord", "discord", "discord-canary", "discord-ptb"},
		binPaths:   []string{"/usr/bin/Discord", "/usr/bin/discord", "/usr/local/bin/discord"},
		flatpakIDs: []string{"com.discordapp.Discord", "com.discordapp.DiscordCanary", "com.discordapp.DiscordPTB"},
	},
	{
		id:         "equibop",
		label:      "Equibop",
		binNames:   []string{"equibop"},
		binPaths:   []string{"/usr/bin/equibop", "/usr/local/bin/equibop"},
		flatpakIDs: []string{"io.github.equicord.equibop"},
	},
	{
		id:         "legcord",
		label:      "Legcord",
		binNames:   []string{"legcord"},
		binPaths:   []string{"/usr/bin/legcord", "/usr/local/bin/legcord"},
		flatpakIDs: []string{"com.legcord.Legcord"},
	},
	{
		id:         "armcord",
		label:      "ArmCord",
		binNames:   []string{"armcord"},
		binPaths:   []string{"/usr/bin/armcord", "/usr/local/bin/armcord"},
		flatpakIDs: []string{"xyz.armcord.ArmCord"},
	},
	{
		id:         "webcord",
		label:      "WebCord",
		binNames:   []string{"webcord"},
		binPaths:   []string{"/usr/bin/webcord", "/usr/local/bin/webcord"},
		flatpakIDs: []string{"io.github.spacingbat3.webcord"},
	},
	{
		id:         "dorion",
		label:      "Dorion",
		binNames:   []string{"dorion"},
		binPaths:   []string{"/usr/bin/dorion", "/usr/local/bin/dorion"},
		flatpakIDs: nil,
	},
}

func parseProcCmdline(raw []byte) (exeBase string, cmdlineStr string, isHelper bool, ok bool) {
	parts := strings.Split(string(raw), "\x00")
	var cleanParts []string
	for _, p := range parts {
		if p != "" {
			cleanParts = append(cleanParts, p)
		}
	}
	if len(cleanParts) == 0 {
		return "", "", false, false
	}

	// Chromium/Electron sometimes rewrites argv[0] in place with spaces instead of NUL bytes
	// (e.g. "/app/bin/vesktop/vesktop.bin --enable-speech-dispatcher\0").
	exeToken := cleanParts[0]
	if idx := strings.Index(exeToken, " --"); idx > 0 {
		extraFlags := strings.Fields(exeToken[idx+1:])
		exeToken = strings.TrimSpace(exeToken[:idx])
		cleanParts = append([]string{exeToken}, append(extraFlags, cleanParts[1:]...)...)
	}

	exeBase = strings.ToLower(filepath.Base(exeToken))
	cmdlineStr = strings.ToLower(strings.Join(cleanParts, " "))

	for i := 1; i < len(cleanParts); i++ {
		if strings.HasPrefix(cleanParts[i], "--type=") {
			isHelper = true
			break
		}
	}

	return exeBase, cmdlineStr, isHelper, true
}

func matchesDiscordProcess(exeBase, cmdlineStr string, isHelper bool) bool {
	if strings.Contains(cmdlineStr, "geforcenow-presence") ||
		strings.Contains(cmdlineStr, "geforcenow-presence-dummies") {
		return false
	}

	// Native binary match (ignoring Electron helper processes)
	if !isHelper && discordBinaryNames[exeBase] {
		return true
	}

	// Electron wrapper (e.g. distro packages running `/usr/bin/electron /usr/lib/vesktop/app.asar`)
	if !isHelper && (exeBase == "electron" || strings.HasPrefix(exeBase, "electron")) {
		for _, hint := range electronClientHints {
			if strings.Contains(cmdlineStr, hint) {
				return true
			}
		}
	}

	// Flatpak / bwrap wrapper match
	if (strings.Contains(exeBase, "flatpak") || strings.Contains(exeBase, "bwrap")) &&
		!strings.Contains(exeBase, "spawn") {
		for _, appID := range discordFlatpakIDs {
			if strings.Contains(cmdlineStr, appID) {
				return true
			}
		}
	}

	return false
}

// IsDiscordRunning returns true if Discord or a compatible client (Vesktop, Equibop, etc.) is running.
func IsDiscordRunning() bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}

	selfPID := strconv.Itoa(os.Getpid())

	for _, entry := range entries {
		if !entry.IsDir() || entry.Name()[0] < '0' || entry.Name()[0] > '9' || entry.Name() == selfPID {
			continue
		}

		cmdline, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil {
			continue
		}

		exeBase, cmdlineStr, isHelper, ok := parseProcCmdline(cmdline)
		if !ok {
			continue
		}

		if matchesDiscordProcess(exeBase, cmdlineStr, isHelper) {
			return true
		}
	}
	return false
}

func IsProcessRunning(nameSubstr string) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}

	nameL := strings.ToLower(nameSubstr)

	for _, entry := range entries {
		if !entry.IsDir() || entry.Name()[0] < '0' || entry.Name()[0] > '9' {
			continue
		}

		cmdline, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil {
			continue
		}

		exeBase, cmdlineStr, isHelper, ok := parseProcCmdline(cmdline)
		if !ok {
			continue
		}

		var matches bool
		if nameL == "geforcenow" {
			matches = (!isHelper && (exeBase == "geforcenow" || exeBase == "geforcenow-electron" || exeBase == "geforce-infinity")) ||
				((strings.Contains(cmdlineStr, "com.nvidia.geforcenow") || strings.Contains(cmdlineStr, gfnElectronFlatpakID)) &&
					(strings.Contains(exeBase, "flatpak") || strings.Contains(exeBase, "bwrap")) &&
					!strings.Contains(exeBase, "spawn"))
		} else {
			matches = strings.Contains(exeBase, nameL) || strings.Contains(cmdlineStr, nameL)
		}

		if matches &&
			!strings.Contains(cmdlineStr, "geforcenow-presence") &&
			!strings.Contains(cmdlineStr, "geforcenow-presence-dummies") {
			return true
		}
	}
	return false
}

// LaunchGFN starts GeForce NOW using the configured target ("auto", "flatpak", "browser",
// "pwa", "geforcenow-electron") or an optional custom command override.
func LaunchGFN(opts ...string) bool {
	if IsProcessRunning("GeForceNOW") {
		log.Println("GeForce NOW is already running (launch skipped)")
		return true
	}

	clientPref := "auto"
	customCmd := ""
	if len(opts) > 0 && strings.TrimSpace(opts[0]) != "" {
		clientPref = strings.ToLower(strings.TrimSpace(opts[0]))
	}
	if len(opts) > 1 {
		customCmd = strings.TrimSpace(opts[1])
	}

	if customCmd != "" {
		return launchCustomCommand("GeForce NOW", customCmd)
	}

	switch clientPref {
	case "flatpak":
		return launchFlatpakApp("GeForce NOW", gfnFlatpakID)
	case "geforcenow-electron":
		return launchGFNElectron()
	case "pwa":
		if launchGFNPWA() {
			return true
		}
		log.Println("Warning: No Chromium-based browser found for PWA mode, falling back to default browser...")
		return launchGFNBrowser()
	case "browser":
		return launchGFNBrowser()
	default: // "auto"
		if _, err := exec.LookPath("flatpak"); err == nil && isFlatpakInstalled(gfnFlatpakID) {
			return launchFlatpakApp("GeForce NOW", gfnFlatpakID)
		}
		if launchGFNElectron() {
			return true
		}
		if launchGFNPWA() {
			return true
		}
		return launchGFNBrowser()
	}
}

func launchGFNElectron() bool {
	if binPath, err := exec.LookPath("geforcenow-electron"); err == nil {
		return startAndReap("GeForce NOW Electron", binPath)
	}
	if _, err := exec.LookPath("flatpak"); err == nil && isFlatpakInstalled(gfnElectronFlatpakID) {
		return launchFlatpakApp("GeForce NOW Electron", gfnElectronFlatpakID)
	}
	return false
}

func launchGFNPWA() bool {
	for _, bin := range pwaBrowserBins {
		if binPath, err := exec.LookPath(bin); err == nil {
			return startAndReap("GeForce NOW PWA ("+bin+")", binPath, "--app="+gfnWebURL)
		}
	}
	return false
}

func launchGFNBrowser() bool {
	return startAndReap("GeForce NOW (Browser)", "xdg-open", gfnWebURL)
}

func launchFlatpakApp(label, appID string) bool {
	if _, err := exec.LookPath("flatpak"); err != nil {
		log.Printf("Warning: flatpak not found; cannot launch %s (%s)", label, appID)
		return false
	}
	return startAndReap(label+" Flatpak ("+appID+")", "flatpak", "run", appID)
}

func launchCustomCommand(label, rawCmd string) bool {
	args := splitCommandArgs(rawCmd)
	if len(args) == 0 {
		return false
	}
	return startAndReap(label+" (custom)", args[0], args[1:]...)
}

func startAndReap(label string, name string, args ...string) bool {
	log.Printf("Launching %s...", label)
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		log.Printf("Failed to launch %s: %v", label, err)
		return false
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("ℹ%s process exited: %v", label, err)
		}
	}()
	return true
}

// LaunchDiscord starts Discord or a compatible client (Vesktop, Equibop, Legcord, etc.).
// Optional args: preferred client ID ("auto", "vesktop", "discord", "equibop", ...) and customCmd.
func LaunchDiscord(opts ...string) bool {
	if IsDiscordRunning() {
		log.Println("Discord / Vesktop is already running (launch skipped)")
		return true
	}

	pref := ""
	customCmd := ""
	if len(opts) > 0 {
		pref = strings.ToLower(strings.TrimSpace(opts[0]))
	}
	if len(opts) > 1 {
		customCmd = strings.TrimSpace(opts[1])
	}

	if customCmd != "" {
		return launchCustomCommand("Discord", customCmd)
	}

	ordered := orderedDiscordClients(pref)
	hasFlatpak := false
	if _, err := exec.LookPath("flatpak"); err == nil {
		hasFlatpak = true
	}

	// Respect per-client priority: try native AND Flatpak for the preferred client
	// before falling back to other clients.
	for _, client := range ordered {
		if binPath := findNativeBinary(client); binPath != "" {
			return startAndReap(client.label+" ("+binPath+")", binPath)
		}
		if hasFlatpak {
			for _, appID := range client.flatpakIDs {
				if isFlatpakInstalled(appID) {
					return launchFlatpakApp(client.label, appID)
				}
			}
		}
	}

	log.Println("Warning: Discord / Vesktop not found in standard locations or Flatpak")
	return false
}

func orderedDiscordClients(pref string) []discordClientSpec {
	if pref == "" || pref == "auto" {
		return discordClients
	}
	var ordered []discordClientSpec
	for _, c := range discordClients {
		if c.id == pref {
			ordered = append(ordered, c)
		}
	}
	for _, c := range discordClients {
		if c.id != pref {
			ordered = append(ordered, c)
		}
	}
	return ordered
}

func findNativeBinary(client discordClientSpec) string {
	for _, name := range client.binNames {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	for _, p := range client.binPaths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func isFlatpakInstalled(appID string) bool {
	return exec.Command("flatpak", "info", appID).Run() == nil
}

// splitCommandArgs splits a command string respecting single and double quotes.
func splitCommandArgs(s string) []string {
	var args []string
	var cur strings.Builder
	var quote rune
	inToken := false

	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inToken = true
		case r == ' ' || r == '\t' || r == '\n':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args
}
