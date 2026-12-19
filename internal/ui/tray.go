package ui

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/getlantern/systray"
	"github.com/joshmckinney/geforcenow-presence/internal/config"
	"github.com/joshmckinney/geforcenow-presence/internal/i18n"
	"github.com/joshmckinney/geforcenow-presence/internal/updater"
)

// Actions represents the tray actions sent back to main
type Actions struct {
	OverrideChan        chan string
	ToggleConfigGFN     chan bool
	ToggleConfigDisc    chan bool
	ChangeLanguage      chan string
	SetInterval         chan int
	SetDelay            chan int
	OpenConfigDir       chan struct{}
	ToggleAutoStart     chan bool
	ToggleGameHistory   chan bool
	ToggleShowGFNStatus chan bool
	ToggleBrowserGFN    chan bool
	ToggleSteamButton   chan bool
	ToggleBetaUpdates   chan bool
	TogglePause         chan bool
	SetDiscordClient    chan string
	SetGFNClient        chan string
	UpdateClicked       chan struct{}
	CheckUpdates        chan struct{}
	SetColor            chan map[string]string
	QuitChan            chan struct{}
}

var acts Actions
var configMgr *config.Manager
var sysLangDir string
var mPlaying *systray.MenuItem
var mPause *systray.MenuItem
var mInterval *systray.MenuItem
var mDelay *systray.MenuItem
var mUpdate *systray.MenuItem
var appVersion string

// StartTray initializes and starts the system tray.
func StartTray(mgr *config.Manager, langDir, version string) Actions {
	configMgr = mgr
	sysLangDir = langDir
	appVersion = version
	acts = Actions{
		OverrideChan:        make(chan string, 1),
		ToggleConfigGFN:     make(chan bool, 1),
		ToggleConfigDisc:    make(chan bool, 1),
		ChangeLanguage:      make(chan string, 1),
		SetInterval:         make(chan int, 1),
		SetDelay:            make(chan int, 1),
		OpenConfigDir:       make(chan struct{}, 1),
		ToggleAutoStart:     make(chan bool, 1),
		ToggleGameHistory:   make(chan bool, 1),
		ToggleShowGFNStatus: make(chan bool, 1),
		ToggleBrowserGFN:    make(chan bool, 1),
		ToggleSteamButton:   make(chan bool, 1),
		ToggleBetaUpdates:   make(chan bool, 1),
		TogglePause:         make(chan bool, 1),
		SetDiscordClient:    make(chan string, 1),
		SetGFNClient:        make(chan string, 1),
		UpdateClicked:       make(chan struct{}, 1),
		CheckUpdates:        make(chan struct{}, 1),
		SetColor:            make(chan map[string]string, 1),
		QuitChan:            make(chan struct{}),
	}
	go systray.Run(onReady, onExit)
	return acts
}

// QuitTray exits the system tray.
func QuitTray() {
	systray.Quit()
}

// SetStatus updates the tray icon and tooltip based on the current state.
func SetStatus(state string, gameName string) {
	switch state {
	case "playing":
		systray.SetIcon(iconGreen)
		systray.SetTooltip(i18n.T("tooltip_playing", "GeForce NOW: Playing ") + gameName)
		if mPlaying != nil {
			mPlaying.SetTitle(i18n.T("status_playing", "Playing: ") + gameName)
			mPlaying.Show()
		}
	case "waiting":
		systray.SetIcon(iconYellow)
		systray.SetTooltip(i18n.T("tooltip_waiting", "GeForce NOW: Waiting for game..."))
		if mPlaying != nil {
			mPlaying.SetTitle(i18n.T("status_idle", "Status: Idle"))
			mPlaying.Show()
		}
	case "paused":
		systray.SetIcon(iconYellow)
		systray.SetTooltip(i18n.T("tooltip_paused", "GeForce NOW: Presence Paused"))
		if mPlaying != nil {
			mPlaying.SetTitle(i18n.T("status_paused", "Status: Paused"))
			mPlaying.Show()
		}
	case "error":
		systray.SetIcon(iconRed)
		systray.SetTooltip(i18n.T("tooltip_error", "GeForce NOW: Discord RPC Error"))
		if mPlaying != nil {
			mPlaying.SetTitle(i18n.T("status_error", "Status: Discord Error"))
			mPlaying.Show()
		}
	case "disconnected":
		systray.SetIcon(iconRed)
		systray.SetTooltip(i18n.T("tooltip_disconnected", "GeForce NOW: Not Running"))
		if mPlaying != nil {
			mPlaying.SetTitle(i18n.T("status_disconnected", "Status: Not Running"))
			mPlaying.Show()
		}
	}
}

func onReady() {
	systray.SetIcon(iconYellow)
	systray.SetTitle(i18n.T("tray_title", "GeForce NOW Presence"))
	systray.SetTooltip(i18n.T("tray_title", "GeForce NOW Presence"))

	mUpdate = systray.AddMenuItem(i18n.T("tray_update_available", "Update Available!"), "")
	mUpdate.Hide()

	mPlaying = systray.AddMenuItem(i18n.T("status_initializing", "Status: Initializing..."), "")
	mPlaying.Disable()
	// Always keep mPlaying visible now so the user can see what's going on
	mPlaying.Show()

	systray.AddSeparator()
	mForce := systray.AddMenuItem(i18n.T("tray_force_game", "Force Game Name..."), "")
	mClear := systray.AddMenuItem(i18n.T("tray_clear_override", "Clear Override"), "")
	mPause = systray.AddMenuItemCheckbox(i18n.T("tray_pause_presence", "Pause Presence"), "", false)

	systray.AddSeparator()
	mLogs := systray.AddMenuItem(i18n.T("tray_open_logs", "Open Logs"), "")

	systray.AddSeparator()
	mLanguage := systray.AddMenuItem(i18n.T("tray_language", "Language"), "")
	currLang := configMgr.GetSettings().Language
	if currLang == "" {
		currLang = i18n.DetectLanguageForDir("", sysLangDir)
	}

	langs := i18n.GetAvailableLanguages(sysLangDir)

	type langItem struct {
		code string
		name string
	}
	var sortedLangs []langItem
	for code, name := range langs {
		sortedLangs = append(sortedLangs, langItem{code, name})
	}
	sort.Slice(sortedLangs, func(i, j int) bool {
		return sortedLangs[i].name < sortedLangs[j].name
	})

	for _, l := range sortedLangs {
		item := mLanguage.AddSubMenuItemCheckbox(l.name, "", currLang == l.code)

		go func(menuItem *systray.MenuItem, langCode string) {
			for range menuItem.ClickedCh {
				if !menuItem.Checked() {
					acts.ChangeLanguage <- langCode
				}
			}
		}(item, l.code)
	}

	mConfig := systray.AddMenuItem(i18n.T("tray_config", "Configuration"), "")
	mStartGFN := mConfig.AddSubMenuItemCheckbox(i18n.T("config_start_gfn", "Start GeForce NOW on launch"), "", configMgr.GetSettings().StartGFNOnLaunch)
	mStartDisc := mConfig.AddSubMenuItemCheckbox(i18n.T("config_start_discord", "Start Discord on launch"), "", configMgr.GetSettings().StartDiscordOnLaunch)

	s := configMgr.GetSettings()
	mInterval = mConfig.AddSubMenuItem(fmt.Sprintf(i18n.T("tray_polling_interval", "Interval: %ds"), s.PollingInterval), "")
	mDelay = mConfig.AddSubMenuItem(fmt.Sprintf(i18n.T("tray_startup_delay", "Delay: %ds"), s.StartupDelay), "")

	mOpenConfig := mConfig.AddSubMenuItem(i18n.T("tray_open_config_dir", "Open Configuration Folder"), "")

	mColors := mConfig.AddSubMenuItem(i18n.T("tray_custom_colors", "Custom Status Colors"), "")
	mPlayCol := mColors.AddSubMenuItem(i18n.T("tray_color_playing", "Playing Color..."), "")
	mWaitCol := mColors.AddSubMenuItem(i18n.T("tray_color_waiting", "Idle Color..."), "")
	mErrCol := mColors.AddSubMenuItem(i18n.T("tray_color_error", "Error Color..."), "")

	mAutoStart := mConfig.AddSubMenuItemCheckbox(i18n.T("tray_auto_start", "Auto-start on Login"), "", isAutoStartEnabled())
	mHistory := mConfig.AddSubMenuItemCheckbox(i18n.T("config_enable_history", "Enable Game History (30-day log)"), "", configMgr.GetSettings().EnableGameHistory)
	mShowGFNStatus := mConfig.AddSubMenuItemCheckbox(i18n.T("config_show_gfn_status", "Show 'Playing on GeForce NOW' status"), "", configMgr.GetSettings().ShowPlayingOnGFN)
	mShowSteamBtn := mConfig.AddSubMenuItemCheckbox(i18n.T("config_show_steam_button", "Show 'View on Steam' button"), "", configMgr.GetSettings().ShowSteamButton)
	mDetectBrowser := mConfig.AddSubMenuItemCheckbox(i18n.T("config_detect_browser_gfn", "Detect GeForce NOW in Browser / PWA"), "", configMgr.GetSettings().DetectBrowserGFN)
	mBetaUpdates := mConfig.AddSubMenuItemCheckbox(i18n.T("config_beta_updates", "Include Pre-release Updates (Beta)"), "", updater.IsBetaChannel(s.UpdateChannel))

	mDiscordClient := mConfig.AddSubMenuItem(i18n.T("tray_discord_client", "Discord Client"), "")
	currClient := strings.ToLower(strings.TrimSpace(s.DiscordClient))
	if currClient == "" {
		currClient = "auto"
	}
	clientOptions := []struct {
		id    string
		label string
	}{
		{"auto", i18n.T("tray_discord_client_auto", "Auto")},
		{"discord", "Discord"},
		{"vesktop", "Vesktop"},
		{"equibop", "Equibop"},
		{"legcord", "Legcord"},
	}
	clientItems := make(map[string]*systray.MenuItem, len(clientOptions))
	for _, opt := range clientOptions {
		clientItems[opt.id] = mDiscordClient.AddSubMenuItemCheckbox(opt.label, "", currClient == opt.id)
	}
	for _, opt := range clientOptions {
		item := clientItems[opt.id]
		clientID := opt.id
		go func(mi *systray.MenuItem, cid string) {
			for range mi.ClickedCh {
				for k, other := range clientItems {
					if k == cid {
						other.Check()
					} else {
						other.Uncheck()
					}
				}
				acts.SetDiscordClient <- cid
			}
		}(item, clientID)
	}

	mGFNClient := mConfig.AddSubMenuItem(i18n.T("tray_gfn_client", "GeForce NOW Client"), "")
	currGFN := strings.ToLower(strings.TrimSpace(s.GFNClient))
	if currGFN == "" {
		currGFN = "auto"
	}
	gfnOptions := []struct {
		id    string
		label string
	}{
		{"auto", i18n.T("tray_discord_client_auto", "Auto")},
		{"flatpak", i18n.T("tray_gfn_client_flatpak", "Official Flatpak")},
		{"browser", i18n.T("tray_gfn_client_browser", "Browser (play.geforcenow.com)")},
		{"pwa", i18n.T("tray_gfn_client_pwa", "Browser PWA")},
		{"geforcenow-electron", "GeForce NOW Electron"},
	}
	gfnItems := make(map[string]*systray.MenuItem, len(gfnOptions))
	for _, opt := range gfnOptions {
		gfnItems[opt.id] = mGFNClient.AddSubMenuItemCheckbox(opt.label, "", currGFN == opt.id)
	}
	for _, opt := range gfnOptions {
		item := gfnItems[opt.id]
		gfnID := opt.id
		go func(mi *systray.MenuItem, gid string) {
			for range mi.ClickedCh {
				for k, other := range gfnItems {
					if k == gid {
						other.Check()
					} else {
						other.Uncheck()
					}
				}
				acts.SetGFNClient <- gid
			}
		}(item, gfnID)
	}

	mCheck := systray.AddMenuItem(i18n.T("tray_check_updates", "Check for Updates"), "")
	systray.AddSeparator()
	mVersion := systray.AddMenuItem(fmt.Sprintf(i18n.T("tray_version", "Version: %s"), appVersion), "")
	mVersion.Disable()
	mExit := systray.AddMenuItem(i18n.T("tray_exit", "Exit"), "")

	go func() {
		for {
			select {
			case <-mForce.ClickedCh:
				input := promptForString(i18n.T("force_game_prompt", "What game will you force today?"), "")
				if input != "" {
					acts.OverrideChan <- input
				}
			case <-mClear.ClickedCh:
				acts.OverrideChan <- ""
			case <-mPause.ClickedCh:
				val := !mPause.Checked()
				if val {
					mPause.Check()
				} else {
					mPause.Uncheck()
				}
				acts.TogglePause <- val
			case <-mLogs.ClickedCh:
				openLogs()
			case <-mStartGFN.ClickedCh:
				val := !mStartGFN.Checked()
				if val {
					mStartGFN.Check()
				} else {
					mStartGFN.Uncheck()
				}
				acts.ToggleConfigGFN <- val
			case <-mStartDisc.ClickedCh:
				val := !mStartDisc.Checked()
				if val {
					mStartDisc.Check()
				} else {
					mStartDisc.Uncheck()
				}
				acts.ToggleConfigDisc <- val
			case <-mInterval.ClickedCh:
				curr := configMgr.GetSettings().PollingInterval
				input := promptForString(i18n.T("tray_custom_prompt_interval", "Enter polling interval in seconds:"), strconv.Itoa(curr))
				if val, err := strconv.Atoi(input); err == nil && val > 0 {
					acts.SetInterval <- val
				}
			case <-mDelay.ClickedCh:
				curr := configMgr.GetSettings().StartupDelay
				input := promptForString(i18n.T("tray_custom_prompt_delay", "Enter startup delay in seconds:"), strconv.Itoa(curr))
				if val, err := strconv.Atoi(input); err == nil && val >= 0 {
					acts.SetDelay <- val
				}
			case <-mOpenConfig.ClickedCh:
				acts.OpenConfigDir <- struct{}{}
			case <-mAutoStart.ClickedCh:
				val := !mAutoStart.Checked()
				if val {
					mAutoStart.Check()
				} else {
					mAutoStart.Uncheck()
				}
				acts.ToggleAutoStart <- val
			case <-mHistory.ClickedCh:
				val := !mHistory.Checked()
				if val {
					mHistory.Check()
				} else {
					mHistory.Uncheck()
				}
				acts.ToggleGameHistory <- val
			case <-mShowGFNStatus.ClickedCh:
				val := !mShowGFNStatus.Checked()
				if val {
					mShowGFNStatus.Check()
				} else {
					mShowGFNStatus.Uncheck()
				}
				acts.ToggleShowGFNStatus <- val
			case <-mShowSteamBtn.ClickedCh:
				val := !mShowSteamBtn.Checked()
				if val {
					mShowSteamBtn.Check()
				} else {
					mShowSteamBtn.Uncheck()
				}
				acts.ToggleSteamButton <- val
			case <-mDetectBrowser.ClickedCh:
				val := !mDetectBrowser.Checked()
				if val {
					mDetectBrowser.Check()
				} else {
					mDetectBrowser.Uncheck()
				}
				acts.ToggleBrowserGFN <- val
			case <-mBetaUpdates.ClickedCh:
				val := !mBetaUpdates.Checked()
				if val {
					mBetaUpdates.Check()
				} else {
					mBetaUpdates.Uncheck()
				}
				acts.ToggleBetaUpdates <- val
			case <-mUpdate.ClickedCh:
				acts.UpdateClicked <- struct{}{}
			case <-mPlayCol.ClickedCh:
				curr := configMgr.GetSettings().StatusColors["playing"]
				if col := pickColor(curr); col != "" {
					acts.SetColor <- map[string]string{"playing": col}
				}
			case <-mWaitCol.ClickedCh:
				curr := configMgr.GetSettings().StatusColors["waiting"]
				if col := pickColor(curr); col != "" {
					acts.SetColor <- map[string]string{"waiting": col}
				}
			case <-mErrCol.ClickedCh:
				curr := configMgr.GetSettings().StatusColors["error"]
				if col := pickColor(curr); col != "" {
					acts.SetColor <- map[string]string{"error": col}
					acts.SetColor <- map[string]string{"disconnected": col}
				}
			case <-mCheck.ClickedCh:
				acts.CheckUpdates <- struct{}{}
			case <-mExit.ClickedCh:
				close(acts.QuitChan)
				return
			}
		}
	}()
}

// ShowUpdateAvailable makes the update menu item visible with a specific tag name.
func ShowUpdateAvailable(tagName string) {
	if mUpdate != nil {
		mUpdate.SetTitle(fmt.Sprintf(i18n.T("tray_update_to", "Update Available: %s"), tagName))
		mUpdate.Show()
	}
}

// HideUpdateAvailable hides the update menu item (for example when switching update channels).
func HideUpdateAvailable() {
	if mUpdate != nil {
		mUpdate.Hide()
	}
}

// ShowMessage shows a native desktop notification (falling back to notify-send / zenity).
func ShowMessage(title, msg string) {
	SendNotification(title, msg)
}

func pickColor(current string) string {
	if out, err := exec.Command("zenity", "--color-selection", "--color", current).Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("kdialog", "--getcolor", "--default", current).Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func onExit() {
	// Clean up if needed
}

// UpdateIntervalItems updates the label for the interval menu item.
func UpdateIntervalItems(current int) {
	if mInterval != nil {
		mInterval.SetTitle(fmt.Sprintf(i18n.T("tray_polling_interval", "Interval: %ds"), current))
	}
}

// UpdateDelayItems updates the label for the delay menu item.
func UpdateDelayItems(current int) {
	if mDelay != nil {
		mDelay.SetTitle(fmt.Sprintf(i18n.T("tray_startup_delay", "Delay: %ds"), current))
	}
}

// UpdatePauseItem syncs the tray Pause Presence checkbox state.
func UpdatePauseItem(paused bool) {
	if mPause == nil {
		return
	}
	if paused {
		mPause.Check()
	} else {
		mPause.Uncheck()
	}
}

func isAutoStartEnabled() bool {
	if _, err := exec.LookPath("systemctl"); err == nil {
		if exec.Command("systemctl", "--user", "is-enabled", "geforcenow-presence").Run() == nil {
			return true
		}
	}
	xdgConfig := os.Getenv("XDG_CONFIG_HOME")
	if xdgConfig == "" {
		xdgConfig = filepath.Join(os.Getenv("HOME"), ".config")
	}
	_, err := os.Stat(filepath.Join(xdgConfig, "autostart", "geforcenow-presence.desktop"))
	return err == nil
}

func promptForString(prompt string, defaultVal string) string {
	// Try zenity
	args := []string{"--entry", "--text", prompt}
	if defaultVal != "" {
		args = append(args, "--entry-text", defaultVal)
	}
	out, err := exec.Command("zenity", args...).Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	// Try kdialog
	out, err = exec.Command("kdialog", "--inputbox", prompt, defaultVal).Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func openLogs() {
	if configMgr == nil {
		return
	}
	logFile := filepath.Join(configMgr.GetStateDir(), "geforce_presence.log")
	if err := exec.Command("xdg-open", logFile).Start(); err != nil {
		log.Printf("❌ Failed to open log file: %v", err)
	}
}
