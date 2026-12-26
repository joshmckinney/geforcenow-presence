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
	"sync"

	"github.com/getlantern/systray"
	"github.com/joshmckinney/geforcenow-presence/internal/config"
	"github.com/joshmckinney/geforcenow-presence/internal/gamepad"
	"github.com/joshmckinney/geforcenow-presence/internal/i18n"
	"github.com/joshmckinney/geforcenow-presence/internal/updater"
)

// Actions represents the tray actions sent back to main.
type Actions struct {
	OverrideChan         chan string
	HideCurrentGame      chan struct{}
	FixGameTitle         chan string
	TestPresence         chan struct{}
	ToggleConfigGFN      chan bool
	ToggleConfigDisc     chan bool
	ChangeLanguage       chan string
	SetInterval          chan int
	SetDelay             chan int
	OpenConfigDir        chan struct{}
	ToggleAutoStart      chan bool
	ToggleGameHistory    chan bool
	ToggleShowGFNStatus  chan bool
	ToggleBrowserGFN     chan bool
	ToggleSteamButton    chan bool
	ToggleBetaUpdates    chan bool
	ToggleInhibitIdle    chan bool
	ToggleAutoPauseMedia chan bool
	TogglePerfPower      chan bool
	ToggleDisableWiFiPS  chan bool
	ToggleGamepadChords  chan bool
	SetGamepadBindings   chan config.GamepadBindings
	TogglePause          chan bool
	SetDiscordClient     chan string
	SetGFNClient         chan string
	UpdateClicked        chan struct{}
	CheckUpdates         chan struct{}
	SetColor             chan map[string]string
	QuitChan             chan struct{}
}

var acts Actions
var configMgr *config.Manager
var sysLangDir string
var mPlaying *systray.MenuItem
var mPause *systray.MenuItem
var mHideGame *systray.MenuItem
var mFixTitle *systray.MenuItem
var mInterval *systray.MenuItem
var mDelay *systray.MenuItem
var mUpdate *systray.MenuItem
var appVersion string
var currentGameMu sync.RWMutex
var currentGameName string

type buttonOption struct {
	id    string
	label string
}

var modifierButtonOptions = []buttonOption{
	{"guide", "Guide / Home"},
	{"select", "Back / Select"},
	{"start", "Start / Menu"},
	{"lb", "LB / L1"},
	{"rb", "RB / R1"},
	{"l3", "L3"},
	{"r3", "R3"},
	{"none", ""},
}

var actionButtonOptions = []buttonOption{
	{"lb", "LB / L1"},
	{"rb", "RB / R1"},
	{"select", "Back / Select"},
	{"start", "Start / Menu"},
	{"share", "Share / Capture"},
	{"a", "A / Cross"},
	{"b", "B / Circle"},
	{"x", "X / Square"},
	{"y", "Y / Triangle"},
	{"l3", "L3"},
	{"r3", "R3"},
	{"none", ""},
}

// StartTray initializes and starts the system tray.
func StartTray(mgr *config.Manager, langDir, version string) Actions {
	configMgr = mgr
	sysLangDir = langDir
	appVersion = version
	acts = Actions{
		OverrideChan:         make(chan string, 1),
		HideCurrentGame:      make(chan struct{}, 1),
		FixGameTitle:         make(chan string, 1),
		TestPresence:         make(chan struct{}, 1),
		ToggleConfigGFN:      make(chan bool, 1),
		ToggleConfigDisc:     make(chan bool, 1),
		ChangeLanguage:       make(chan string, 1),
		SetInterval:          make(chan int, 1),
		SetDelay:             make(chan int, 1),
		OpenConfigDir:        make(chan struct{}, 1),
		ToggleAutoStart:      make(chan bool, 1),
		ToggleGameHistory:    make(chan bool, 1),
		ToggleShowGFNStatus:  make(chan bool, 1),
		ToggleBrowserGFN:     make(chan bool, 1),
		ToggleSteamButton:    make(chan bool, 1),
		ToggleBetaUpdates:    make(chan bool, 1),
		ToggleInhibitIdle:    make(chan bool, 1),
		ToggleAutoPauseMedia: make(chan bool, 1),
		TogglePerfPower:      make(chan bool, 1),
		ToggleDisableWiFiPS:  make(chan bool, 1),
		ToggleGamepadChords:  make(chan bool, 1),
		SetGamepadBindings:   make(chan config.GamepadBindings, 1),
		TogglePause:          make(chan bool, 1),
		SetDiscordClient:     make(chan string, 1),
		SetGFNClient:         make(chan string, 1),
		UpdateClicked:        make(chan struct{}, 1),
		CheckUpdates:         make(chan struct{}, 1),
		SetColor:             make(chan map[string]string, 1),
		QuitChan:             make(chan struct{}),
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
	currentGameMu.Lock()
	if state == "playing" {
		currentGameName = gameName
	} else {
		currentGameName = ""
	}
	currentGameMu.Unlock()

	if mHideGame != nil {
		if state == "playing" && gameName != "" {
			mHideGame.Show()
		} else {
			mHideGame.Hide()
		}
	}
	if mFixTitle != nil {
		if state == "playing" && gameName != "" {
			mFixTitle.Show()
		} else {
			mFixTitle.Hide()
		}
	}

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

func resolvedBindings(b config.GamepadBindings) config.GamepadBindings {
	def := config.DefaultGamepadBindings()
	if gamepad.NormalizeButtonName(b.Modifier) == "" {
		b.Modifier = def.Modifier
	} else {
		b.Modifier = gamepad.NormalizeButtonName(b.Modifier)
	}
	if gamepad.NormalizeButtonName(b.QuickComms) == "" {
		b.QuickComms = def.QuickComms
	} else {
		b.QuickComms = gamepad.NormalizeButtonName(b.QuickComms)
	}
	if gamepad.NormalizeButtonName(b.MicMute) == "" {
		b.MicMute = def.MicMute
	} else {
		b.MicMute = gamepad.NormalizeButtonName(b.MicMute)
	}
	if gamepad.NormalizeButtonName(b.TogglePause) == "" {
		b.TogglePause = def.TogglePause
	} else {
		b.TogglePause = gamepad.NormalizeButtonName(b.TogglePause)
	}
	return b
}

func buttonLabelLocalized(btnID string) string {
	if gamepad.NormalizeButtonName(btnID) == "none" {
		return i18n.T("tray_gamepad_disabled", "Disabled")
	}
	return gamepad.ButtonDisplayLabel(btnID)
}

func onReady() {
	s := configMgr.GetSettings()

	systray.SetIcon(iconYellow)
	systray.SetTitle(i18n.T("tray_title", "GeForce NOW Presence"))
	systray.SetTooltip(i18n.T("tray_title", "GeForce NOW Presence"))

	mUpdate = systray.AddMenuItem(i18n.T("tray_update_available", "Update Available!"), "")
	mUpdate.Hide()

	mPlaying = systray.AddMenuItem(i18n.T("status_initializing", "Status: Initializing..."), "")
	mPlaying.Disable()
	mPlaying.Show()

	// ── Quick Controls ──
	systray.AddSeparator()
	mPause = systray.AddMenuItemCheckbox(i18n.T("tray_pause_presence", "Pause Presence"), "", false)
	mGamepadChords := systray.AddMenuItemCheckbox(i18n.T("tray_gamepad_shortcuts", "Gamepad Shortcuts"), "", s.EnableGamepadChords)

	bindings := resolvedBindings(s.GamepadBindings)
	var bindMu sync.Mutex
	mGamepadBindings := systray.AddMenuItem(i18n.T("tray_gamepad_bindings", "Gamepad Bindings"), "")

	modFmt := i18n.T("tray_gamepad_modifier", "Modifier: %s")
	commsFmt := i18n.T("tray_gamepad_comms", "Quick-Comms: %s")
	muteFmt := i18n.T("tray_gamepad_mute", "Mic Mute: %s")
	pauseFmt := i18n.T("tray_gamepad_pause", "Pause Presence: %s")

	mBindMod := mGamepadBindings.AddSubMenuItem(fmt.Sprintf(modFmt, buttonLabelLocalized(bindings.Modifier)), "")
	mBindComms := mGamepadBindings.AddSubMenuItem(fmt.Sprintf(commsFmt, buttonLabelLocalized(bindings.QuickComms)), "")
	mBindMute := mGamepadBindings.AddSubMenuItem(fmt.Sprintf(muteFmt, buttonLabelLocalized(bindings.MicMute)), "")
	mBindPause := mGamepadBindings.AddSubMenuItem(fmt.Sprintf(pauseFmt, buttonLabelLocalized(bindings.TogglePause)), "")
	mBindReset := mGamepadBindings.AddSubMenuItem(i18n.T("tray_gamepad_reset", "Reset to Defaults"), "")

	buildRadioBinding := func(parent *systray.MenuItem, titleFmt string, opts []buttonOption, initial string, onSelect func(string)) map[string]*systray.MenuItem {
		items := make(map[string]*systray.MenuItem, len(opts))
		for _, opt := range opts {
			lbl := opt.label
			if opt.id == "none" {
				lbl = i18n.T("tray_gamepad_disabled", "Disabled")
			}
			items[opt.id] = parent.AddSubMenuItemCheckbox(lbl, "", initial == opt.id)
		}
		for _, opt := range opts {
			mi := items[opt.id]
			btnID := opt.id
			go func(item *systray.MenuItem, id string) {
				for range item.ClickedCh {
					for k, other := range items {
						if k == id {
							other.Check()
						} else {
							other.Uncheck()
						}
					}
					parent.SetTitle(fmt.Sprintf(titleFmt, buttonLabelLocalized(id)))
					onSelect(id)
				}
			}(mi, btnID)
		}
		return items
	}

	modItems := buildRadioBinding(mBindMod, modFmt, modifierButtonOptions, bindings.Modifier, func(id string) {
		bindMu.Lock()
		bindings.Modifier = id
		out := bindings
		bindMu.Unlock()
		acts.SetGamepadBindings <- out
	})
	commsItems := buildRadioBinding(mBindComms, commsFmt, actionButtonOptions, bindings.QuickComms, func(id string) {
		bindMu.Lock()
		bindings.QuickComms = id
		out := bindings
		bindMu.Unlock()
		acts.SetGamepadBindings <- out
	})
	muteItems := buildRadioBinding(mBindMute, muteFmt, actionButtonOptions, bindings.MicMute, func(id string) {
		bindMu.Lock()
		bindings.MicMute = id
		out := bindings
		bindMu.Unlock()
		acts.SetGamepadBindings <- out
	})
	pauseItems := buildRadioBinding(mBindPause, pauseFmt, actionButtonOptions, bindings.TogglePause, func(id string) {
		bindMu.Lock()
		bindings.TogglePause = id
		out := bindings
		bindMu.Unlock()
		acts.SetGamepadBindings <- out
	})

	syncRadio := func(items map[string]*systray.MenuItem, selected string) {
		for k, item := range items {
			if k == selected {
				item.Check()
			} else {
				item.Uncheck()
			}
		}
	}

	// ── Game Overrides & Quick Fixes ──
	systray.AddSeparator()
	mForce := systray.AddMenuItem(i18n.T("tray_force_game", "Force Game Name..."), "")
	mFixTitle = systray.AddMenuItem(i18n.T("tray_fix_game_title", "Fix Game Title / Artwork..."), "")
	mFixTitle.Hide()
	mHideGame = systray.AddMenuItem(i18n.T("tray_hide_current_game", "Hide This Game"), "")
	mHideGame.Hide()
	mClear := systray.AddMenuItem(i18n.T("tray_clear_override", "Clear Override"), "")

	// ── Configuration (organized by topic, max 3 menu levels) ──
	systray.AddSeparator()
	mConfig := systray.AddMenuItem(i18n.T("tray_config", "Configuration"), "")

	// 1. Presence & Detection
	mPresenceCfg := mConfig.AddSubMenuItem(i18n.T("tray_cfg_presence", "Presence & Detection"), "")
	mShowGFNStatus := mPresenceCfg.AddSubMenuItemCheckbox(i18n.T("config_show_gfn_status", "Show 'Playing on GeForce NOW' status"), "", s.ShowPlayingOnGFN)
	mShowSteamBtn := mPresenceCfg.AddSubMenuItemCheckbox(i18n.T("config_show_steam_button", "Show 'View on Steam' button"), "", s.ShowSteamButton)
	mDetectBrowser := mPresenceCfg.AddSubMenuItemCheckbox(i18n.T("config_detect_browser_gfn", "Detect GeForce NOW in Browser / PWA"), "", s.DetectBrowserGFN)
	mHistory := mPresenceCfg.AddSubMenuItemCheckbox(i18n.T("config_enable_history", "Enable Game History (30-day log)"), "", s.EnableGameHistory)
	mInterval = mPresenceCfg.AddSubMenuItem(fmt.Sprintf(i18n.T("tray_polling_interval", "Interval: %ds"), s.PollingInterval), "")
	mTestRPC := mPresenceCfg.AddSubMenuItem(i18n.T("tray_test_presence", "Test Discord Presence"), "")

	// 2. Gaming Mode
	mGamingMode := mConfig.AddSubMenuItem(i18n.T("tray_gaming_mode", "Gaming Mode"), "")
	mInhibitIdle := mGamingMode.AddSubMenuItemCheckbox(i18n.T("config_inhibit_idle", "Prevent Screen Lock While Gaming"), "", s.InhibitIdleOnGame)
	mAutoPauseMedia := mGamingMode.AddSubMenuItemCheckbox(i18n.T("config_auto_pause_media", "Auto-Pause Music While Gaming"), "", s.AutoPauseMedia)
	mPerfPower := mGamingMode.AddSubMenuItemCheckbox(i18n.T("config_perf_power", "Performance Power Profile"), "", s.PerformancePowerProfile)
	mDisableWiFiPS := mGamingMode.AddSubMenuItemCheckbox(i18n.T("config_disable_wifi_ps", "Disable Wi-Fi Power Save"), "", s.DisableWiFiPowerSave)

	// 3. Startup & Launch
	mStartupCfg := mConfig.AddSubMenuItem(i18n.T("tray_cfg_startup", "Startup & Launch"), "")
	mAutoStart := mStartupCfg.AddSubMenuItemCheckbox(i18n.T("tray_auto_start", "Auto-start on Login"), "", isAutoStartEnabled())
	mStartGFN := mStartupCfg.AddSubMenuItemCheckbox(i18n.T("config_start_gfn", "Start GeForce NOW on launch"), "", s.StartGFNOnLaunch)
	mStartDisc := mStartupCfg.AddSubMenuItemCheckbox(i18n.T("config_start_discord", "Start Discord on launch"), "", s.StartDiscordOnLaunch)
	mDelay = mStartupCfg.AddSubMenuItem(fmt.Sprintf(i18n.T("tray_startup_delay", "Delay: %ds"), s.StartupDelay), "")

	// 3. Discord Client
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

	// 4. GeForce NOW Client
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

	// 5. Custom Status Colors
	mColors := mConfig.AddSubMenuItem(i18n.T("tray_custom_colors", "Custom Status Colors"), "")
	mPlayCol := mColors.AddSubMenuItem(i18n.T("tray_color_playing", "Playing Color..."), "")
	mWaitCol := mColors.AddSubMenuItem(i18n.T("tray_color_waiting", "Idle Color..."), "")
	mErrCol := mColors.AddSubMenuItem(i18n.T("tray_color_error", "Error Color..."), "")

	// 6. Language
	mLanguage := mConfig.AddSubMenuItem(i18n.T("tray_language", "Language"), "")
	currLang := s.Language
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

	// 7. Open Config Folder
	mOpenConfig := mConfig.AddSubMenuItem(i18n.T("tray_open_config_dir", "Open Configuration Folder"), "")

	// ── Utilities & Updates ──
	mLogs := systray.AddMenuItem(i18n.T("tray_open_logs", "Open Logs"), "")
	mUpdates := systray.AddMenuItem(i18n.T("tray_updates", "Updates"), "")
	mVersion := mUpdates.AddSubMenuItem(fmt.Sprintf(i18n.T("tray_version", "Version: %s"), appVersion), "")
	mVersion.Disable()
	mCheck := mUpdates.AddSubMenuItem(i18n.T("tray_check_updates", "Check for Updates"), "")
	mBetaUpdates := mUpdates.AddSubMenuItemCheckbox(i18n.T("config_beta_updates", "Include Pre-release Updates (Beta)"), "", updater.IsBetaChannel(s.UpdateChannel))
	systray.AddSeparator()
	mExit := systray.AddMenuItem(i18n.T("tray_exit", "Exit"), "")

	go func() {
		for {
			select {
			case <-mForce.ClickedCh:
				input := promptForString(i18n.T("force_game_prompt", "What game will you force today?"), "")
				if input != "" {
					acts.OverrideChan <- input
				}
			case <-mFixTitle.ClickedCh:
				currentGameMu.RLock()
				cur := currentGameName
				currentGameMu.RUnlock()
				input := promptForString(i18n.T("fix_game_title_prompt", "Enter the corrected game title (saved permanently):"), cur)
				if input != "" {
					acts.FixGameTitle <- input
				}
			case <-mHideGame.ClickedCh:
				acts.HideCurrentGame <- struct{}{}
			case <-mClear.ClickedCh:
				acts.OverrideChan <- ""
			case <-mTestRPC.ClickedCh:
				acts.TestPresence <- struct{}{}
			case <-mPause.ClickedCh:
				val := !mPause.Checked()
				if val {
					mPause.Check()
				} else {
					mPause.Uncheck()
				}
				acts.TogglePause <- val
			case <-mGamepadChords.ClickedCh:
				val := !mGamepadChords.Checked()
				if val {
					mGamepadChords.Check()
				} else {
					mGamepadChords.Uncheck()
				}
				acts.ToggleGamepadChords <- val
			case <-mBindReset.ClickedCh:
				def := config.DefaultGamepadBindings()
				bindMu.Lock()
				bindings = def
				bindMu.Unlock()
				syncRadio(modItems, def.Modifier)
				syncRadio(commsItems, def.QuickComms)
				syncRadio(muteItems, def.MicMute)
				syncRadio(pauseItems, def.TogglePause)
				mBindMod.SetTitle(fmt.Sprintf(modFmt, buttonLabelLocalized(def.Modifier)))
				mBindComms.SetTitle(fmt.Sprintf(commsFmt, buttonLabelLocalized(def.QuickComms)))
				mBindMute.SetTitle(fmt.Sprintf(muteFmt, buttonLabelLocalized(def.MicMute)))
				mBindPause.SetTitle(fmt.Sprintf(pauseFmt, buttonLabelLocalized(def.TogglePause)))
				acts.SetGamepadBindings <- def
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
			case <-mInhibitIdle.ClickedCh:
				val := !mInhibitIdle.Checked()
				if val {
					mInhibitIdle.Check()
				} else {
					mInhibitIdle.Uncheck()
				}
				acts.ToggleInhibitIdle <- val
			case <-mAutoPauseMedia.ClickedCh:
				val := !mAutoPauseMedia.Checked()
				if val {
					mAutoPauseMedia.Check()
				} else {
					mAutoPauseMedia.Uncheck()
				}
				acts.ToggleAutoPauseMedia <- val
			case <-mPerfPower.ClickedCh:
				val := !mPerfPower.Checked()
				if val {
					mPerfPower.Check()
				} else {
					mPerfPower.Uncheck()
				}
				acts.TogglePerfPower <- val
			case <-mDisableWiFiPS.ClickedCh:
				val := !mDisableWiFiPS.Checked()
				if val {
					mDisableWiFiPS.Check()
				} else {
					mDisableWiFiPS.Uncheck()
				}
				acts.ToggleDisableWiFiPS <- val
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
	args := []string{"--entry", "--text", prompt}
	if defaultVal != "" {
		args = append(args, "--entry-text", defaultVal)
	}
	out, err := exec.Command("zenity", args...).Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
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
		log.Printf("Failed to open log file: %v", err)
	}
}
