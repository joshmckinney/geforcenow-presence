package detector

import (
	"bufio"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// Watch starts an event-driven compositor watcher in the background if supported by the
// current desktop session (Niri, Hyprland, Sway, or GNOME Shell extension D-Bus).
// Whenever a relevant window event fires, a non-blocking signal is sent on events.
// Returns true if an event watcher was started; polling remains as a fallback safety net.
func (d *Detector) Watch(stop <-chan struct{}, events chan<- struct{}) bool {
	if socket := findNiriSocket(); socket != "" {
		go d.watchNiri(socket, stop, events)
		return true
	}

	if sig := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE"); sig != "" {
		if sockPath := findHyprlandEventSocket(sig); sockPath != "" {
			go d.watchHyprland(sockPath, stop, events)
			return true
		}
	}

	if os.Getenv("SWAYSOCK") != "" {
		go d.watchSway(stop, events)
		return true
	}

	d.mu.RLock()
	extReady := d.extensionReady
	d.mu.RUnlock()
	if extReady {
		go d.watchGNOME(stop, events)
		return true
	}

	return false
}

func signalEvent(events chan<- struct{}) {
	select {
	case events <- struct{}{}:
	default:
	}
}

func (d *Detector) watchNiri(socket string, stop <-chan struct{}, events chan<- struct{}) {
	log.Println("⚡ Event-driven window watcher active (Niri event-stream)")
	for {
		select {
		case <-stop:
			return
		default:
		}

		cmd := exec.Command("niri", "msg", "--json", "event-stream")
		cmd.Env = append(os.Environ(), "NIRI_SOCKET="+socket)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return
		}
		if err := cmd.Start(); err != nil {
			return
		}

		done := make(chan struct{})
		go func() {
			select {
			case <-stop:
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			case <-done:
			}
		}()

		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.Contains(line, "WindowOpenedOrChanged") ||
				strings.Contains(line, "WindowClosed") ||
				strings.Contains(line, "WindowsChanged") {
				signalEvent(events)
			}
		}

		close(done)
		_ = cmd.Wait()

		select {
		case <-stop:
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func findHyprlandEventSocket(sig string) string {
	candidates := []string{}
	if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" {
		candidates = append(candidates, filepath.Join(rt, "hypr", sig, ".socket2.sock"))
	}
	candidates = append(candidates, filepath.Join("/tmp", "hypr", sig, ".socket2.sock"))
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (d *Detector) watchHyprland(sockPath string, stop <-chan struct{}, events chan<- struct{}) {
	log.Println("⚡ Event-driven window watcher active (Hyprland socket2)")
	for {
		select {
		case <-stop:
			return
		default:
		}

		conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
		if err != nil {
			select {
			case <-stop:
				return
			case <-time.After(3 * time.Second):
				continue
			}
		}

		done := make(chan struct{})
		go func() {
			select {
			case <-stop:
				_ = conn.Close()
			case <-done:
			}
		}()

		scanner := bufio.NewScanner(conn)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "windowtitle>>") ||
				strings.HasPrefix(line, "windowtitlev2>>") ||
				strings.HasPrefix(line, "openwindow>>") ||
				strings.HasPrefix(line, "closewindow>>") {
				signalEvent(events)
			}
		}

		close(done)
		_ = conn.Close()

		select {
		case <-stop:
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (d *Detector) watchSway(stop <-chan struct{}, events chan<- struct{}) {
	log.Println("⚡ Event-driven window watcher active (Sway window subscribe)")
	for {
		select {
		case <-stop:
			return
		default:
		}

		cmd := exec.Command("swaymsg", "-m", "-t", "subscribe", `["window"]`)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return
		}
		if err := cmd.Start(); err != nil {
			return
		}

		done := make(chan struct{})
		go func() {
			select {
			case <-stop:
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			case <-done:
			}
		}()

		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.Contains(line, `"change":"title"`) ||
				strings.Contains(line, `"change":"new"`) ||
				strings.Contains(line, `"change":"close"`) ||
				strings.Contains(line, `"change": "title"`) ||
				strings.Contains(line, `"change": "new"`) ||
				strings.Contains(line, `"change": "close"`) {
				signalEvent(events)
			}
		}

		close(done)
		_ = cmd.Wait()

		select {
		case <-stop:
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (d *Detector) watchGNOME(stop <-chan struct{}, events chan<- struct{}) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()

	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/com/geforcenow/WindowTitles"),
		dbus.WithMatchInterface("com.geforcenow.WindowTitles"),
		dbus.WithMatchMember("TitleChanged"),
	); err != nil {
		return
	}

	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)
	defer conn.RemoveSignal(ch)

	log.Println("⚡ Event-driven window watcher active (GNOME Shell D-Bus signal)")
	for {
		select {
		case <-stop:
			return
		case sig, ok := <-ch:
			if !ok {
				return
			}
			if sig != nil {
				signalEvent(events)
			}
		}
	}
}
