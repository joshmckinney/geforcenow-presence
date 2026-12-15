package ui

import (
	"os/exec"

	"github.com/godbus/dbus/v5"
)

// SendNotification sends a native Freedesktop desktop notification over session D-Bus.
// Falls back to notify-send or zenity if the notification service is unavailable.
func SendNotification(title, body string) {
	if sendDBusNotification(title, body) == nil {
		return
	}
	if _, err := exec.LookPath("notify-send"); err == nil {
		if exec.Command("notify-send", "--", title, body).Run() == nil {
			return
		}
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		_ = exec.Command("zenity", "--info", "--title", title, "--text", body, "--no-wrap", "--no-markup").Run()
	}
}

func sendDBusNotification(title, body string) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	call := obj.Call(
		"org.freedesktop.Notifications.Notify",
		0,
		"GeForce NOW Presence", // app_name
		uint32(0),              // replaces_id
		"applications-games",   // app_icon
		title,                  // summary
		body,                   // body
		[]string{},             // actions
		map[string]dbus.Variant{},
		int32(5000), // expire_timeout (ms)
	)
	return call.Err
}
