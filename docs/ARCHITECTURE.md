# Architecture & Design

## Overview

```text
┌───────────────────────────┐   D-Bus / IPC   ┌───────────────────────┐
│ Compositor / Display      │◄───────────────►│  geforcenow-presence  │
│ (GNOME, Niri, Hypr, X11)  │  window title   │      (Go binary)      │
└───────────────────────────┘                 │                       │
                                              │  1. Detect GFN proc   │
┌───────────────────────────┐   Unix Socket   │  2. Get window title  │
│ Discord / Vesktop / etc.  │◄───────────────►│  3. Clean game name   │
│ (Rich Presence IPC/arRPC) │  SET_ACTIVITY   │  4. Lookup metadata   │
└───────────────────────────┘                 │  5. Update presence   │
                                              └───────────────────────┘
```

## Pipeline

### 1. Process Detection
A polling loop scans `/proc` for a running `GeForceNOW` process (ignoring Chromium/Electron `--type=` helper processes). The polling interval is configurable via `--interval` or the system tray and takes effect immediately without restarting.

### 2. Window Title Detection
Because Wayland isolates window titles between applications, `detector` uses a compositor-aware fallback chain:
- **GNOME Wayland**: Queries the bundled GNOME Shell extension (`window-title-server@geforcenow-presence`) over session D-Bus.
- **Niri**: Queries `niri msg -j windows` via `NIRI_SOCKET`.
- **Hyprland**: Queries `hyprctl clients -j` via Hyprland IPC.
- **X11 / XWayland**: Falls back to `xprop` and `xdotool`.

### 3. Title Sanitization
GeForce NOW window titles typically include `" on GeForce NOW"` and trademark symbols (`®`, `™`). These suffixes and symbols are stripped to produce a clean game name (e.g., `Cyberpunk 2077`).

### 4. Cover Art Lookup
Artwork is fetched on demand from public storefront APIs without requiring developer keys or OAuth:
1. **Steam Store Search** (`https://store.steampowered.com/api/storesearch/`): On a match, builds `https://cdn.akamai.steamstatic.com/steam/apps/<AppID>/header.jpg`.
2. **GOG Fallback** (`https://embed.gog.com/games/ajax/filtered`): Used when Steam returns no match.

### 5. Discord IPC & Multi-Client Support
To display games natively on your Discord profile with cover art:
- The daemon caches Discord's public detectable applications list (`discord_apps_cache.json` in `$XDG_STATE_HOME/geforcenow-presence/`) and fuzzy-matches the detected game title to an official Client ID.
- It passes the cover art URL directly in the `large_image` field of `SET_ACTIVITY`.

**Client & Socket Discovery:**
- Process detection scans `/proc` in a single pass for official Discord, Vesktop, Equibop, Legcord, ArmCord, WebCord, Dorion, Electron wrappers, and Flatpak wrappers, with a fallback live-socket check for standalone `arRPC` or unrecognized IPC clients.
- Socket discovery scans `$XDG_RUNTIME_DIR`, Flatpak runtime directories (`app/` and `.flatpak/*/xdg-run` for Vesktop, Discord, and Equibop), Snap (`snap.discord`), and `/tmp`.
- `Connect()` iterates over discovered sockets and skips stale or unresponsive sockets until a live IPC server completes the `v=1` handshake (with a 5-second read deadline).

### 6. Optional Game History (Process Spoofing)
Official Discord's 30-day activity history requires seeing a local process matching the game's executable name. When `enable_game_history` is enabled:
1. The expected executable name (e.g., `cs2.exe`) is read from the matched Discord app entry.
2. A lightweight dummy process is launched under that name in a temporary directory.
3. Its PID is passed in `SET_ACTIVITY` so the official Discord desktop client records the session.

*(Note: This only applies to the official Discord desktop client; Vesktop/arRPC does not perform local process scanning for 30-day history.)*
