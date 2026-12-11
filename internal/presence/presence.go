package presence

import (
	"log"
	"os"
	"strings"
	"time"

	"github.com/joshmckinney/geforcenow-presence/internal/config"
	"github.com/joshmckinney/geforcenow-presence/internal/detector"
	"github.com/joshmckinney/geforcenow-presence/internal/discord"
	"github.com/joshmckinney/geforcenow-presence/internal/i18n"
	"github.com/joshmckinney/geforcenow-presence/internal/launcher"
	"github.com/joshmckinney/geforcenow-presence/internal/metadata"
	"github.com/joshmckinney/geforcenow-presence/internal/ui"
)

const defaultClientID = "1095416975028650046"

// Manager handles the main presence monitoring loop.
type Manager struct {
	configMgr    *config.Manager
	detector     *detector.Detector
	appsCache    *discord.AppsCache
	launcher     *launcher.DummyLauncher
	rpc          *discord.RPC
	interval     time.Duration
	lastGame     string
	lastImageURL string
	lastClientID string
	overrideGame string
	startTime    int64
	lastLogMsg   string
	dummyPID     int
}

// New creates a new presence manager.
func New(configMgr *config.Manager, det *detector.Detector, appsCache *discord.AppsCache, interval time.Duration) *Manager {
	return &Manager{
		configMgr: configMgr,
		detector:  det,
		appsCache: appsCache,
		launcher:  launcher.NewDummyLauncher(),
		interval:  interval,
	}
}

// Run starts the presence monitoring loop. Blocks until stop is signaled.
func (m *Manager) Run(stop <-chan struct{}, overrideChan <-chan string, intervalChan <-chan time.Duration, refreshChan <-chan struct{}) {
	log.Println("🟢 Starting presence monitor...")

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
			m.overrideGame = override
			if override != "" {
				log.Printf("📥 Manual game override activated: %s", override)
			} else {
				log.Println("📥 Manual override cleared. Resuming auto-detection.")
			}
			m.check()
		case newInterval := <-intervalChan:
			if newInterval > 0 {
				m.interval = newInterval
				ticker.Reset(newInterval)
				log.Printf("⏱️ Presence polling interval updated live to %v", newInterval)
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
			log.Println("🛑 Stopping presence monitor...")
			m.cleanup()
			return
		}
	}
}

func (m *Manager) check() {
	var gameName string

	// Single-pass GFN running + active game detection (supports native Flatpak & Browser/PWA)
	gfnRunning, detectedGame := m.detector.DetectState()

	if !gfnRunning {
		if m.lastGame != "" {
			log.Println("🎮 GFN closed, clearing presence")
			m.clearPresence()
			m.lastGame = ""
			m.lastImageURL = ""
			m.lastClientID = ""
			m.startTime = 0
		}
		ui.SetStatus("disconnected", "")
		m.logOnce("⚠️ GeForce NOW is not running")
		return
	}

	// Check if Discord (or a compatible client like Vesktop/Equibop, or a live arRPC socket) is running
	if !launcher.IsDiscordRunning() && !discord.HasLiveSocket() {
		if m.rpc != nil {
			m.rpc.Close()
			m.rpc = nil
		}
		ui.SetStatus("error", "")
		m.logOnce("⚠️ Discord / Vesktop is not running")
		return
	}

	// GFN is running, now check for a game
	if m.overrideGame != "" {
		gameName = m.overrideGame
	} else {
		gameName = detectedGame
	}

	if gameName == "" {
		if m.lastGame != "" {
			log.Println("🎮 Game ended, clearing presence")
			m.clearPresence()
			m.lastGame = ""
			m.lastImageURL = ""
			m.lastClientID = ""
			m.startTime = 0
		}

		ui.SetStatus("waiting", "")
		m.logOnce("⏳ Waiting for GeForce NOW game...")
		return
	}

	gameChanged := gameName != m.lastGame

	if gameChanged {
		log.Printf("🎮 Game detected: %s", gameName)
		m.startTime = time.Now().Unix()
		m.lastGame = gameName
		m.lastImageURL = metadata.FetchArt(gameName)

		newClientID := defaultClientID
		match := m.appsCache.FindMatchAutoApply(gameName)
		if match != nil {
			newClientID = match.ID
			log.Printf("🔁 Found native Discord match: %s (client_id: %s)", match.Name, match.ID)

			// If we have an executable name, start the dummy process (if enabled)
			if match.Exe != "" && m.configMgr.GetSettings().EnableGameHistory {
				pid, err := m.launcher.Start(match.Exe)
				if err != nil {
					log.Printf("⚠️ Failed to start dummy process: %v", err)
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

		if m.lastClientID != newClientID && m.rpc != nil {
			m.rpc.Close()
			m.rpc = nil
		}
		m.lastClientID = newClientID
	}

	// Connect RPC if needed
	if m.rpc == nil || !m.rpc.IsConnected() {
		clientID := m.lastClientID
		if clientID == "" {
			clientID = defaultClientID
		}
		m.rpc = discord.NewRPC(clientID)
		if err := m.rpc.Connect(); err != nil {
			log.Printf("❌ Discord RPC connection failed: %v", err)
			m.rpc = nil
			ui.SetStatus("error", "")
			return
		}
		log.Printf("🔁 Connected to Discord RPC with client_id=%s", clientID)
	}

	// Always update activity if we have a game to ensure connection remains alive
	// and we detect Discord closure promptly.
	if gameName != "" {
		details := gameName
		largeImage := m.lastImageURL
		largeText := gameName
		if m.lastClientID != defaultClientID {
			// If we are using the native client ID, Discord already displays the game name
			// as the top-level header. We don't want to duplicate it.
			details = ""
			// Do not send the default app's "geforce_now" asset key to a native game app;
			// omitting LargeImage lets Discord display the official game's native artwork.
			if largeImage == "geforce_now" {
				largeImage = ""
				largeText = ""
			}
		}

		state := resolveGFNStatus(m.configMgr.GetSettings())

		activity := &discord.Activity{
			Details:    details,
			State:      state,
			LargeImage: largeImage,
			LargeText:  largeText,
			StartTime:  m.startTime,
		}

		pid := m.dummyPID
		if pid == 0 {
			pid = os.Getpid()
		}

		if err := m.rpc.SetActivity(pid, activity); err != nil {
			log.Printf("❌ Error updating presence: %v", err)
			log.Println("🔄 Discord connection lost or socket error, will reconnect...")
			m.rpc.Close()
			m.rpc = nil
		} else {
			log.Printf("✅ Discord Presence updated for: %s (PID: %d)", gameName, pid)
			ui.SetStatus("playing", gameName)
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
			log.Printf("⚠️ Error clearing presence: %v", err)
		}
	}
	m.launcher.Stop()
	m.dummyPID = 0
}

func (m *Manager) cleanup() {
	if m.rpc != nil {
		m.clearPresence()
		m.rpc.Close()
		m.rpc = nil
	}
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
