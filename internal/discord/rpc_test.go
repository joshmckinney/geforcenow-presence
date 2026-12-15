package discord

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func startMockIPCServer(t *testing.T, socketPath string, onHandshake func(map[string]interface{})) func() {
	t.Helper()

	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatalf("failed to listen on %s: %v", socketPath, err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				for {
					hdr := make([]byte, 8)
					if _, err := io.ReadFull(c, hdr); err != nil {
						return
					}
					op := binary.LittleEndian.Uint32(hdr[0:4])
					length := binary.LittleEndian.Uint32(hdr[4:8])
					body := make([]byte, length)
					if _, err := io.ReadFull(c, body); err != nil {
						return
					}

					var msg map[string]interface{}
					_ = json.Unmarshal(body, &msg)

					if op == opHandshake && onHandshake != nil {
						onHandshake(msg)
					}

					resp := []byte(`{"evt":"READY","cmd":"DISPATCH"}`)
					respHdr := make([]byte, 8)
					binary.LittleEndian.PutUint32(respHdr[0:4], opFrame)
					binary.LittleEndian.PutUint32(respHdr[4:8], uint32(len(resp)))
					_, _ = c.Write(respHdr)
					_, _ = c.Write(resp)
				}
			}(conn)
		}
	}()

	return func() {
		_ = ln.Close()
		<-done
	}
}

func TestFindDiscordSocketsInDirs(t *testing.T) {
	runtimeDir := t.TempDir()
	tmpDir := t.TempDir()

	// Create mock socket files across native, Vesktop Flatpak, Discord Flatpak, Snap, tmp, and an arbitrary Flatpak client
	paths := []string{
		filepath.Join(runtimeDir, "discord-ipc-0"),
		filepath.Join(runtimeDir, "app", "dev.vencord.Vesktop", "discord-ipc-0"),
		filepath.Join(runtimeDir, ".flatpak", "dev.vencord.Vesktop", "xdg-run", "discord-ipc-1"),
		filepath.Join(runtimeDir, "app", "com.discordapp.Discord", "discord-ipc-0"),
		filepath.Join(runtimeDir, "snap.discord", "discord-ipc-0"),
		filepath.Join(tmpDir, "discord-ipc-0"),
		filepath.Join(runtimeDir, "app", "com.legcord.Legcord", "discord-ipc-0"),
	}
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	got := findDiscordSocketsInDirs(runtimeDir, tmpDir)
	if len(got) != len(paths) {
		t.Fatalf("expected %d sockets, got %d: %v", len(paths), len(got), got)
	}
	for i, want := range paths {
		if got[i] != want {
			t.Errorf("socket[%d] = %q, want %q", i, got[i], want)
		}
	}
}

func TestRPCConnectStaleFallbackAndActivity(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)

	// Create a stale (non-listening) discord-ipc-0 file
	stalePath := filepath.Join(runtimeDir, "discord-ipc-0")
	if err := os.WriteFile(stalePath, nil, 0600); err != nil {
		t.Fatalf("failed to create stale socket file: %v", err)
	}

	// Create a live mock IPC server in Vesktop's Flatpak runtime dir
	vesktopDir := filepath.Join(runtimeDir, "app", "dev.vencord.Vesktop")
	if err := os.MkdirAll(vesktopDir, 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	livePath := filepath.Join(vesktopDir, "discord-ipc-0")

	var hsMu sync.Mutex
	var handshakeVersion float64
	var handshakeClientID string
	stop := startMockIPCServer(t, livePath, func(msg map[string]interface{}) {
		hsMu.Lock()
		defer hsMu.Unlock()
		if v, ok := msg["v"].(float64); ok {
			handshakeVersion = v
		}
		if cid, ok := msg["client_id"].(string); ok {
			handshakeClientID = cid
		}
	})
	defer stop()

	if !HasLiveSocket() {
		t.Fatal("expected HasLiveSocket() to return true")
	}

	rpc := NewRPC("123456789")
	if err := rpc.Connect(); err != nil {
		t.Fatalf("expected Connect() to skip stale socket and connect to live Vesktop socket, got error: %v", err)
	}
	defer rpc.Close()

	hsMu.Lock()
	gotVersion := handshakeVersion
	gotClientID := handshakeClientID
	hsMu.Unlock()
	if gotVersion != 1 {
		t.Errorf("expected numeric handshake v=1, got %v", gotVersion)
	}
	if gotClientID != "123456789" {
		t.Errorf("expected client_id=123456789, got %q", gotClientID)
	}

	err := rpc.SetActivity(os.Getpid(), &Activity{
		Details:    "Cyberpunk 2077",
		State:      "Playing on GeForce NOW",
		LargeImage: "https://example.com/header.jpg",
		LargeText:  "Cyberpunk 2077",
		StartTime:  1700000000,
	})
	if err != nil {
		t.Fatalf("SetActivity failed: %v", err)
	}

	if err := rpc.ClearActivity(os.Getpid()); err != nil {
		t.Fatalf("ClearActivity failed: %v", err)
	}
}

func TestActivityToMapButtonsAndSmallText(t *testing.T) {
	act := &Activity{
		Details:    "Cyberpunk 2077",
		State:      "Playing on GeForce NOW",
		LargeImage: "https://cdn.akamai.steamstatic.com/steam/apps/1091500/header.jpg",
		LargeText:  "Cyberpunk 2077",
		SmallImage: "geforce_now",
		SmallText:  "GeForce NOW",
		Buttons: []Button{
			{Label: "View on Steam", URL: "https://store.steampowered.com/app/1091500/"},
			{Label: "", URL: "https://ignored.example"},
			{Label: "GeForce NOW", URL: "https://play.geforcenow.com"},
			{Label: "Overflow Button", URL: "https://overflow.example"},
		},
	}

	m := act.toMap()
	assets, ok := m["assets"].(map[string]string)
	if !ok || assets["small_text"] != "GeForce NOW" {
		t.Fatalf("expected small_text in assets, got %+v", m["assets"])
	}

	btns, ok := m["buttons"].([]map[string]string)
	if !ok || len(btns) != 2 {
		t.Fatalf("expected 2 valid buttons (capped at 2), got %+v", m["buttons"])
	}
	if btns[0]["label"] != "View on Steam" || btns[1]["label"] != "GeForce NOW" {
		t.Errorf("unexpected buttons: %+v", btns)
	}
}

func TestParseIPCError(t *testing.T) {
	if err := parseIPCError([]byte(`{"evt":"READY","cmd":"DISPATCH"}`)); err != nil {
		t.Fatalf("expected nil for READY event, got %v", err)
	}

	err := parseIPCError([]byte(`{"cmd":"SET_ACTIVITY","evt":"ERROR","data":{"code":4000,"message":"Invalid activity buttons"}}`))
	var ipcErr *IPCError
	if !errors.As(err, &ipcErr) {
		t.Fatalf("expected *IPCError, got %T (%v)", err, err)
	}
	if ipcErr.Code != 4000 || ipcErr.Message != "Invalid activity buttons" {
		t.Errorf("unexpected IPCError: %+v", ipcErr)
	}
}
