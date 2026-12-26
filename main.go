package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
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
	"github.com/joshmckinney/geforcenow-presence/internal/metadata"
	"github.com/joshmckinney/geforcenow-presence/internal/presence"
	"github.com/joshmckinney/geforcenow-presence/internal/ui"
	"github.com/joshmckinney/geforcenow-presence/internal/updater"
)

var version = "dev"

//go:embed lang/*.json
var embeddedLangFS embed.FS

func main() {
	if handled, code := maybeRunCLI(os.Args[1:]); handled {
		os.Exit(code)
	}

	delay := flag.Int("delay", 0, "Delay startup by N seconds")
	interval := flag.Int("interval", 10, "Polling interval in seconds")
	flag.Parse()

	configDir, assetDir, stateDir := getPaths()
	if err := os.MkdirAll(stateDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating state directory: %v\n", err)
	}

	logPath := filepath.Join(stateDir, "geforce_presence.log")
	rotateLogs(logPath)

	logFile, err := os.OpenFile(
		logPath,
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0644,
	)
	if err != nil {
		log.Fatalf("Failed to open log file: %v", err)
	}
	defer func() { _ = logFile.Close() }()

	log.SetOutput(os.Stdout)
	log.SetFlags(log.Ldate | log.Ltime)

	multiWriter := &multiWriter{writers: []writeCloser{
		{w: os.Stdout},
		{w: logFile},
	}}
	log.SetOutput(multiWriter)

	log.Printf("GeForce NOW Rich Presence %s (Linux/Go)", version)

	lockFile := getLockFilePath()
	if !acquireLock(lockFile) {
		log.Println("Warning: Another instance is already running. Exiting.")
		os.Exit(0)
	}
	defer releaseLock(lockFile)

	configMgr := config.NewManager(configDir, stateDir)
	settings := configMgr.GetSettings()
	ui.RebuildIcons(settings.StatusColors)

	if *delay == 0 {
		*delay = settings.StartupDelay
	}
	if *delay > 0 {
		log.Printf("Waiting %d seconds before starting...", *delay)
		time.Sleep(time.Duration(*delay) * time.Second)
	}

	if subLangFS, err := fs.Sub(embeddedLangFS, "lang"); err == nil {
		i18n.SetFallbackFS(subLangFS)
	}

	langDir := filepath.Join(assetDir, "lang")
	lang := i18n.DetectLanguageForDir(settings.Language, langDir)
	i18n.LoadLocale(langDir, lang)
	log.Printf("Language: %s", lang)

	if settings.StartDiscordOnLaunch {
		launcher.LaunchDiscord(settings.DiscordClient, settings.DiscordLaunchCommand)
	}
	if settings.StartGFNOnLaunch {
		launcher.LaunchGFN(settings.GFNClient, settings.GFNLaunchCommand)
	}

	det := detector.New()
	det.SetDetectBrowser(settings.DetectBrowserGFN)

	cacheFile := filepath.Join(stateDir, "discord_apps_cache.json")
	appsCache := discord.NewAppsCache(cacheFile)
	metadata.InitCache(filepath.Join(stateDir, "art_cache.json"))

	pInterval := *interval
	if pInterval == 10 && settings.PollingInterval != 0 {
		pInterval = settings.PollingInterval
	}
	pollInterval := time.Duration(pInterval) * time.Second
	pm := presence.New(configMgr, det, appsCache, pollInterval)

	globalOverrideChan := make(chan string, 10)
	intervalChan := make(chan time.Duration, 4)
	refreshChan := make(chan struct{}, 4)

	triggerRefresh := func() {
		select {
		case refreshChan <- struct{}{}:
		default:
		}
	}

	handleQuickComms := func() (string, error) {
		s := configMgr.GetSettings()
		target, err := comms.ToggleComms(s.DiscordClient)
		if err != nil {
			if !launcher.IsDiscordRunning() {
				if launcher.LaunchDiscord(s.DiscordClient, s.DiscordLaunchCommand) {
					comms.ShowOSD(
						i18n.T("tray_title", "GeForce NOW Presence"),
						i18n.T("launching_discord", "Launching Discord..."),
						"applications-internet",
					)
					return "launched", nil
				}
			}
			return "", err
		}
		log.Printf("Quick-Comms focused: %s", target)
		return target, nil
	}

	handleToggleMicMute := func() (bool, error) {
		muted, err := comms.ToggleMicMute()
		if err != nil {
			return false, err
		}
		if muted {
			comms.ShowOSD(
				i18n.T("tray_title", "GeForce NOW Presence"),
				i18n.T("osd_mic_muted", "Microphone Muted"),
				"microphone-sensitivity-muted-symbolic",
			)
		} else {
			comms.ShowOSD(
				i18n.T("tray_title", "GeForce NOW Presence"),
				i18n.T("osd_mic_unmuted", "Microphone Live"),
				"audio-input-microphone-symbolic",
			)
		}
		log.Printf("Microphone muted=%v", muted)
		return muted, nil
	}

	dbusSvc, err := dbussvc.StartDBusService(dbussvc.Handlers{
		GetStatus: func() dbussvc.Status {
			snap := pm.Snapshot()
			return dbussvc.Status{
				State:       snap.State,
				Game:        snap.Game,
				ElapsedSecs: snap.ElapsedSecs,
				Paused:      snap.Paused,
				ClientID:    snap.ClientID,
				Override:    snap.Override,
				Method:      snap.Method,
			}
		},
		SetPaused: func(paused bool) {
			pm.SetPaused(paused)
			ui.UpdatePauseItem(paused)
			triggerRefresh()
		},
		TogglePause: func() bool {
			next := !pm.IsPaused()
			pm.SetPaused(next)
			ui.UpdatePauseItem(next)
			triggerRefresh()
			return next
		},
		ToggleComms:   handleQuickComms,
		ToggleMicMute: handleToggleMicMute,
	})
	var dbusChan <-chan string
	if err != nil {
		log.Printf("Warning: DBus service could not start: %v", err)
	} else {
		defer dbusSvc.Close()
		dbusChan = dbusSvc.OverrideChan
		pm.SetOnStatusChange(func(snap presence.StatusSnapshot) {
			dbusSvc.EmitStatusChanged(dbussvc.Status{
				State:       snap.State,
				Game:        snap.Game,
				ElapsedSecs: snap.ElapsedSecs,
				Paused:      snap.Paused,
				ClientID:    snap.ClientID,
				Override:    snap.Override,
				Method:      snap.Method,
			})
		})
	}

	uiActs := ui.StartTray(configMgr, langDir, version)
	defer ui.QuitTray()

	toGamepadBindings := func(b config.GamepadBindings) gamepad.Bindings {
		return gamepad.Bindings{
			Modifier:    b.Modifier,
			QuickComms:  b.QuickComms,
			MicMute:     b.MicMute,
			TogglePause: b.TogglePause,
		}
	}

	gpListener := gamepad.New(settings.EnableGamepadChords, toGamepadBindings(settings.GamepadBindings), func(act gamepad.Action) {
		switch act {
		case gamepad.ActionToggleComms:
			if _, err := handleQuickComms(); err != nil {
				log.Printf("Warning: Gamepad Quick-Comms failed: %v", err)
			}
		case gamepad.ActionToggleMicMute:
			if _, err := handleToggleMicMute(); err != nil {
				log.Printf("Warning: Gamepad mic mute failed: %v", err)
			}
		case gamepad.ActionTogglePause:
			next := !pm.IsPaused()
			pm.SetPaused(next)
			ui.UpdatePauseItem(next)
			triggerRefresh()
			if next {
				comms.ShowOSD(
					i18n.T("tray_title", "GeForce NOW Presence"),
					i18n.T("osd_presence_paused", "Discord Presence Paused"),
					"media-playback-pause-symbolic",
				)
			} else {
				comms.ShowOSD(
					i18n.T("tray_title", "GeForce NOW Presence"),
					i18n.T("osd_presence_resumed", "Discord Presence Resumed"),
					"media-playback-start-symbolic",
				)
			}
		}
	})

	go func() {
		for {
			select {
			case override := <-uiActs.OverrideChan:
				globalOverrideChan <- override
			case override := <-dbusChan:
				globalOverrideChan <- override
			case <-uiActs.HideCurrentGame:
				snap := pm.Snapshot()
				target := strings.TrimSpace(snap.Game)
				if target == "" {
					target = strings.TrimSpace(pm.DetectedGame())
				}
				if target != "" {
					s := configMgr.GetSettings()
					already := false
					for _, g := range s.IgnoredGames {
						if strings.EqualFold(strings.TrimSpace(g), target) {
							already = true
							break
						}
					}
					if !already {
						s.IgnoredGames = append(s.IgnoredGames, target)
						configMgr.SetSettings(s)
					}
					if snap.Override != "" {
						globalOverrideChan <- ""
					}
					triggerRefresh()
					log.Printf("Added %q to ignored_games via tray", target)
					ui.ShowMessage(
						i18n.T("tray_title", "GeForce NOW Presence"),
						fmt.Sprintf(i18n.T("game_hidden_notice", "Hidden %s from Discord Presence"), target),
					)
				}
			case newTitle := <-uiActs.FixGameTitle:
				cleanNew := strings.TrimSpace(newTitle)
				raw := strings.TrimSpace(pm.DetectedGame())
				cur := strings.TrimSpace(pm.Snapshot().Game)
				if cleanNew != "" && raw != "" {
					s := configMgr.GetSettings()
					if s.GameOverrides == nil {
						s.GameOverrides = make(map[string]string)
					}
					s.GameOverrides[raw] = cleanNew
					configMgr.SetSettings(s)
					pm.InvalidateAndRefresh(raw, cur, cleanNew)
					if pm.Snapshot().Override != "" {
						globalOverrideChan <- ""
					}
					triggerRefresh()
					log.Printf("Saved permanent game override: %q -> %q", raw, cleanNew)
					ui.ShowMessage(
						i18n.T("tray_title", "GeForce NOW Presence"),
						fmt.Sprintf(i18n.T("game_override_saved", "Saved title override: %s → %s"), raw, cleanNew),
					)
				}
			case <-uiActs.TestPresence:
				go func() {
					sock, err := pm.TestPresence(triggerRefresh)
					if err != nil {
						log.Printf("Error: Test Discord Presence failed: %v", err)
						ui.ShowMessage(
							i18n.T("tray_title", "GeForce NOW Presence"),
							fmt.Sprintf(i18n.T("test_presence_failed", "Discord / Vesktop RPC test failed: %s"), err.Error()),
						)
						return
					}
					log.Printf("Test Discord Presence succeeded via %s", sock)
					ui.ShowMessage(
						i18n.T("tray_title", "GeForce NOW Presence"),
						fmt.Sprintf(i18n.T("test_presence_ok", "Discord / Vesktop RPC connected (%s)"), filepath.Base(sock)),
					)
				}()
			case val := <-uiActs.ToggleConfigGFN:
				s := configMgr.GetSettings()
				s.StartGFNOnLaunch = val
				configMgr.SetSettings(s)
			case val := <-uiActs.ToggleConfigDisc:
				s := configMgr.GetSettings()
				s.StartDiscordOnLaunch = val
				configMgr.SetSettings(s)
			case lang := <-uiActs.ChangeLanguage:
				s := configMgr.GetSettings()
				s.Language = lang
				configMgr.SetSettings(s)
				log.Printf("Language changed to %s. Restarting...", lang)
				restartApp()
			case val := <-uiActs.SetInterval:
				s := configMgr.GetSettings()
				s.PollingInterval = val
				configMgr.SetSettings(s)
				ui.UpdateIntervalItems(val)
				select {
				case intervalChan <- time.Duration(val) * time.Second:
				default:
				}
				log.Printf("Polling interval set to %ds", val)
			case val := <-uiActs.SetDelay:
				s := configMgr.GetSettings()
				s.StartupDelay = val
				configMgr.SetSettings(s)
				ui.UpdateDelayItems(val)
				log.Printf("Startup delay set to %ds", val)
			case <-uiActs.OpenConfigDir:
				openConfigDir(configDir)
			case val := <-uiActs.ToggleAutoStart:
				toggleAutoStart(val)
			case val := <-uiActs.ToggleGameHistory:
				s := configMgr.GetSettings()
				s.EnableGameHistory = val
				configMgr.SetSettings(s)
				log.Printf("Game History support %s", func() string {
					if val {
						return "enabled"
					}
					return "disabled"
				}())
			case val := <-uiActs.ToggleShowGFNStatus:
				s := configMgr.GetSettings()
				s.ShowPlayingOnGFN = val
				configMgr.SetSettings(s)
				select {
				case refreshChan <- struct{}{}:
				default:
				}
				log.Printf("'Playing on GeForce NOW' status %s", func() string {
					if val {
						return "enabled"
					}
					return "disabled"
				}())
			case val := <-uiActs.ToggleBrowserGFN:
				s := configMgr.GetSettings()
				s.DetectBrowserGFN = val
				configMgr.SetSettings(s)
				det.SetDetectBrowser(val)
				select {
				case refreshChan <- struct{}{}:
				default:
				}
				log.Printf("Browser / PWA GeForce NOW detection %s", func() string {
					if val {
						return "enabled"
					}
					return "disabled"
				}())
			case val := <-uiActs.ToggleSteamButton:
				s := configMgr.GetSettings()
				s.ShowSteamButton = val
				configMgr.SetSettings(s)
				select {
				case refreshChan <- struct{}{}:
				default:
				}
				log.Printf("'View on Steam' button %s", func() string {
					if val {
						return "enabled"
					}
					return "disabled"
				}())
			case val := <-uiActs.ToggleBetaUpdates:
				s := configMgr.GetSettings()
				if val {
					s.UpdateChannel = updater.ChannelBeta
				} else {
					s.UpdateChannel = updater.ChannelStable
				}
				configMgr.SetSettings(s)
				log.Printf("Update channel set to: %s", s.UpdateChannel)
				ui.HideUpdateAvailable()
				go func(beta bool) {
					if newTag, err := updater.CheckForUpdateWithChannel(version, beta); err == nil && newTag != "" {
						ui.ShowUpdateAvailable(newTag)
					}
				}(val)
			case val := <-uiActs.ToggleInhibitIdle:
				s := configMgr.GetSettings()
				s.InhibitIdleOnGame = val
				configMgr.SetSettings(s)
				pm.SyncGameMode()
				log.Printf("Gaming Mode idle inhibit: %v", val)
			case val := <-uiActs.ToggleAutoPauseMedia:
				s := configMgr.GetSettings()
				s.AutoPauseMedia = val
				configMgr.SetSettings(s)
				log.Printf("Gaming Mode auto-pause media: %v", val)
			case val := <-uiActs.TogglePerfPower:
				s := configMgr.GetSettings()
				s.PerformancePowerProfile = val
				configMgr.SetSettings(s)
				pm.SyncGameMode()
				log.Printf("Gaming Mode performance power profile: %v", val)
			case val := <-uiActs.ToggleDisableWiFiPS:
				s := configMgr.GetSettings()
				s.DisableWiFiPowerSave = val
				configMgr.SetSettings(s)
				pm.SyncGameMode()
				log.Printf("Gaming Mode disable Wi-Fi power save: %v", val)
			case val := <-uiActs.ToggleGamepadChords:
				s := configMgr.GetSettings()
				s.EnableGamepadChords = val
				configMgr.SetSettings(s)
				gpListener.SetEnabled(val)
			case bindings := <-uiActs.SetGamepadBindings:
				s := configMgr.GetSettings()
				s.GamepadBindings = bindings
				configMgr.SetSettings(s)
				gpListener.SetBindings(toGamepadBindings(bindings))
			case val := <-uiActs.TogglePause:
				pm.SetPaused(val)
				select {
				case refreshChan <- struct{}{}:
				default:
				}
				log.Printf("Presence %s", func() string {
					if val {
						return "paused"
					}
					return "resumed"
				}())
			case client := <-uiActs.SetDiscordClient:
				s := configMgr.GetSettings()
				s.DiscordClient = client
				configMgr.SetSettings(s)
				log.Printf("Preferred Discord client set to: %s", client)
			case gfnClient := <-uiActs.SetGFNClient:
				s := configMgr.GetSettings()
				s.GFNClient = gfnClient
				configMgr.SetSettings(s)
				log.Printf("Preferred GeForce NOW client set to: %s", gfnClient)
			case <-uiActs.UpdateClicked:
				go func() {
					includeBeta := updater.IsBetaChannel(configMgr.GetSettings().UpdateChannel)
					ui.ShowMessage(
						i18n.T("update_check_title", "Update Check"),
						i18n.T("update_downloading", "Downloading and verifying update..."),
					)
					res, err := updater.ApplyUpdateWithChannel(version, false, includeBeta)
					if err != nil {
						log.Printf("Warning: In-app update failed: %v (opening releases page)", err)
						ui.ShowMessage(
							i18n.T("update_check_title", "Update Check"),
							fmt.Sprintf(i18n.T("update_failed", "Automatic update failed (%s). Opening releases page..."), err.Error()),
						)
						openURL(updater.GetReleasesURL())
						return
					}
					if res.UpToDate {
						ui.ShowMessage(i18n.T("tray_title", "GeForce NOW Presence"), i18n.T("update_up_to_date", "You are on the latest version!"))
						return
					}
					ui.ShowMessage(
						i18n.T("tray_title", "GeForce NOW Presence"),
						fmt.Sprintf(i18n.T("update_applied", "Updated to %s! Restarting..."), res.TagName),
					)
					if res.NeedsRestart {
						restartApp()
					}
				}()
			case colors := <-uiActs.SetColor:
				s := configMgr.GetSettings()
				for k, v := range colors {
					if s.StatusColors == nil {
						s.StatusColors = make(map[string]string)
					}
					s.StatusColors[k] = v
				}
				configMgr.SetSettings(s)
				ui.RebuildIcons(s.StatusColors)
				log.Printf("Colors updated: %v", colors)
			case <-uiActs.CheckUpdates:
				log.Println("Manual update check requested")
				go func() {
					includeBeta := updater.IsBetaChannel(configMgr.GetSettings().UpdateChannel)
					newTag, err := updater.CheckForUpdateWithChannel(version, includeBeta)
					if err != nil {
						ui.ShowMessage(
							i18n.T("update_check_title", "Update Check"),
							fmt.Sprintf(i18n.T("update_check_error", "Error checking for updates: %s"), err.Error()),
						)
					} else if newTag != "" {
						ui.ShowUpdateAvailable(newTag)
					} else {
						ui.ShowMessage(i18n.T("tray_title", "GeForce NOW Presence"), i18n.T("update_up_to_date", "You are on the latest version!"))
					}
				}()
			}
		}
	}()

	// Background Update check
	go func() {
		// Wait a bit before checking so we don't slow down startup
		time.Sleep(3 * time.Second)
		includeBeta := updater.IsBetaChannel(configMgr.GetSettings().UpdateChannel)
		newTag, err := updater.CheckForUpdateWithChannel(version, includeBeta)
		if err == nil && newTag != "" {
			ui.ShowUpdateAvailable(newTag)
		}
	}()

	stop := make(chan struct{})
	go gpListener.Run(stop)
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		select {
		case <-sigChan:
			log.Printf("Received signal, shutting down")
		case <-uiActs.QuitChan:
			log.Printf("User requested exit via Tray")
		}
		close(stop)
	}()

	pm.Run(stop, globalOverrideChan, intervalChan, refreshChan)
	log.Println("GeForce NOW Rich Presence stopped")
}

func getPaths() (string, string, string) {
	// 1. Determine Config Dir (Always writeable for state/settings)
	xdgConfig := os.Getenv("XDG_CONFIG_HOME")
	if xdgConfig == "" {
		xdgConfig = filepath.Join(os.Getenv("HOME"), ".config")
	}
	userConfigDir := filepath.Join(xdgConfig, "geforcenow-presence")

	// 2. Determine State Dir (For logs according to XDG spec)
	xdgState := os.Getenv("XDG_STATE_HOME")
	if xdgState == "" {
		xdgState = filepath.Join(os.Getenv("HOME"), ".local", "state")
	}
	userStateDir := filepath.Join(xdgState, "geforcenow-presence")

	// 3. Determine Asset Dir (lang files, shared resources)
	// Priority:
	// - Local install (next to binary / .local)
	// - System install (/usr/share)
	// - User data/config fallbacks

	// Check next to executable (portable/local install)
	exe, _ := os.Executable()
	exeDir := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(exeDir, "lang")); err == nil {
		return userConfigDir, exeDir, userStateDir
	}

	// Check for user-level data dir (~/.local/share) before system-wide (/usr/share)
	// so local user installs (`make install`) override system package translations cleanly.
	xdgData := os.Getenv("XDG_DATA_HOME")
	if xdgData == "" {
		xdgData = filepath.Join(os.Getenv("HOME"), ".local", "share", "geforcenow-presence")
	} else {
		xdgData = filepath.Join(xdgData, "geforcenow-presence")
	}
	if _, err := os.Stat(filepath.Join(xdgData, "lang")); err == nil {
		return userConfigDir, xdgData, userStateDir
	}

	// Check for system-wide install (/usr/share)
	systemAssetDir := "/usr/share/geforcenow-presence"
	if _, err := os.Stat(filepath.Join(systemAssetDir, "lang")); err == nil {
		return userConfigDir, systemAssetDir, userStateDir
	}

	// Development/Legacy fallback (repo root or config dir)
	wd, _ := os.Getwd()
	if _, err := os.Stat(filepath.Join(wd, "lang")); err == nil {
		return userConfigDir, wd, userStateDir
	}
	if _, err := os.Stat(filepath.Join(userConfigDir, "lang")); err == nil {
		return userConfigDir, userConfigDir, userStateDir
	}

	return userConfigDir, ".", userStateDir
}

func rotateLogs(logPath string) {
	info, err := os.Stat(logPath)
	if err != nil {
		return // File doesn't exist yet
	}

	// 10MB limit
	const maxLogSize = 10 * 1024 * 1024
	if info.Size() > maxLogSize {
		rotatedPath := logPath + ".1"
		_ = os.Rename(logPath, rotatedPath)
	}
}

func acquireLock(lockFile string) bool {
	if info, err := os.Lstat(lockFile); err == nil {
		if !info.Mode().IsRegular() {
			return false
		}
		if data, err := os.ReadFile(lockFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
				if proc, err := os.FindProcess(pid); err == nil {
					if err := proc.Signal(syscall.Signal(0)); err == nil {
						return false
					}
				}
			}
		}
		_ = os.Remove(lockFile)
	}
	f, err := os.OpenFile(lockFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	_, writeErr := fmt.Fprintf(f, "%d", os.Getpid())
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(lockFile)
		return false
	}
	return true
}

func releaseLock(lockFile string) {
	_ = os.Remove(lockFile)
}

type writeCloser struct {
	w interface{ Write([]byte) (int, error) }
}

type multiWriter struct {
	writers []writeCloser
}

func (mw *multiWriter) Write(p []byte) (int, error) {
	for _, w := range mw.writers {
		_, _ = w.w.Write(p)
	}
	return len(p), nil
}

func restartApp() {
	cmd := exec.Command("systemctl", "--user", "--no-block", "restart", "geforcenow-presence")
	if err := cmd.Run(); err == nil {
		return
	}

	exe, _ := os.Executable()
	if err := exec.Command(exe).Start(); err != nil {
		log.Printf("Failed to start process: %v", err)
	}
	os.Exit(0)
}

func openConfigDir(path string) {
	openURL(path)
}

func openURL(url string) {
	if err := exec.Command("xdg-open", url).Start(); err != nil {
		log.Printf("Failed to open URL/Path: %v", err)
	}
}

func getLockFilePath() string {
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir != "" {
		if info, err := os.Stat(runtimeDir); err == nil && info.IsDir() {
			return filepath.Join(runtimeDir, "geforce_presence.lock")
		}
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("geforce_presence-%d.lock", os.Getuid()))
}

func toggleAutoStart(enable bool) {
	if _, err := exec.LookPath("systemctl"); err == nil {
		action := "disable"
		if enable {
			action = "enable"
		}
		cmd := exec.Command("systemctl", "--user", action, "geforcenow-presence")
		if err := cmd.Run(); err == nil {
			log.Printf("Auto-start %sd (systemd)", action)
			return
		}
	}

	// Fallback for non-systemd Linux sessions: XDG autostart desktop entry
	xdgConfig := os.Getenv("XDG_CONFIG_HOME")
	if xdgConfig == "" {
		xdgConfig = filepath.Join(os.Getenv("HOME"), ".config")
	}
	autostartDir := filepath.Join(xdgConfig, "autostart")
	desktopPath := filepath.Join(autostartDir, "geforcenow-presence.desktop")

	if !enable {
		if err := os.Remove(desktopPath); err != nil && !os.IsNotExist(err) {
			log.Printf("Failed to remove XDG autostart entry: %v", err)
		} else {
			log.Println("Auto-start disabled (XDG autostart)")
		}
		return
	}

	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "geforcenow-presence"
	}
	if err := os.MkdirAll(autostartDir, 0755); err != nil {
		log.Printf("Failed to create autostart dir: %v", err)
		return
	}
	entry := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=GeForce NOW Rich Presence\nComment=Discord Rich Presence for GeForce NOW\nExec=%s --delay 5\nTerminal=false\nX-GNOME-Autostart-enabled=true\n", exe)
	if err := os.WriteFile(desktopPath, []byte(entry), 0644); err != nil {
		log.Printf("Failed to write XDG autostart entry: %v", err)
	} else {
		log.Printf("Auto-start enabled (XDG autostart: %s)", desktopPath)
	}
}
