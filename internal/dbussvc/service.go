package dbussvc

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
)

const (
	serviceName = "com.github.joshmckinney.GFNPresence"
	objectPath  = "/com/github/joshmckinney/GFNPresence"
	interfaceID = "com.github.joshmckinney.GFNPresence.Control"
)

// Status represents the presence status exchanged over D-Bus.
type Status struct {
	State       string `json:"state"`
	Game        string `json:"game"`
	ElapsedSecs int64  `json:"elapsed_secs"`
	Paused      bool   `json:"paused"`
	ClientID    string `json:"client_id,omitempty"`
	Override    string `json:"override,omitempty"`
	Method      string `json:"method,omitempty"`
}

// Handlers supplies daemon callbacks invoked by D-Bus methods.
type Handlers struct {
	GetStatus     func() Status
	SetPaused     func(bool)
	TogglePause   func() bool
	ToggleComms   func() (string, error)
	ToggleMicMute func() (bool, error)
}

// Service represents a running D-Bus service instance.
type Service struct {
	conn         *dbus.Conn
	OverrideChan <-chan string
}

// EmitStatusChanged broadcasts a StatusChanged D-Bus signal with JSON-encoded status.
func (s *Service) EmitStatusChanged(st Status) {
	if s == nil || s.conn == nil {
		return
	}
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = s.conn.Emit(objectPath, interfaceID+".StatusChanged", string(data))
}

// Close closes the underlying D-Bus connection.
func (s *Service) Close() {
	if s != nil && s.conn != nil {
		_ = s.conn.Close()
	}
}

// GFNService is the exported D-Bus object.
type GFNService struct {
	overrideChan chan string
	handlers     Handlers
}

// ForceGame is called by the D-Bus client to force a game name.
func (s *GFNService) ForceGame(gameName string) *dbus.Error {
	log.Printf("📥 Received DBus override: %s", gameName)
	select {
	case s.overrideChan <- gameName:
	default:
	}
	return nil
}

// ClearOverride is called by the D-Bus client to stop forcing a game.
func (s *GFNService) ClearOverride() *dbus.Error {
	log.Println("📥 Cleared DBus override. Returning to auto-detection.")
	select {
	case s.overrideChan <- "":
	default:
	}
	return nil
}

// SetPaused pauses or resumes Discord Rich Presence broadcasting.
func (s *GFNService) SetPaused(paused bool) *dbus.Error {
	log.Printf("📥 Received DBus SetPaused(%v)", paused)
	if s.handlers.SetPaused != nil {
		s.handlers.SetPaused(paused)
	}
	return nil
}

// TogglePause toggles pause state and returns the new paused state.
func (s *GFNService) TogglePause() (bool, *dbus.Error) {
	if s.handlers.TogglePause != nil {
		paused := s.handlers.TogglePause()
		log.Printf("📥 Received DBus TogglePause -> %v", paused)
		return paused, nil
	}
	return false, nil
}

// GetStatus returns the current presence status encoded as JSON.
func (s *GFNService) GetStatus() (string, *dbus.Error) {
	var st Status
	if s.handlers.GetStatus != nil {
		st = s.handlers.GetStatus()
	} else {
		st = Status{State: "initializing"}
	}
	data, err := json.Marshal(st)
	if err != nil {
		return "", dbus.MakeFailedError(err)
	}
	return string(data), nil
}

// ToggleComms switches focus between GeForce NOW and Discord/Vesktop.
func (s *GFNService) ToggleComms() (string, *dbus.Error) {
	if s.handlers.ToggleComms == nil {
		return "", dbus.MakeFailedError(fmt.Errorf("Quick-Comms handler unavailable"))
	}
	target, err := s.handlers.ToggleComms()
	if err != nil {
		return "", dbus.MakeFailedError(err)
	}
	log.Printf("📥 Received DBus ToggleComms -> %s", target)
	return target, nil
}

// ToggleMicMute toggles the default PipeWire/PulseAudio microphone mute state.
func (s *GFNService) ToggleMicMute() (bool, *dbus.Error) {
	if s.handlers.ToggleMicMute == nil {
		return false, dbus.MakeFailedError(fmt.Errorf("mic mute handler unavailable"))
	}
	muted, err := s.handlers.ToggleMicMute()
	if err != nil {
		return false, dbus.MakeFailedError(err)
	}
	log.Printf("📥 Received DBus ToggleMicMute -> muted=%v", muted)
	return muted, nil
}

// StartDBusService connects to the session bus and exports the full D-Bus control service.
func StartDBusService(handlers Handlers) (*Service, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("failed to connect to session bus: %w", err)
	}

	overrideChan := make(chan string, 4)
	gfnSvc := &GFNService{
		overrideChan: overrideChan,
		handlers:     handlers,
	}

	if err := conn.Export(gfnSvc, objectPath, interfaceID); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("failed to export DBus service: %w", err)
	}

	n := &introspect.Node{
		Name: objectPath,
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			{
				Name: interfaceID,
				Methods: []introspect.Method{
					{
						Name: "ForceGame",
						Args: []introspect.Arg{
							{Name: "gameName", Type: "s", Direction: "in"},
						},
					},
					{
						Name: "ClearOverride",
					},
					{
						Name: "SetPaused",
						Args: []introspect.Arg{
							{Name: "paused", Type: "b", Direction: "in"},
						},
					},
					{
						Name: "TogglePause",
						Args: []introspect.Arg{
							{Name: "paused", Type: "b", Direction: "out"},
						},
					},
					{
						Name: "GetStatus",
						Args: []introspect.Arg{
							{Name: "statusJson", Type: "s", Direction: "out"},
						},
					},
					{
						Name: "ToggleComms",
						Args: []introspect.Arg{
							{Name: "target", Type: "s", Direction: "out"},
						},
					},
					{
						Name: "ToggleMicMute",
						Args: []introspect.Arg{
							{Name: "muted", Type: "b", Direction: "out"},
						},
					},
				},
				Signals: []introspect.Signal{
					{
						Name: "StatusChanged",
						Args: []introspect.Arg{
							{Name: "statusJson", Type: "s"},
						},
					},
				},
			},
		},
	}
	if err := conn.Export(introspect.NewIntrospectable(n), objectPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("failed to export introspect: %w", err)
	}

	reply, err := conn.RequestName(serviceName, dbus.NameFlagDoNotQueue)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("failed to request name: %w", err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		_ = conn.Close()
		return nil, fmt.Errorf("name already taken")
	}

	log.Printf("🔌 DBus service listening at %s", serviceName)
	return &Service{
		conn:         conn,
		OverrideChan: overrideChan,
	}, nil
}
