package dbussvc

import (
	"encoding/json"
	"fmt"

	"github.com/godbus/dbus/v5"
)

func connectObject() (*dbus.Conn, dbus.BusObject, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to connect to session D-Bus: %w", err)
	}
	return conn, conn.Object(serviceName, objectPath), nil
}

// CallGetStatus queries the running daemon for its current presence status.
func CallGetStatus() (Status, error) {
	conn, obj, err := connectObject()
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = conn.Close() }()

	var raw string
	if err := obj.Call(interfaceID+".GetStatus", 0).Store(&raw); err != nil {
		return Status{}, err
	}
	var st Status
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return Status{}, fmt.Errorf("invalid status JSON from daemon: %w", err)
	}
	return st, nil
}

// CallForceGame instructs the running daemon to override the game title.
func CallForceGame(gameName string) error {
	conn, obj, err := connectObject()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return obj.Call(interfaceID+".ForceGame", 0, gameName).Err
}

// CallClearOverride instructs the running daemon to clear any manual game override.
func CallClearOverride() error {
	conn, obj, err := connectObject()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return obj.Call(interfaceID+".ClearOverride", 0).Err
}

// CallSetPaused pauses or resumes the running daemon's presence broadcasting.
func CallSetPaused(paused bool) error {
	conn, obj, err := connectObject()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return obj.Call(interfaceID+".SetPaused", 0, paused).Err
}

// CallTogglePause toggles pause on the running daemon and returns the new state.
func CallTogglePause() (bool, error) {
	conn, obj, err := connectObject()
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()

	var paused bool
	if err := obj.Call(interfaceID+".TogglePause", 0).Store(&paused); err != nil {
		return false, err
	}
	return paused, nil
}

// CallToggleComms asks the running daemon to toggle focus between GFN and Discord/Vesktop.
func CallToggleComms() (string, error) {
	conn, obj, err := connectObject()
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()

	var target string
	if err := obj.Call(interfaceID+".ToggleComms", 0).Store(&target); err != nil {
		return "", err
	}
	return target, nil
}

// CallToggleMicMute asks the running daemon to toggle PipeWire/PulseAudio microphone mute.
func CallToggleMicMute() (bool, error) {
	conn, obj, err := connectObject()
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()

	var muted bool
	if err := obj.Call(interfaceID+".ToggleMicMute", 0).Store(&muted); err != nil {
		return false, err
	}
	return muted, nil
}
