package presence

import (
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/joshmckinney/geforcenow-presence/internal/config"
	"github.com/joshmckinney/geforcenow-presence/internal/detector"
	"github.com/joshmckinney/geforcenow-presence/internal/discord"
	"github.com/joshmckinney/geforcenow-presence/internal/gamemode"
	"github.com/joshmckinney/geforcenow-presence/internal/i18n"
	"github.com/joshmckinney/geforcenow-presence/internal/launcher"
	"github.com/joshmckinney/geforcenow-presence/internal/metadata"
	"github.com/joshmckinney/geforcenow-presence/internal/ui"
)

const defaultClientID = "1095416975028650046"

// StatusSnapshot represents a thread-safe snapshot of the current presence state.
type StatusSnapshot struct {
	State       string `json:"state"`
	Game        string `json:"game"`
	ElapsedSecs int64  `json:"elapsed_secs"`
	Paused      bool   `json:"paused"`
	ClientID    string `json:"client_id,omitempty"`
	Override    string `json:"override,omitempty"`
	Method      string `json:"method,omitempty"`
}

// Manager handles the main presence monitoring loop.
type Manager struct {
	mu               sync.RWMutex
	configMgr        *config.Manager
	detector         *detector.Detector
	appsCache        *discord.AppsCache
	launcher         *launcher.DummyLauncher
	gameMode         *gamemode.Controller
	rpc              *discord.RPC
	interval         time.Duration
	lastGame         string
	lastDetectedGame string
	lastImageURL     string
	lastStoreURL     string
	lastStoreSource  string
	lastClientID     string
	overrideGame     string
	startTime        int64
	lastLogMsg       string
	dummyPID         int
	paused           bool
	currentState     string
	lastEmittedGame  string
	buttonsRejected  bool
	onStatusChange   func(StatusSnapshot)
}

// SetOnStatusChange registers a callback invoked whenever presence state or active game changes.
func (m *Manager) SetOnStatusChange(fn func(StatusSnapshot)) {
	m.mu.Lock()
	m.onStatusChange = fn
	m.mu.Unlock()
}

// Snapshot returns a thread-safe snapshot of the current presence manager state.
func (m *Manager) Snapshot() StatusSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	state := m.currentState
	if state == "" {
		state = "initializing"
	}
	var elapsed int64
	if m.startTime > 0 && state == "playing" {
		elapsed = time.Now().Unix() - m.startTime
		if elapsed < 0 {
			elapsed = 0
		}
	}
	method := ""
	if m.detector != nil {
		method = m.detector.LastMethod()
	}
	return StatusSnapshot{
		State:       state,
		Game:        m.lastGame,
		ElapsedSecs: elapsed,
		Paused:      m.paused,
		ClientID:    m.lastClientID,
		Override:    m.overrideGame,
		Method:      method,
	}
}

func (m *Manager) updateState(state, game string) {
	ui.SetStatus(state, game)

	m.mu.Lock()
	changed := m.currentState != state || m.lastEmittedGame != game
	m.currentState = state
	m.lastEmittedGame = game
	cb := m.onStatusChange
	m.mu.Unlock()

	if changed && cb != nil {
		cb(m.Snapshot())
	}
}

// SetPaused pauses or resumes Discord Rich Presence broadcasting.
func (m *Manager) SetPaused(paused bool) {
	m.mu.Lock()
	m.paused = paused
	m.mu.Unlock()
}

// IsPaused returns true if presence broadcasting is currently paused.
func (m *Manager) IsPaused() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.paused
}

// New creates a new presence manager.
func New(configMgr *config.Manager, det *detector.Detector, appsCache *discord.AppsCache, interval time.Duration) *Manager {
	return &Manager{
		configMgr: configMgr,
		detector:  det,
		appsCache: appsCache,
		launcher:  launcher.NewDummyLauncher(),
		gameMode:  gamemode.New(),
		interval:  interval,
	}
}

// SyncGameMode updates live Gaming Rig Mode settings while a game is currently running.
func (m *Manager) SyncGameMode() {
	if m.gameMode == nil || m.configMgr == nil {
		return
	}
	m.gameMode.SyncConfig(toGameModeConfig(m.configMgr.GetSettings()))
}

func toGameModeConfig(s config.AppSettings) gamemode.Config {
	return gamemode.Config{
		InhibitIdle:             s.InhibitIdleOnGame,
		AutoPauseMedia:          s.AutoPauseMedia,
		AutoResumeMedia:         s.AutoResumeMedia,
		PerformancePowerProfile: s.PerformancePowerProfile,
		DisableWiFiPowerSave:    s.DisableWiFiPowerSave,
		OnGameStartCommand:      s.OnGameStartCommand,
		OnGameStopCommand:       s.OnGameStopCommand,
	}
}

// DetectedGame returns the raw auto-detected game title (before game_overrides), or the current game name.
func (m *Manager) DetectedGame() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.lastDetectedGame != "" {
		return m.lastDetectedGame
	}
	return m.lastGame
}

// InvalidateAndRefresh clears cached artwork and forces a fresh metadata + Discord match lookup.
func (m *Manager) InvalidateAndRefresh(names ...string) {
	for _, n := range names {
		if strings.TrimSpace(n) != "" {
			metadata.Invalidate(n)
		}
	}
	m.mu.Lock()
	m.lastGame = ""
	m.lastImageURL = ""
	m.lastStoreURL = ""
	m.lastStoreSource = ""
	m.mu.Unlock()
}

// TestPresence sends a brief test Rich Presence payload over Discord/Vesktop IPC to verify connectivity.
// Returns the connected IPC socket path on success. If onDone is non-nil, it is invoked after the
// temporary test payload is cleared so any active game presence can be immediately restored.
func (m *Manager) TestPresence(onDone func()) (string, error) {
	var settings config.AppSettings
	if m.configMgr != nil {
		settings = m.configMgr.GetSettings()
	}
	clientID := resolveDefaultClientID(settings)

	testRPC := discord.NewRPC(clientID)
	if err := testRPC.Connect(); err != nil {
		return "", err
	}
	socketPath := testRPC.SocketPath()

	activity := &discord.Activity{
		Details:    i18n.T("test_presence_details", "GeForce NOW Presence Test"),
		State:      resolveGFNStatus(settings),
		LargeImage: "geforce_now",
		LargeText:  "GeForce NOW",
		StartTime:  time.Now().Unix(),
	}
	if err := testRPC.SetActivity(os.Getpid(), activity); err != nil {
		testRPC.Close()
		return "", err
	}

	go func() {
		time.Sleep(8 * time.Second)
		_ = testRPC.ClearActivity(os.Getpid())
		testRPC.Close()
		if onDone != nil {
			onDone()
		}
	}()

	return socketPath, nil
}

// Run starts the presence monitoring loop. Blocks until stop is signaled.
func (m *Manager) Run(stop <-chan struct{}, overrideChan <-chan string, intervalChan <-chan time.Duration, refreshChan <-chan struct{}) {
	log.Println("Starting presence monitor...")

	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	windowEvents := make(chan struct{}, 4)
	m.detector.Watch(stop, windowEvents)

	var debounceTimer *time.Timer
	var debounceCh <-chan time.Time

	m.check()

	for {
		select {
		case override := <-overrideChan:
			m.mu.Lock()
			m.overrideGame = override
			m.mu.Unlock()
			if override != "" {
				log.Printf("Manual game override activated: %s", override)
			} else {
				log.Println("Manual override cleared. Resuming auto-detection.")
			}
			m.check()
		case newInterval := <-intervalChan:
			if newInterval > 0 {
				m.interval = newInterval
				ticker.Reset(newInterval)
				log.Printf("Presence polling interval updated live to %v", newInterval)
			}
		case <-refreshChan:
			m.check()
		case <-windowEvents:
			// Coalesce rapid title/focus bursts into a single immediate check
			if debounceTimer == nil {
				debounceTimer = time.NewTimer(150 * time.Millisecond)
				debounceCh = debounceTimer.C
			} else {
				debounceTimer.Reset(150 * time.Millisecond)
			}
		case <-debounceCh:
			debounceTimer = nil
			debounceCh = nil
			m.check()
		case <-ticker.C:
			m.check()
		case <-stop:
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			log.Println("Stopping presence monitor...")
			m.cleanup()
			return
		}
	}
}

func (m *Manager) check() {
	var gameName string

	if m.IsPaused() {
		if m.lastGame != "" || m.rpc != nil {
			log.Println("Presence paused, clearing Discord activity")
			m.clearPresence()
			m.mu.Lock()
			m.lastGame = ""
			m.lastDetectedGame = ""
			m.lastImageURL = ""
			m.lastStoreURL = ""
			m.lastStoreSource = ""
			m.lastClientID = ""
			m.startTime = 0
			m.buttonsRejected = false
			m.mu.Unlock()
		}
		if m.gameMode != nil {
			m.gameMode.Deactivate(toGameModeConfig(m.configMgr.GetSettings()))
		}
		m.updateState("paused", "")
		m.logOnce("Presence is paused")
		return
	}

	// Single-pass GFN running + active game detection (supports native Flatpak & Browser/PWA)
	gfnRunning, detectedGame := m.detector.DetectState()
	settings := m.configMgr.GetSettings()

	if !gfnRunning {
		if m.lastGame != "" {
			log.Println("GFN closed, clearing presence")
			m.clearPresence()
			m.mu.Lock()
			m.lastGame = ""
			m.lastDetectedGame = ""
			m.lastImageURL = ""
			m.lastStoreURL = ""
			m.lastStoreSource = ""
			m.lastClientID = ""
			m.startTime = 0
			m.buttonsRejected = false
			m.mu.Unlock()
		}
		if m.gameMode != nil {
			m.gameMode.Deactivate(toGameModeConfig(settings))
		}
		m.updateState("disconnected", "")
		m.logOnce("GeForce NOW is not running")
		return
	}

	// Check if Discord (or a compatible client like Vesktop/Equibop, or a live arRPC socket) is running
	if !launcher.IsDiscordRunning() && !discord.HasLiveSocket() {
		if m.rpc != nil {
			m.rpc.Close()
			m.rpc = nil
		}
		if detectedGame != "" {
			if m.gameMode != nil {
				m.gameMode.Activate(detectedGame, toGameModeConfig(settings))
			}
		} else if m.gameMode != nil {
			m.gameMode.Deactivate(toGameModeConfig(settings))
		}
		m.updateState("error", "")
		m.logOnce("Discord / Vesktop is not running")
		return
	}

	// GFN is running, now check for a game
	m.mu.Lock()
	m.lastDetectedGame = detectedGame
	override := m.overrideGame
	m.mu.Unlock()
	if override != "" {
		gameName = override
	} else {
		gameName = applyGameOverride(detectedGame, settings.GameOverrides)
		if gameName != "" && isGameIgnored(gameName, settings.IgnoredGames) {
			m.logOnce("Ignoring game per ignored_games config: " + gameName)
			gameName = ""
		}
	}

	if gameName == "" {
		if m.lastGame != "" {
			log.Println("Game ended, clearing presence")
			m.clearPresence()
			m.mu.Lock()
			m.lastGame = ""
			m.lastImageURL = ""
			m.lastStoreURL = ""
			m.lastStoreSource = ""
			m.lastClientID = ""
			m.startTime = 0
			m.buttonsRejected = false
			m.mu.Unlock()
		}

		if detectedGame == "" && m.gameMode != nil {
			m.gameMode.Deactivate(toGameModeConfig(settings))
		} else if detectedGame != "" && m.gameMode != nil {
			m.gameMode.Activate(detectedGame, toGameModeConfig(settings))
		}

		m.updateState("waiting", "")
		m.logOnce("Waiting for GeForce NOW game...")
		return
	}

	if m.gameMode != nil {
		m.gameMode.Activate(gameName, toGameModeConfig(settings))
	}

	gameChanged := gameName != m.lastGame

	if gameChanged {
		log.Printf("Game detected: %s", gameName)
		m.mu.Lock()
		m.startTime = time.Now().Unix()
		m.lastGame = gameName
		m.buttonsRejected = false
		m.mu.Unlock()

		fallbackClientID := resolveDefaultClientID(settings)
		newClientID := fallbackClientID
		discordIconURL := ""
		match := m.appsCache.FindMatchAutoApply(gameName)
		if match != nil {
			newClientID = match.ID
			discordIconURL = match.IconURL
			log.Printf("Found native Discord match: %s (client_id: %s)", match.Name, match.ID)

			// If we have an executable name, start the dummy process (if enabled)
			if match.Exe != "" && settings.EnableGameHistory {
				pid, err := m.launcher.Start(match.Exe)
				if err != nil {
					log.Printf("Warning: Failed to start dummy process: %v", err)
					m.dummyPID = 0
				} else {
					m.dummyPID = pid
				}
			} else {
				m.launcher.Stop()
				m.dummyPID = 0
			}
		} else {
			m.launcher.Stop()
			m.dummyPID = 0
		}

		meta := metadata.Resolve(gameName, discordIconURL)
		m.lastImageURL = meta.ImageURL
		m.lastStoreURL = meta.StoreURL
		m.lastStoreSource = meta.Source

		if m.lastClientID != newClientID && m.rpc != nil {
			m.rpc.Close()
			m.rpc = nil
		}
		m.mu.Lock()
		m.lastClientID = newClientID
		m.mu.Unlock()
	}

	fallbackClientID := resolveDefaultClientID(settings)

	// Connect RPC if needed
	if m.rpc == nil || !m.rpc.IsConnected() {
		clientID := m.lastClientID
		if clientID == "" {
			clientID = fallbackClientID
		}
		m.rpc = discord.NewRPC(clientID)
		if err := m.rpc.Connect(); err != nil {
			log.Printf("Error: Discord RPC connection failed: %v", err)
			m.rpc = nil
			m.updateState("error", "")
			return
		}
		log.Printf("Connected to Discord RPC with client_id=%s", clientID)
	}

	// Always update activity if we have a game to ensure connection remains alive
	// and we detect Discord closure promptly.
	if gameName != "" {
		details := gameName
		largeImage := m.lastImageURL
		largeText := gameName
		smallImage := ""
		smallText := ""
		if m.lastClientID != fallbackClientID {
			// If we are using the native client ID, Discord already displays the game name
			// as the top-level header. We don't want to duplicate it.
			details = ""
			// Do not send the default app's "geforce_now" asset key to a native game app;
			// omitting LargeImage lets Discord display the official game's native artwork.
			if largeImage == "geforce_now" {
				largeImage = ""
				largeText = ""
			}
		} else if largeImage != "" && largeImage != "geforce_now" {
			// Show the GeForce NOW badge overlay when using our default app with custom box art
			smallImage = "geforce_now"
			smallText = "GeForce NOW"
		}

		state := resolveGFNStatus(settings)

		var buttons []discord.Button
		if settings.ShowSteamButton && m.lastStoreURL != "" && !m.buttonsRejected {
			btnLabel := i18n.T("presence_view_on_steam", "View on Steam")
			if m.lastStoreSource == "gog" {
				btnLabel = i18n.T("presence_view_on_gog", "View on GOG")
			}
			buttons = append(buttons, discord.Button{
				Label: btnLabel,
				URL:   m.lastStoreURL,
			})
		}

		activity := &discord.Activity{
			Details:    details,
			State:      state,
			LargeImage: largeImage,
			LargeText:  largeText,
			SmallImage: smallImage,
			SmallText:  smallText,
			StartTime:  m.startTime,
			Buttons:    buttons,
		}

		pid := m.dummyPID
		if pid == 0 {
			pid = os.Getpid()
		}

		err := m.rpc.SetActivity(pid, activity)
		if err != nil && len(activity.Buttons) > 0 {
			var ipcErr *discord.IPCError
			if errors.As(err, &ipcErr) {
				log.Printf("Warning: Discord rejected RPC buttons (%v); retrying without buttons", ipcErr)
				m.buttonsRejected = true
				activity.Buttons = nil
				err = m.rpc.SetActivity(pid, activity)
			}
		}

		if err != nil {
			log.Printf("Error updating presence: %v", err)
			log.Println("Discord connection lost or socket error, will reconnect...")
			m.rpc.Close()
			m.rpc = nil
		} else {
			log.Printf("Discord Presence updated for: %s (PID: %d)", gameName, pid)
			m.updateState("playing", gameName)
		}
	}
}

func (m *Manager) clearPresence() {
	if m.rpc != nil {
		pid := m.dummyPID
		if pid == 0 {
			pid = os.Getpid()
		}
		if err := m.rpc.ClearActivity(pid); err != nil {
			log.Printf("Error clearing presence: %v", err)
		}
	}
	m.launcher.Stop()
	m.dummyPID = 0
}

func (m *Manager) cleanup() {
	if m.gameMode != nil && m.configMgr != nil {
		m.gameMode.Deactivate(toGameModeConfig(m.configMgr.GetSettings()))
	}
	if m.rpc != nil {
		m.clearPresence()
		m.rpc.Close()
		m.rpc = nil
	}
}

func resolveDefaultClientID(settings config.AppSettings) string {
	if custom := strings.TrimSpace(settings.CustomClientID); custom != "" {
		return custom
	}
	return defaultClientID
}

func applyGameOverride(gameName string, overrides map[string]string) string {
	target := strings.TrimSpace(gameName)
	if target == "" || len(overrides) == 0 {
		return gameName
	}
	if mapped, ok := overrides[target]; ok && strings.TrimSpace(mapped) != "" {
		return strings.TrimSpace(mapped)
	}
	for k, v := range overrides {
		if strings.EqualFold(target, strings.TrimSpace(k)) && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return gameName
}

func isGameIgnored(gameName string, ignored []string) bool {
	target := strings.TrimSpace(gameName)
	if target == "" {
		return false
	}
	for _, entry := range ignored {
		if strings.EqualFold(target, strings.TrimSpace(entry)) {
			return true
		}
	}
	return false
}

func resolveGFNStatus(settings config.AppSettings) string {
	if !settings.ShowPlayingOnGFN {
		return ""
	}
	if custom := strings.TrimSpace(settings.CustomGFNStatus); custom != "" {
		return custom
	}
	return i18n.T("presence_playing_on_gfn", "Playing on GeForce NOW")
}

func (m *Manager) logOnce(msg string) {
	if msg != m.lastLogMsg {
		log.Println(msg)
		m.lastLogMsg = msg
	}
}
