package discord

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	opHandshake = 0
	opFrame     = 1
	opClose     = 2
	opPing      = 3
	opPong      = 4
)

// IPCError represents an application-level error returned by Discord IPC (evt == "ERROR").
type IPCError struct {
	Code    int
	Message string
}

func (e *IPCError) Error() string {
	return fmt.Sprintf("discord IPC error %d: %s", e.Code, e.Message)
}

func parseIPCError(data []byte) error {
	var resp struct {
		Evt  string `json:"evt"`
		Data struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err == nil && resp.Evt == "ERROR" {
		return &IPCError{
			Code:    resp.Data.Code,
			Message: resp.Data.Message,
		}
	}
	return nil
}

// RPC is a Discord Rich Presence IPC client.
type RPC struct {
	mu         sync.Mutex
	conn       net.Conn
	clientID   string
	socketPath string
	nonce      int
}

// NewRPC creates a new Discord RPC client.
func NewRPC(clientID string) *RPC {
	return &RPC{clientID: clientID}
}

// Connect establishes a connection to the Discord IPC socket.
func (r *RPC) Connect() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.conn != nil {
		return nil
	}

	sockets := findDiscordSockets()
	if len(sockets) == 0 {
		return fmt.Errorf("discord IPC socket not found")
	}

	var lastErr error
	for _, socketPath := range sockets {
		if err := r.connectToSocket(socketPath); err != nil {
			lastErr = err
			continue
		}
		r.socketPath = socketPath
		log.Printf("✅ Connected to Discord RPC via %s (client_id=%s)", socketPath, r.clientID)
		return nil
	}

	return fmt.Errorf("failed to connect to any Discord IPC socket: %w", lastErr)
}

func (r *RPC) connectToSocket(socketPath string) error {
	conn, err := net.DialTimeout("unix", socketPath, 2*time.Second)
	if err != nil {
		return fmt.Errorf("dial %s: %w", socketPath, err)
	}
	r.conn = conn

	// Send handshake (v=1 integer per Discord IPC & arRPC spec)
	handshake := map[string]interface{}{
		"v":         1,
		"client_id": r.clientID,
	}
	if err := r.send(opHandshake, handshake); err != nil {
		_ = r.conn.Close()
		r.conn = nil
		return fmt.Errorf("handshake send on %s: %w", socketPath, err)
	}

	// Read handshake response with deadline so unresponsive sockets cannot hang
	_ = r.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, err = r.recv()
	_ = r.conn.SetReadDeadline(time.Time{})
	if err != nil {
		_ = r.conn.Close()
		r.conn = nil
		return fmt.Errorf("handshake response on %s: %w", socketPath, err)
	}

	return nil
}

// HasLiveSocket returns true if any candidate Discord IPC socket accepts a connection.
// This allows standalone arRPC or unrecognized Discord clients to work automatically.
func HasLiveSocket() bool {
	for _, socketPath := range findDiscordSockets() {
		conn, err := net.DialTimeout("unix", socketPath, 500*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
	}
	return false
}

// SetActivity updates the Discord Rich Presence activity.
func (r *RPC) SetActivity(pid int, activity *Activity) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.conn == nil {
		return fmt.Errorf("not connected to Discord")
	}

	r.nonce++
	payload := map[string]interface{}{
		"cmd":   "SET_ACTIVITY",
		"nonce": fmt.Sprintf("%d", r.nonce),
		"args": map[string]interface{}{
			"pid":      pid,
			"activity": activity.toMap(),
		},
	}

	if err := r.send(opFrame, payload); err != nil {
		return err
	}

	// Read response (but don't block forever)
	_ = r.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := r.recv()
	_ = r.conn.SetReadDeadline(time.Time{})
	if err != nil {
		return err
	}
	return parseIPCError(data)
}

// ClearActivity clears the Discord Rich Presence.
func (r *RPC) ClearActivity(pid int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.conn == nil {
		return nil
	}

	r.nonce++
	payload := map[string]interface{}{
		"cmd":   "SET_ACTIVITY",
		"nonce": fmt.Sprintf("%d", r.nonce),
		"args": map[string]interface{}{
			"pid": pid,
		},
	}

	if err := r.send(opFrame, payload); err != nil {
		return err
	}

	_ = r.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, err := r.recv()
	_ = r.conn.SetReadDeadline(time.Time{})
	return err
}

// Close closes the Discord IPC connection.
func (r *RPC) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.conn != nil {
		_ = r.conn.Close()
		r.conn = nil
		r.socketPath = ""
		log.Println("🔴 Discord RPC connection closed")
	}
}

// SocketPath returns the currently connected Discord IPC socket path, if any.
func (r *RPC) SocketPath() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.socketPath
}

// IsConnected returns true if the RPC client is connected.
func (r *RPC) IsConnected() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.conn != nil
}

// Reconnect reconnects with a potentially different client ID.
func (r *RPC) Reconnect(clientID string) error {
	r.Close()
	r.mu.Lock()
	r.clientID = clientID
	r.mu.Unlock()
	return r.Connect()
}

func (r *RPC) send(opcode int, data interface{}) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}

	header := make([]byte, 8)
	binary.LittleEndian.PutUint32(header[0:4], uint32(opcode))
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(payload)))

	buf := bytes.NewBuffer(header)
	buf.Write(payload)

	_, err = r.conn.Write(buf.Bytes())
	return err
}

func (r *RPC) recv() (int, []byte, error) {
	header := make([]byte, 8)
	if _, err := io.ReadFull(r.conn, header); err != nil {
		return 0, nil, err
	}

	opcode := int(binary.LittleEndian.Uint32(header[0:4]))
	length := int(binary.LittleEndian.Uint32(header[4:8]))

	if length < 0 || length > 1024*1024 {
		return 0, nil, fmt.Errorf("invalid response length: %d bytes", length)
	}

	data := make([]byte, length)
	if _, err := io.ReadFull(r.conn, data); err != nil {
		return 0, nil, err
	}

	return opcode, data, nil
}

// DiscoverSockets returns all candidate Discord/Vesktop/Equibop IPC socket paths found on the system.
func DiscoverSockets() []string {
	return findDiscordSockets()
}

func findDiscordSockets() []string {
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return findDiscordSocketsInDirs(runtimeDir, "/tmp")
}

func findDiscordSocketsInDirs(runtimeDir, tmpDir string) []string {
	searchDirs := []string{
		// Standard location (native Discord, native Vesktop, native Equibop, arRPC)
		runtimeDir,
		// Vesktop Flatpak sandbox paths
		filepath.Join(runtimeDir, "app", "dev.vencord.Vesktop"),
		filepath.Join(runtimeDir, ".flatpak", "dev.vencord.Vesktop", "xdg-run"),
		// Official Discord Flatpak sandbox paths
		filepath.Join(runtimeDir, "app", "com.discordapp.Discord"),
		filepath.Join(runtimeDir, ".flatpak", "com.discordapp.Discord", "xdg-run"),
		// Equibop Flatpak sandbox paths
		filepath.Join(runtimeDir, "app", "io.github.equicord.equibop"),
		filepath.Join(runtimeDir, ".flatpak", "io.github.equicord.equibop", "xdg-run"),
		// Snap Discord path
		filepath.Join(runtimeDir, "snap.discord"),
	}
	if tmpDir != "" && tmpDir != runtimeDir {
		searchDirs = append(searchDirs, tmpDir)
	}

	var sockets []string
	seen := make(map[string]bool)

	addSocket := func(path string) {
		if seen[path] {
			return
		}
		if _, err := os.Stat(path); err == nil {
			seen[path] = true
			sockets = append(sockets, path)
		}
	}

	for _, dir := range searchDirs {
		if dir == "" {
			continue
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		for i := 0; i < 10; i++ {
			addSocket(filepath.Join(dir, fmt.Sprintf("discord-ipc-%d", i)))
		}
	}

	// Dynamically discover any additional Flatpak Discord clients (Canary, PTB, Legcord, ArmCord, etc.)
	if runtimeDir != "" {
		patterns := []string{
			filepath.Join(runtimeDir, "app", "*", "discord-ipc-*"),
			filepath.Join(runtimeDir, ".flatpak", "*", "xdg-run", "discord-ipc-*"),
		}
		for _, pattern := range patterns {
			if matches, err := filepath.Glob(pattern); err == nil {
				sort.Strings(matches)
				for _, m := range matches {
					addSocket(m)
				}
			}
		}
	}

	return sockets
}

// Button represents a clickable Discord Rich Presence button (max 2 per activity).
type Button struct {
	Label string
	URL   string
}

// Activity represents a Discord Rich Presence activity.
type Activity struct {
	Details    string
	State      string
	LargeImage string
	LargeText  string
	SmallImage string
	SmallText  string
	StartTime  int64
	PartySize  []int // [current, max]
	Buttons    []Button
}

func (a *Activity) toMap() map[string]interface{} {
	m := make(map[string]interface{})

	if a.Details != "" {
		m["details"] = a.Details
	}
	if a.State != "" {
		m["state"] = a.State
	}
	if a.StartTime > 0 {
		m["timestamps"] = map[string]int64{
			"start": a.StartTime,
		}
	}

	assets := make(map[string]string)
	if a.LargeImage != "" {
		assets["large_image"] = a.LargeImage
	}
	if a.LargeText != "" {
		assets["large_text"] = a.LargeText
	}
	if a.SmallImage != "" {
		assets["small_image"] = a.SmallImage
	}
	if a.SmallText != "" {
		assets["small_text"] = a.SmallText
	}
	if len(assets) > 0 {
		m["assets"] = assets
	}

	if len(a.PartySize) == 2 && a.PartySize[1] > 0 {
		m["party"] = map[string]interface{}{
			"id":   "gfn",
			"size": a.PartySize,
		}
	}

	if len(a.Buttons) > 0 {
		var btns []map[string]string
		for _, b := range a.Buttons {
			if b.Label != "" && b.URL != "" {
				btns = append(btns, map[string]string{
					"label": b.Label,
					"url":   b.URL,
				})
				if len(btns) == 2 {
					break
				}
			}
		}
		if len(btns) > 0 {
			m["buttons"] = btns
		}
	}

	return m
}
