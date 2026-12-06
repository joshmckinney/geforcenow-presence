package launcher

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const gfnFlatpakID = "com.nvidia.geforcenow"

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
}

var electronClientHints = []string{
	"/vesktop",
	"/discord",
	"/equibop",
	"/legcord",
	"/armcord",
	"/webcord",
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
		binNames:   []string{"Discord", "discord"},
		binPaths:   []string{"/usr/bin/Discord", "/usr/bin/discord", "/usr/local/bin/discord"},
		flatpakIDs: []string{"com.discordapp.Discord"},
	},
	{
		id:         "equibop",
		label:      "Equibop",
		binNames:   []string{"equibop"},
		binPaths:   []string{"/usr/bin/equibop", "/usr/local/bin/equibop"},
		flatpakIDs: []string{"io.github.equicord.equibop"},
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

	exeBase = strings.ToLower(filepath.Base(cleanParts[0]))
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

		exeBase := strings.ToLower(filepath.Base(cleanParts[0]))
		cmdlineStr := strings.ToLower(strings.Join(cleanParts, " "))

		// Check if it's a helper process (zygote, etc.)
		isHelper := false
		for i := 1; i < len(cleanParts); i++ {
			if strings.HasPrefix(cleanParts[i], "--type=") {
				isHelper = true
				break
			}
		}

		// Tight match on the binary name or generic substring match for flatpaks
		var matches bool
		if nameL == "geforcenow" {
			// Special handling for GFN to ignore zygotes/helpers
			matches = (exeBase == "geforcenow" && !isHelper) ||
				(strings.Contains(cmdlineStr, "com.nvidia.geforcenow") &&
					(strings.Contains(exeBase, "flatpak") || strings.Contains(exeBase, "bwrap")) &&
					!strings.Contains(exeBase, "spawn"))
		} else {
			// Also check cmdlineStr to catch /proc/self/exe or other shells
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

// LaunchGFN starts the GeForce NOW Electron Flatpak.
func LaunchGFN() bool {
	if IsProcessRunning("GeForceNOW") {
		log.Println("💡 GeForce NOW is already running (launch skipped)")
		return true
	}

	log.Println("🚀 Launching GeForce NOW Flatpak...")
	cmd := exec.Command("flatpak", "run", gfnFlatpakID)
	if err := cmd.Start(); err != nil {
		log.Printf("❌ Failed to launch GeForce NOW: %v", err)
		return false
	}
	// Reap the process when it exits to avoid zombies
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("ℹ️ GeForce NOW process exited: %v", err)
		}
	}()
	return true
}

// LaunchDiscord starts Discord or a compatible client (Vesktop, Equibop).
// An optional preferred client ID ("vesktop", "discord", "equibop", or "auto") may be supplied.
func LaunchDiscord(preferred ...string) bool {
	if IsDiscordRunning() {
		log.Println("💡 Discord / Vesktop is already running (launch skipped)")
		return true
	}

	pref := ""
	if len(preferred) > 0 {
		pref = strings.ToLower(strings.TrimSpace(preferred[0]))
	}

	ordered := orderedDiscordClients(pref)

	// Try native binaries first
	for _, client := range ordered {
		if binPath := findNativeBinary(client); binPath != "" {
			log.Printf("🚀 Launching %s (%s)...", client.label, binPath)
			cmd := exec.Command(binPath)
			if err := cmd.Start(); err != nil {
				log.Printf("❌ Failed to launch %s: %v", client.label, err)
				return false
			}
			label := client.label
			go func() {
				if err := cmd.Wait(); err != nil {
					log.Printf("ℹ️ %s process exited: %v", label, err)
				}
			}()
			return true
		}
	}

	// Fall back to installed Flatpaks
	if _, err := exec.LookPath("flatpak"); err == nil {
		for _, client := range ordered {
			for _, appID := range client.flatpakIDs {
				if isFlatpakInstalled(appID) {
					log.Printf("🚀 Launching %s Flatpak (%s)...", client.label, appID)
					cmd := exec.Command("flatpak", "run", appID)
					if err := cmd.Start(); err != nil {
						log.Printf("❌ Failed to launch %s Flatpak: %v", client.label, err)
						return false
					}
					label := client.label
					go func() {
						if err := cmd.Wait(); err != nil {
							log.Printf("ℹ️ %s process exited: %v", label, err)
						}
					}()
					return true
				}
			}
		}
	}

	log.Println("⚠️ Discord / Vesktop not found in standard locations or Flatpak")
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
