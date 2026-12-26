package gamemode

import (
	"context"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const hookTimeout = 15 * time.Second

// Config controls which Gaming Rig Mode automations activate while a game is running.
type Config struct {
	InhibitIdle             bool
	AutoPauseMedia          bool
	AutoResumeMedia         bool
	PerformancePowerProfile bool
	DisableWiFiPowerSave    bool
	OnGameStartCommand      string
	OnGameStopCommand       string
}

type systemBackend interface {
	acquireIdleInhibit(reason string) (release func(), err error)
	acquirePowerProfile(reason string) (release func(), err error)
	acquireWiFiPowerSave() (release func(), err error)
	pausePlayingMedia() ([]string, error)
	resumeMedia(players []string)
	runHook(rawCmd, gameName, event string)
}

// Controller manages automatic Linux desktop gaming optimizations during active GFN sessions.
type Controller struct {
	mu            sync.Mutex
	backend       systemBackend
	active        bool
	activeGame    string
	releaseIdle   func()
	releasePower  func()
	releaseWiFiPS func()
	pausedPlayers []string
}

// New creates a new Gaming Rig Mode controller backed by Freedesktop D-Bus APIs.
func New() *Controller {
	return &Controller{backend: dbusBackend{}}
}

// IsActive returns true if Gaming Mode is currently active for a running game.
func (c *Controller) IsActive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active
}

// Activate engages configured Gaming Mode features when a game starts.
func (c *Controller) Activate(gameName string, cfg Config) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.active && c.activeGame == gameName {
		return
	}

	prevGame := c.activeGame
	wasActive := c.active
	c.active = true
	c.activeGame = gameName

	if wasActive && prevGame != "" && prevGame != gameName {
		if cfg.OnGameStopCommand != "" {
			c.backend.runHook(cfg.OnGameStopCommand, prevGame, "stop")
		}
	}

	reason := "Playing " + gameName + " on GeForce NOW"

	if cfg.InhibitIdle && c.releaseIdle == nil {
		if rel, err := c.backend.acquireIdleInhibit(reason); err != nil {
			log.Printf("Warning: Gaming Mode: idle inhibit unavailable: %v", err)
		} else {
			c.releaseIdle = rel
			log.Println("Gaming Mode: screen idle/lock inhibited")
		}
	}

	if cfg.PerformancePowerProfile && c.releasePower == nil {
		if rel, err := c.backend.acquirePowerProfile(reason); err != nil {
			log.Printf("Warning: Gaming Mode: performance power profile unavailable: %v", err)
		} else {
			c.releasePower = rel
			log.Println("Gaming Mode: switched to performance power profile")
		}
	}

	if cfg.DisableWiFiPowerSave && c.releaseWiFiPS == nil {
		if rel, err := c.backend.acquireWiFiPowerSave(); err != nil {
			log.Printf("Warning: Gaming Mode: Wi-Fi power-save disable unavailable: %v", err)
		} else if rel != nil {
			c.releaseWiFiPS = rel
			log.Println("Gaming Mode: disabled Wi-Fi power save")
		}
	}

	if cfg.AutoPauseMedia && !wasActive {
		players, err := c.backend.pausePlayingMedia()
		if err != nil {
			log.Printf("Warning: Gaming Mode: MPRIS media pause failed: %v", err)
		} else if len(players) > 0 {
			c.pausedPlayers = players
			log.Printf("Gaming Mode: paused %d active media player(s)", len(players))
		}
	}

	if cfg.OnGameStartCommand != "" {
		c.backend.runHook(cfg.OnGameStartCommand, gameName, "start")
	}
}

// SyncConfig applies live setting changes while a game is already running.
func (c *Controller) SyncConfig(cfg Config) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.active {
		return
	}
	reason := "Playing " + c.activeGame + " on GeForce NOW"

	if cfg.InhibitIdle && c.releaseIdle == nil {
		if rel, err := c.backend.acquireIdleInhibit(reason); err == nil {
			c.releaseIdle = rel
			log.Println("Gaming Mode: screen idle/lock inhibited")
		}
	} else if !cfg.InhibitIdle && c.releaseIdle != nil {
		c.releaseIdle()
		c.releaseIdle = nil
		log.Println("Gaming Mode: released screen idle inhibit")
	}

	if cfg.PerformancePowerProfile && c.releasePower == nil {
		if rel, err := c.backend.acquirePowerProfile(reason); err == nil {
			c.releasePower = rel
			log.Println("Gaming Mode: switched to performance power profile")
		}
	} else if !cfg.PerformancePowerProfile && c.releasePower != nil {
		c.releasePower()
		c.releasePower = nil
		log.Println("Gaming Mode: released performance power profile")
	}

	if cfg.DisableWiFiPowerSave && c.releaseWiFiPS == nil {
		if rel, err := c.backend.acquireWiFiPowerSave(); err != nil {
			log.Printf("Warning: Gaming Mode: Wi-Fi power-save disable unavailable: %v", err)
		} else if rel != nil {
			c.releaseWiFiPS = rel
			log.Println("Gaming Mode: disabled Wi-Fi power save")
		}
	} else if !cfg.DisableWiFiPowerSave && c.releaseWiFiPS != nil {
		c.releaseWiFiPS()
		c.releaseWiFiPS = nil
		log.Println("Gaming Mode: restored Wi-Fi power save")
	}
}

// Deactivate cleanly reverses all active Gaming Mode holds and runs stop hooks.
func (c *Controller) Deactivate(cfg Config) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.active && c.releaseIdle == nil && c.releasePower == nil && c.releaseWiFiPS == nil && len(c.pausedPlayers) == 0 {
		return
	}

	stoppedGame := c.activeGame
	c.active = false
	c.activeGame = ""

	if c.releaseIdle != nil {
		c.releaseIdle()
		c.releaseIdle = nil
		log.Println("Gaming Mode: screen idle/lock restored")
	}

	if c.releasePower != nil {
		c.releasePower()
		c.releasePower = nil
		log.Println("Gaming Mode: power profile restored")
	}

	if c.releaseWiFiPS != nil {
		c.releaseWiFiPS()
		c.releaseWiFiPS = nil
		log.Println("Gaming Mode: Wi-Fi power save restored")
	}

	if len(c.pausedPlayers) > 0 {
		players := c.pausedPlayers
		c.pausedPlayers = nil
		if cfg.AutoResumeMedia {
			c.backend.resumeMedia(players)
			log.Printf("Gaming Mode: resumed %d paused media player(s)", len(players))
		}
	}

	if stoppedGame != "" && cfg.OnGameStopCommand != "" {
		c.backend.runHook(cfg.OnGameStopCommand, stoppedGame, "stop")
	}
}

type dbusBackend struct{}

func (dbusBackend) acquireIdleInhibit(reason string) (func(), error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}

	// Primary: Freedesktop ScreenSaver (KDE, GNOME, Sway/Hyprland/Niri portals/daemons)
	obj := conn.Object("org.freedesktop.ScreenSaver", "/org/freedesktop/ScreenSaver")
	var cookie uint32
	if err := obj.Call("org.freedesktop.ScreenSaver.Inhibit", 0, "GeForce NOW Presence", reason).Store(&cookie); err == nil {
		return func() {
			_ = obj.Call("org.freedesktop.ScreenSaver.UnInhibit", 0, cookie).Err
			_ = conn.Close()
		}, nil
	}

	// Fallback: GNOME SessionManager (flag 8 = inhibit idle)
	gnomeObj := conn.Object("org.gnome.SessionManager", "/org/gnome/SessionManager")
	if err := gnomeObj.Call("org.gnome.SessionManager.Inhibit", 0, "GeForce NOW Presence", uint32(0), reason, uint32(8)).Store(&cookie); err == nil {
		return func() {
			_ = gnomeObj.Call("org.gnome.SessionManager.Uninhibit", 0, cookie).Err
			_ = conn.Close()
		}, nil
	}

	_ = conn.Close()
	return nil, dbus.ErrMsgNoObject
}

func (dbusBackend) acquirePowerProfile(reason string) (func(), error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, err
	}

	targets := []struct {
		dest  string
		path  dbus.ObjectPath
		iface string
	}{
		{"net.hadess.PowerProfiles", "/net/hadess/PowerProfiles", "net.hadess.PowerProfiles"},
		{"org.freedesktop.UPower.PowerProfiles", "/org/freedesktop/UPower/PowerProfiles", "org.freedesktop.UPower.PowerProfiles"},
	}

	var lastErr error
	for _, t := range targets {
		obj := conn.Object(t.dest, t.path)
		var cookie uint32
		if err := obj.Call(t.iface+".HoldProfile", 0, "performance", reason, "geforcenow-presence").Store(&cookie); err == nil {
			iface := t.iface
			return func() {
				_ = obj.Call(iface+".ReleaseProfile", 0, cookie).Err
				_ = conn.Close()
			}, nil
		} else {
			lastErr = err
		}
	}

	_ = conn.Close()
	return nil, lastErr
}

func (dbusBackend) pausePlayingMedia() ([]string, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	var names []string
	if err := conn.BusObject().Call("org.freedesktop.DBus.ListNames", 0).Store(&names); err != nil {
		return nil, err
	}

	var paused []string
	for _, name := range names {
		if !strings.HasPrefix(name, "org.mpris.MediaPlayer2.") {
			continue
		}
		obj := conn.Object(name, "/org/mpris/MediaPlayer2")
		variant, err := obj.GetProperty("org.mpris.MediaPlayer2.Player.PlaybackStatus")
		if err != nil {
			continue
		}
		status, ok := variant.Value().(string)
		if !ok || !strings.EqualFold(status, "Playing") {
			continue
		}
		if err := obj.Call("org.mpris.MediaPlayer2.Player.Pause", 0).Err; err == nil {
			paused = append(paused, name)
		}
	}

	return paused, nil
}

func (dbusBackend) resumeMedia(players []string) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()

	for _, name := range players {
		obj := conn.Object(name, "/org/mpris/MediaPlayer2")
		_ = obj.Call("org.mpris.MediaPlayer2.Player.Play", 0).Err
	}
}

func (dbusBackend) runHook(rawCmd, gameName, event string) {
	args := splitCommandArgs(rawCmd)
	if len(args) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hookTimeout)
		defer cancel()

		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Env = append(os.Environ(),
			"GFN_GAME="+gameName,
			"GFN_EVENT="+event,
		)
		if err := cmd.Run(); err != nil {
			log.Printf("Warning: Gaming Mode hook (%s) exited with error: %v", event, err)
		} else {
			log.Printf("Gaming Mode hook (%s) completed for %q", event, gameName)
		}
	}()
}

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
