package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/joshmckinney/geforcenow-presence/internal/comms"
	"github.com/joshmckinney/geforcenow-presence/internal/config"
	"github.com/joshmckinney/geforcenow-presence/internal/dbussvc"
	"github.com/joshmckinney/geforcenow-presence/internal/detector"
	"github.com/joshmckinney/geforcenow-presence/internal/discord"
	"github.com/joshmckinney/geforcenow-presence/internal/gamepad"
	"github.com/joshmckinney/geforcenow-presence/internal/i18n"
	"github.com/joshmckinney/geforcenow-presence/internal/launcher"
	"github.com/joshmckinney/geforcenow-presence/internal/updater"
)

type waybarPayload struct {
	Text    string `json:"text"`
	Tooltip string `json:"tooltip"`
	Class   string `json:"class"`
	Alt     string `json:"alt"`
}

// maybeRunCLI inspects argv for CLI subcommands. Returns (true, exitCode) if a subcommand was handled.
func maybeRunCLI(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}

	cmd := args[0]
	// Let standard daemon flags (--delay, --interval) fall through to flag.Parse()
	if strings.HasPrefix(cmd, "-") {
		if cmd == "-h" || cmd == "--help" {
			printUsage()
			return true, 0
		}
		if cmd == "-v" || cmd == "--version" {
			fmt.Printf("geforcenow-presence %s\n", version)
			return true, 0
		}
		return false, 0
	}

	switch cmd {
	case "status":
		return true, runCLIStatus(args[1:])
	case "pause":
		if err := dbussvc.CallSetPaused(true); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v (is geforcenow-presence running?)\n", err)
			return true, 1
		}
		fmt.Println("Presence paused.")
		return true, 0
	case "resume":
		if err := dbussvc.CallSetPaused(false); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v (is geforcenow-presence running?)\n", err)
			return true, 1
		}
		fmt.Println("Presence resumed.")
		return true, 0
	case "toggle":
		paused, err := dbussvc.CallTogglePause()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v (is geforcenow-presence running?)\n", err)
			return true, 1
		}
		if paused {
			fmt.Println("Presence paused.")
		} else {
			fmt.Println("Presence resumed.")
		}
		return true, 0
	case "force":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: geforcenow-presence force <game name>")
			return true, 2
		}
		game := strings.TrimSpace(strings.Join(args[1:], " "))
		if err := dbussvc.CallForceGame(game); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v (is geforcenow-presence running?)\n", err)
			return true, 1
		}
		fmt.Printf("Forced game name: %s\n", game)
		return true, 0
	case "clear":
		if err := dbussvc.CallClearOverride(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v (is geforcenow-presence running?)\n", err)
			return true, 1
		}
		fmt.Println("Cleared manual game override.")
		return true, 0
	case "comms":
		return true, runCLIComms()
	case "mute":
		return true, runCLIMute(args[1:])
	case "test":
		return true, runCLITest()
	case "doctor":
		return true, runCLIDoctor()
	case "gamepad-listen":
		return true, runCLIGamepadListen()
	case "update":
		return true, runCLIUpdate(args[1:])
	case "version":
		fmt.Printf("geforcenow-presence %s\n", version)
		return true, 0
	case "help":
		printUsage()
		return true, 0
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %q\n\n", cmd)
		printUsage()
		return true, 2
	}
}

func printUsage() {
	fmt.Printf(`geforcenow-presence %s — GeForce NOW Discord Rich Presence for Linux

Usage:
  geforcenow-presence [daemon flags]     Start the background presence daemon & tray
  geforcenow-presence <command> [args]   Control or inspect a running instance

Daemon Flags:
  --delay <seconds>       Delay startup by N seconds
  --interval <seconds>    Polling fallback interval in seconds (default 10)

Commands:
  status [--json|--waybar]  Show current presence status (JSON or Waybar module output)
  comms                     Quick-Comms: toggle focus between GeForce NOW and Discord/Vesktop
  mute [--status|--json]    Toggle PipeWire/PulseAudio mic mute (or query current status)
  pause                     Pause Discord Rich Presence broadcasting
  resume                    Resume Discord Rich Presence broadcasting
  toggle                    Toggle pause state
  force <game name>         Force a specific game name on Discord
  clear                     Clear manual game override
  test                      Verify Discord / Vesktop Rich Presence IPC connectivity
  update [--check] [--beta|--stable]
                            Check for or install the latest verified release
  doctor                    Run local environment & IPC diagnostics
  gamepad-listen            Print live controller button events and raw evdev codes
  version                   Print version information
  help                      Show this help message
`, version)
}

func runCLIStatus(args []string) int {
	jsonMode := false
	waybarMode := false
	for _, a := range args {
		switch a {
		case "--json":
			jsonMode = true
		case "--waybar":
			waybarMode = true
		}
	}

	st, err := dbussvc.CallGetStatus()
	if err != nil {
		if waybarMode {
			out, _ := json.Marshal(waybarPayload{
				Text:    "",
				Tooltip: "GeForce NOW Presence is not running",
				Class:   "stopped",
				Alt:     "stopped",
			})
			fmt.Println(string(out))
			return 0
		}
		if jsonMode {
			out, _ := json.Marshal(dbussvc.Status{State: "stopped"})
			fmt.Println(string(out))
			return 1
		}
		fmt.Fprintf(os.Stderr, "GeForce NOW Presence daemon is not reachable: %v\n", err)
		return 1
	}

	if waybarMode {
		out, _ := json.Marshal(formatWaybarStatus(st))
		fmt.Println(string(out))
		return 0
	}

	if jsonMode {
		out, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(out))
		return 0
	}

	fmt.Printf("State:   %s\n", st.State)
	if st.Game != "" {
		fmt.Printf("Game:    %s\n", st.Game)
	}
	if st.ElapsedSecs > 0 {
		fmt.Printf("Elapsed: %s\n", formatElapsed(st.ElapsedSecs))
	}
	if st.Paused {
		fmt.Println("Paused:  yes")
	}
	if st.Override != "" {
		fmt.Printf("Override: %s\n", st.Override)
	}
	if st.Method != "" {
		fmt.Printf("Backend: %s\n", st.Method)
	}
	return 0
}

func formatWaybarStatus(st dbussvc.Status) waybarPayload {
	switch st.State {
	case "playing":
		elapsed := formatElapsed(st.ElapsedSecs)
		text := st.Game
		if elapsed != "" {
			text = fmt.Sprintf("%s (%s)", st.Game, elapsed)
		}
		tooltip := "GeForce NOW: Playing " + st.Game
		if elapsed != "" {
			tooltip += " (" + elapsed + ")"
		}
		return waybarPayload{
			Text:    text,
			Tooltip: tooltip,
			Class:   "playing",
			Alt:     "playing",
		}
	case "paused":
		return waybarPayload{
			Text:    "GFN Paused",
			Tooltip: "GeForce NOW: Presence Paused",
			Class:   "paused",
			Alt:     "paused",
		}
	case "waiting":
		return waybarPayload{
			Text:    "GFN Idle",
			Tooltip: "GeForce NOW: Waiting for game...",
			Class:   "waiting",
			Alt:     "waiting",
		}
	case "error":
		return waybarPayload{
			Text:    "GFN Error",
			Tooltip: "GeForce NOW: Discord / Vesktop RPC Error",
			Class:   "error",
			Alt:     "error",
		}
	default:
		return waybarPayload{
			Text:    "",
			Tooltip: "GeForce NOW: Not Running",
			Class:   "disconnected",
			Alt:     "disconnected",
		}
	}
}

func formatElapsed(secs int64) string {
	if secs <= 0 {
		return ""
	}
	h := secs / 3600
	m := (secs % 3600) / 60
	s := secs % 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%ds", s)
}

func loadSettingsReadOnly(configDir string) config.AppSettings {
	settings := config.AppSettings{
		DetectBrowserGFN:    true,
		ShowPlayingOnGFN:    true,
		ShowSteamButton:     true,
		InhibitIdleOnGame:   true,
		AutoResumeMedia:     true,
		EnableGamepadChords: true,
		GamepadBindings:     config.DefaultGamepadBindings(),
		PollingInterval:     10,
		StartupDelay:        5,
	}
	for _, p := range []string{
		filepath.Join(configDir, "app_settings.json"),
		"/etc/geforcenow-presence/app_settings.json",
	} {
		if data, err := os.ReadFile(p); err == nil {
			if err := json.Unmarshal(data, &settings); err == nil {
				return settings
			}
		}
	}
	return settings
}

func runCLIDoctor() int {
	if subLangFS, err := fs.Sub(embeddedLangFS, "lang"); err == nil {
		i18n.SetFallbackFS(subLangFS)
	}
	configDir, assetDir, stateDir := getPaths()
	settings := loadSettingsReadOnly(configDir)
	langDir := filepath.Join(assetDir, "lang")
	detectedLang := i18n.DetectLanguageForDir(settings.Language, langDir)
	availLangs := i18n.GetAvailableLanguages(langDir)

	fmt.Printf("GeForce NOW Presence Doctor (%s)\n", version)
	fmt.Println(strings.Repeat("─", 44))

	// 1. Desktop / Compositor environment
	desktop := os.Getenv("XDG_CURRENT_DESKTOP")
	session := os.Getenv("XDG_SESSION_DESKTOP")
	sessType := os.Getenv("XDG_SESSION_TYPE")
	fmt.Printf("[INFO] Desktop: %s (session=%s, type=%s)\n", valueOrNone(desktop), valueOrNone(session), valueOrNone(sessType))

	var backends []string
	if os.Getenv("NIRI_SOCKET") != "" {
		backends = append(backends, "niri (NIRI_SOCKET)")
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		backends = append(backends, "hyprland (IPC)")
	}
	if os.Getenv("SWAYSOCK") != "" {
		backends = append(backends, "sway (SWAYSOCK)")
	}
	if _, err := exec.LookPath("kdotool"); err == nil {
		backends = append(backends, "kwin (kdotool)")
	}
	if _, err := exec.LookPath("xprop"); err == nil {
		backends = append(backends, "xprop")
	}
	if _, err := exec.LookPath("xdotool"); err == nil {
		backends = append(backends, "xdotool")
	}
	if len(backends) > 0 {
		fmt.Printf("[OK]   Available window backends: %s\n", strings.Join(backends, ", "))
	} else {
		fmt.Println("[WARN] No CLI window backends found in PATH (niri/hyprctl/swaymsg/kdotool/xprop/xdotool)")
	}

	// 2. Locale
	fmt.Printf("[OK]   Locale: %s (%d locales available, LANG=%s)\n", detectedLang, len(availLangs), valueOrNone(os.Getenv("LANG")))

	// 3. GeForce NOW detection
	det := detector.NewReadOnly()
	det.SetDetectBrowser(settings.DetectBrowserGFN)
	nativeGFN := det.IsNativeGFNRunning()
	running, game := det.DetectState()
	if running {
		if game != "" {
			fmt.Printf("[OK]   GeForce NOW active — detected game: %q (backend=%s)\n", game, valueOrNone(det.LastMethod()))
		} else {
			fmt.Printf("[OK]   GeForce NOW running (lobby/idle, native=%v, browser_detect=%v)\n", nativeGFN, settings.DetectBrowserGFN)
		}
	} else {
		fmt.Printf("[INFO] GeForce NOW is not currently running (browser_detect=%v)\n", settings.DetectBrowserGFN)
	}

	// 4. Discord / Vesktop / Equibop & IPC sockets
	discProc := launcher.IsDiscordRunning()
	sockets := discord.DiscoverSockets()
	liveSock := discord.HasLiveSocket()
	if liveSock {
		fmt.Printf("[OK]   Discord IPC socket live (%d candidate socket(s), process_detected=%v)\n", len(sockets), discProc)
		for _, s := range sockets {
			fmt.Printf("       - %s\n", s)
		}
	} else {
		fmt.Printf("[WARN] No live Discord/Vesktop/arRPC IPC socket found (process_detected=%v, candidates=%d)\n", discProc, len(sockets))
		fmt.Println("       Tip: Ensure Discord is running, or enable 'Rich Presence (arRPC)' in Vesktop settings.")
	}

	// 5. Daemon D-Bus reachability
	if st, err := dbussvc.CallGetStatus(); err == nil {
		fmt.Printf("[OK]   Daemon D-Bus service reachable (state=%s, game=%q, paused=%v)\n", st.State, st.Game, st.Paused)
	} else {
		fmt.Println("[INFO] Daemon D-Bus service not currently running")
	}

	// 6. Audio / PipeWire mic & Voice status
	mic := comms.GetMicStatus()
	if mic.Available {
		state := "live"
		if mic.Muted {
			state = "muted"
		}
		voiceInfo := ""
		if mic.VoiceAppActive != "" {
			voiceInfo = fmt.Sprintf(", active_voice=%s", mic.VoiceAppActive)
		}
		fmt.Printf("[OK]   Microphone: %s via %s%s\n", state, mic.Backend, voiceInfo)
	} else {
		fmt.Println("[INFO] Microphone control unavailable (install wireplumber/wpctl or pactl for mic mute)")
	}

	// 7. Gamepad chords
	padInfos := gamepad.DiscoverGamepadInfos()
	gb := settings.GamepadBindings
	if gb.Modifier == "" {
		gb = config.DefaultGamepadBindings()
	}
	if len(padInfos) > 0 {
		readableCount := 0
		for _, p := range padInfos {
			if p.Readable {
				readableCount++
			}
		}
		if readableCount == len(padInfos) {
			fmt.Printf("[OK]   Gamepads detected (%d node(s), chords_enabled=%v):\n", len(padInfos), settings.EnableGamepadChords)
		} else {
			fmt.Printf("[WARN] Gamepads detected (%d/%d readable, chords_enabled=%v):\n", readableCount, len(padInfos), settings.EnableGamepadChords)
		}
		for _, p := range padInfos {
			role := ""
			if p.IsSibling {
				role = ", companion"
			}
			access := "readable"
			if !p.Readable {
				access = fmt.Sprintf("UNREADABLE: %s", p.Err)
			}
			fmt.Printf("       - %s: %q (bus=%s%s, %s)\n", p.Path, p.Name, p.Bus, role, access)
		}
		if readableCount < len(padInfos) {
			fmt.Println("       Hint: add your user to the 'input' group (and re-login) or add a udev uaccess rule for Bluetooth/HID devices.")
		}
	} else {
		fmt.Printf("[INFO] No gamepads currently connected (chords_enabled=%v)\n", settings.EnableGamepadChords)
	}
	fmt.Printf("[INFO] Gamepad bindings: modifier=%s, comms=%s, mute=%s, pause=%s\n",
		gamepad.ButtonDisplayLabel(gb.Modifier),
		gamepad.ButtonDisplayLabel(gb.QuickComms),
		gamepad.ButtonDisplayLabel(gb.MicMute),
		gamepad.ButtonDisplayLabel(gb.TogglePause))

	// 8. Gaming Mode summary
	fmt.Printf("[INFO] Gaming Mode: inhibit_idle=%v, auto_pause_media=%v, perf_power=%v, disable_wifi_ps=%v\n",
		settings.InhibitIdleOnGame, settings.AutoPauseMedia, settings.PerformancePowerProfile, settings.DisableWiFiPowerSave)
	if settings.DisableWiFiPowerSave {
		fmt.Println("       Hint: disable_wifi_power_save uses 'iw' (requires CAP_NET_ADMIN or a NOPASSWD sudoers rule for 'iw dev <iface> set power_save off|on').")
	}

	// 9. Paths & update channel
	fmt.Printf("[INFO] Update channel: %s\n", updater.NormalizeChannel(settings.UpdateChannel))
	fmt.Printf("[INFO] Config: %s\n", filepath.Join(configDir, "app_settings.json"))
	fmt.Printf("[INFO] State:  %s\n", stateDir)
	return 0
}

func runCLIComms() int {
	if target, err := dbussvc.CallToggleComms(); err == nil {
		fmt.Printf("Quick-Comms focused: %s\n", target)
		return 0
	}
	configDir, _, _ := getPaths()
	settings := loadSettingsReadOnly(configDir)
	target, err := comms.ToggleComms(settings.DiscordClient)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Quick-Comms error: %v\n", err)
		return 1
	}
	fmt.Printf("Quick-Comms focused: %s\n", target)
	return 0
}

func runCLIMute(args []string) int {
	statusOnly := false
	jsonMode := false
	for _, a := range args {
		switch a {
		case "--status":
			statusOnly = true
		case "--json":
			jsonMode = true
			statusOnly = true
		}
	}

	if statusOnly {
		st := comms.GetMicStatus()
		if jsonMode {
			out, _ := json.MarshalIndent(st, "", "  ")
			fmt.Println(string(out))
		} else if !st.Available {
			fmt.Println("Microphone: unavailable")
			return 1
		} else if st.Muted {
			fmt.Printf("Microphone: muted (%s)\n", st.Backend)
		} else {
			fmt.Printf("Microphone: live (%s)\n", st.Backend)
		}
		if !st.Available {
			return 1
		}
		return 0
	}

	if muted, err := dbussvc.CallToggleMicMute(); err == nil {
		if muted {
			fmt.Println("Microphone muted.")
		} else {
			fmt.Println("Microphone live.")
		}
		return 0
	}

	muted, err := comms.ToggleMicMute()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Mic mute error: %v\n", err)
		return 1
	}
	if muted {
		fmt.Println("Microphone muted.")
		comms.ShowOSDBlocking("GeForce NOW Presence", "Microphone Muted", "microphone-sensitivity-muted-symbolic")
	} else {
		fmt.Println("Microphone live.")
		comms.ShowOSDBlocking("GeForce NOW Presence", "Microphone Live", "audio-input-microphone-symbolic")
	}
	return 0
}

func runCLIUpdate(args []string) int {
	configDir, _, _ := getPaths()
	settings := loadSettingsReadOnly(configDir)
	includeBeta := updater.IsBetaChannel(settings.UpdateChannel)

	checkOnly := false
	for _, a := range args {
		switch a {
		case "--check":
			checkOnly = true
		case "--beta", "--prerelease":
			includeBeta = true
		case "--stable":
			includeBeta = false
		}
	}

	channel := updater.ChannelStable
	if includeBeta {
		channel = updater.ChannelBeta
	}

	exePath, _ := os.Executable()
	method := updater.DetectInstallMethod(exePath)

	if checkOnly {
		newTag, err := updater.CheckForUpdateWithChannel(version, includeBeta)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error checking for updates: %v\n", err)
			return 1
		}
		if newTag == "" {
			fmt.Printf("Already up to date (%s, install=%s, channel=%s).\n", version, method, channel)
			return 0
		}
		fmt.Printf("Update available: %s (current=%s, install=%s, channel=%s)\n", newTag, version, method, channel)
		return 0
	}

	fmt.Printf("Checking and verifying latest %s release (current=%s, install=%s)...\n", channel, version, method)
	res, err := updater.ApplyUpdateWithChannel(version, true, includeBeta)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Update failed: %v\n", err)
		fmt.Fprintf(os.Stderr, "Releases page: %s\n", updater.GetReleasesURL())
		return 1
	}
	if res.UpToDate {
		fmt.Printf("Already up to date (%s).\n", version)
		return 0
	}

	fmt.Printf("%s\n", res.Message)
	if res.NeedsRestart {
		if exec.Command("systemctl", "--user", "is-active", "--quiet", "geforcenow-presence").Run() == nil {
			if err := exec.Command("systemctl", "--user", "restart", "geforcenow-presence").Run(); err == nil {
				fmt.Println("Restarted geforcenow-presence user service.")
			}
		}
	}
	return 0
}

func runCLITest() int {
	configDir, _, _ := getPaths()
	settings := loadSettingsReadOnly(configDir)
	clientID := strings.TrimSpace(settings.CustomClientID)
	if clientID == "" {
		clientID = "1095416975028650046"
	}

	rpc := discord.NewRPC(clientID)
	if err := rpc.Connect(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: Discord / Vesktop RPC connection failed: %v\n", err)
		return 1
	}
	defer rpc.Close()

	sock := rpc.SocketPath()
	act := &discord.Activity{
		Details:    "GeForce NOW Presence Test",
		State:      "Testing Discord / Vesktop IPC",
		LargeImage: "geforce_now",
		LargeText:  "GeForce NOW",
		StartTime:  time.Now().Unix(),
	}
	if err := rpc.SetActivity(os.Getpid(), act); err != nil {
		fmt.Fprintf(os.Stderr, "Error: SET_ACTIVITY failed on %s: %v\n", sock, err)
		return 1
	}
	fmt.Printf("Discord / Vesktop RPC connected via %s (holding test status for 5s...)\n", sock)
	time.Sleep(5 * time.Second)
	_ = rpc.ClearActivity(os.Getpid())
	return 0
}

func valueOrNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "unset"
	}
	return s
}

func runCLIGamepadListen() int {
	infos := gamepad.DiscoverGamepadInfos()
	if len(infos) == 0 {
		fmt.Println("No gamepads currently detected under /sys/class/input/event*.")
		fmt.Println("Connect a controller (USB or Bluetooth) and try again.")
		return 1
	}

	fmt.Println("Detected gamepad event nodes:")
	for _, info := range infos {
		role := "gamepad"
		if info.IsSibling {
			role = "companion"
		}
		if info.Readable {
			fmt.Printf("  [OK]   %s (%q, bus=%s, %s)\n", info.Path, info.Name, info.Bus, role)
		} else {
			fmt.Printf("  [WARN] %s (%q, bus=%s, %s) — unreadable: %s\n", info.Path, info.Name, info.Bus, role, info.Err)
		}
	}

	stop := make(chan struct{})
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		close(stop)
	}()

	fmt.Println("\nListening for controller button presses (press Ctrl+C to stop)...")
	fmt.Println("Use the printed name or raw code:<N> in app_settings.json under gamepad_bindings.")
	opened, denied := gamepad.ListenRawEvents(stop, func(info gamepad.DeviceInfo, code uint16, name string, value int32) {
		if value != 1 {
			return
		}
		fmt.Printf("  [%s | %s] button=%s  raw=code:%d (0x%x)\n", info.Path, info.Bus, name, code, code)
	})
	if len(opened) == 0 {
		fmt.Fprintf(os.Stderr, "\nError: could not open any gamepad devices (%d denied).\n", len(denied))
		fmt.Fprintln(os.Stderr, "Add your user to the 'input' group (and re-login) or install a udev uaccess rule.")
		return 1
	}
	return 0
}
