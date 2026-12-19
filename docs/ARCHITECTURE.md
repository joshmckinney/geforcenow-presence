# Architecture & Design

## Overview

```text
┌───────────────────────────────┐   D-Bus / IPC   ┌───────────────────────┐
│ Compositor / Display          │◄───────────────►│  geforcenow-presence  │
│ (GNOME, Niri, Hypr, Sway,     │  window title   │      (Go binary)      │
│  KDE Plasma, X11)             │                 │                       │
└───────────────────────────────┘                 │  1. Detect GFN sess.  │
                                                  │  2. Get window title  │
┌───────────────────────────────┐   Unix Socket   │  3. Clean/remap name  │
│ Discord / Vesktop / Equibop   │◄───────────────►│  4. Lookup metadata   │
│ (Rich Presence IPC / arRPC)   │  SET_ACTIVITY   │  5. Update presence   │
└───────────────────────────────┘                 └───────────────────────┘
```

## Pipeline

### 1. Process & Session Detection
`detector.DetectState()` checks `/proc` for a running native GeForce NOW process (official `GeForceNOW` Flatpak as well as `geforcenow-electron` and `geforce-infinity`, ignoring Chromium/Electron `--type=` helper processes) and, when `detect_browser_gfn` is enabled, also checks for active GeForce NOW Browser / PWA (`play.geforcenow.com`) windows.

### 2. Window Title Detection & Event-Driven Watching
Because Wayland isolates window titles between applications, `detector` uses a unified window-selection pipeline across backends:
- **GNOME Wayland**: Queries the bundled GNOME Shell extension (`window-title-server@geforcenow-presence`) over session D-Bus (`GetWindowTitles` / `GetGFNTitle`) and subscribes to its `TitleChanged` signal.
- **Niri**: Queries `niri msg -j windows` and streams `niri msg --json event-stream` for instant updates.
- **Hyprland**: Queries `hyprctl clients -j` (typed JSON) and listens on Hyprland's `.socket2.sock` for instant window title events.
- **Sway**: Walks `swaymsg -t get_tree` and subscribes to `swaymsg -m -t subscribe '["window"]'`.
- **KDE Plasma 6 Wayland**: Queries `kdotool` when installed.
- **XWayland / X11**: Falls back to `xprop` and `xdotool`.

When an event-driven watcher is active, window changes trigger a debounced immediate check while the configurable polling timer remains as a fallback safety net.

### 3. Title Sanitization & Overrides
GeForce NOW window titles include localized wrappers (`" on GeForce NOW"`, `" auf GeForce NOW"`, `" sur GeForce NOW"`, `"GeForce NOW で ..."`, etc.) and trademark symbols (`®`, `™`). `cleanTitle()` strips localized prepositions/prefixes and symbols to produce a clean game name (e.g., `Example Game`), then applies any persistent `"game_overrides"` and `"ignored_games"` filters from `app_settings.json`.

### 4. Cover Art & Metadata Pipeline
Artwork and store links are resolved without requiring developer keys or OAuth, backed by a 14-day persistent disk cache (`$XDG_STATE_HOME/geforcenow-presence/art_cache.json`) with live invalidation when saving title overrides from the tray:
1. **Disk Cache**: Instant offline-capable lookup for previously played titles.
2. **Steam Store Search** (`https://store.steampowered.com/api/storesearch/`): Prefers Steam's `library_600x900.jpg` box art (falling back to `header.jpg`) plus the Steam Store URL for the **"View on Steam"** Discord RPC button.
3. **GOG Fallback** (`https://embed.gog.com/games/ajax/filtered`): Returns cover art plus the GOG Store URL for the **"View on GOG"** Discord RPC button when Steam returns no accurate match.
4. **Discord Native App Icon Fallback**: Uses `icon` / `cover_image` CDN URLs from Discord's detectable applications list for non-Steam/GOG exclusives (such as titles on other third-party storefronts).

### 5. Discord IPC & Multi-Client Support
To display games natively on your Discord profile with cover art:
- The daemon caches Discord's public detectable applications list (`discord_apps_cache.json` in `$XDG_STATE_HOME/geforcenow-presence/`) and matches titles using the sequel- and Roman-numeral-aware `internal/titlematch` scorer.
- It passes cover art URLs in `large_image`, optional GeForce NOW small-icon badges, and optional clickable `"buttons"` in `SET_ACTIVITY`.

**Client & Socket Discovery:**
- Process detection scans `/proc` in a single pass (handling both NUL-separated and Chromium/Electron space-rewritten `argv[0]`) for official Discord, Vesktop, Equibop, Legcord, ArmCord, WebCord, Dorion, Electron wrappers, and Flatpak wrappers, with a fallback live-socket check for standalone `arRPC` or unrecognized IPC clients.
- Socket discovery scans `$XDG_RUNTIME_DIR`, preferred Flatpak/Snap paths, dynamically globs all remaining Flatpak sandboxes (`app/*/discord-ipc-*` and `.flatpak/*/xdg-run/discord-ipc-*`), and `/tmp`.
- `Connect()` iterates over discovered sockets and skips stale or unresponsive sockets until a live IPC server completes the `v=1` handshake (with a 5-second read deadline). `SetActivity()` parses `evt == "ERROR"` replies and automatically retries without `buttons` if a client rejects them.

### 6. Optional Game History (Process Spoofing)
Official Discord's 30-day activity history requires seeing a local process matching the game's executable name. When `enable_game_history` is enabled:
1. The expected executable name (e.g., `game.exe`) is read from the matched Discord app entry.
2. A lightweight dummy process is launched under that name in a user-private (`0700`) directory (`$XDG_RUNTIME_DIR/geforcenow-presence-dummies`, falling back to `$XDG_CACHE_HOME/geforcenow-presence/geforcenow-presence-dummies` or a randomized temp directory) with path-traversal and symlink checks.
3. Its PID is passed in `SET_ACTIVITY` so the official Discord desktop client records the session.

*(Note: This only applies to the official Discord desktop client; Vesktop/arRPC does not perform local process scanning for 30-day history.)*

### 7. Quick-Comms, PipeWire Mic Mute, Gaming Mode & Gamepad Chords
- **Quick-Comms & OSD (`internal/comms/`)**: Toggles focus between GeForce NOW and Discord/Vesktop/Equibop/Legcord across Niri, Hyprland, Sway, KDE KWin, X11, and GNOME Wayland. On **Niri**, Quick-Comms floats, sizes, and centers Vesktop/Discord off-screen before revealing it above GeForce NOW, then restores its original workspace and tiling cleanly on toggle-back. On **GNOME Wayland**, the bundled Shell extension exposes `ToggleComms` (floating/pinning above fullscreen GFN) and `ShowOSD` (native Shell OSD pills). On **Niri, Hyprland, Sway, and KDE Wayland**, a zero-dependency pure-Go `zwlr_layer_shell_v1` (`LAYER_OVERLAY`) click-through OSD pill renders mic-mute and stealth-pause indicators directly above fullscreen games, with a replaceable Freedesktop notification fallback. PipeWire (`wpctl`) / PulseAudio (`pactl`) integration toggles default mic mute and detects active voice capture streams.
- **Gaming Rig Mode (`internal/gamemode/`)**: Engages automatically when a game session starts and cleanly releases on exit or shutdown:
  - Freedesktop `org.freedesktop.ScreenSaver.Inhibit` (with `org.gnome.SessionManager` fallback) to prevent screen blanking/locking during gamepad sessions.
  - `org.mpris.MediaPlayer2` auto-pause of actively playing media players with selective resume of only those paused players on exit.
  - `power-profiles-daemon` (`HoldProfile("performance")`) on system D-Bus, automatically restoring the previous profile on release.
  - Safe, argument-tokenized `on_game_start_command` and `on_game_stop_command` hooks with `GFN_GAME` and `GFN_EVENT` environment variables.
- **Gamepad Chords (`internal/gamepad/`)**: Pure-Go Linux `evdev` listener that discovers controllers via `/sys/class/input/event*/device/capabilities/key` and maps customizable chords (default: `Guide + LB` for Quick-Comms, `Guide + RB` for Mic Mute, and `Guide + Back` for Pause/Resume Presence, configurable live via tray **Gamepad Bindings** or `"gamepad_bindings"` in `app_settings.json`) with per-action cooldown debouncing.

### 8. D-Bus Control Service, CLI & Updater
The daemon exports `com.github.joshmckinney.GFNPresence` on the user session D-Bus (`com.github.joshmckinney.GFNPresence.Control`) with methods `ForceGame`, `ClearOverride`, `SetPaused`, `TogglePause`, `GetStatus`, `ToggleComms`, and `ToggleMicMute`, plus a `StatusChanged` signal. CLI subcommands (`status`, `comms`, `mute`, `pause`, `resume`, `toggle`, `force`, `clear`, `test`) talk to the running daemon over D-Bus (with standalone fallbacks for `comms`/`mute`), `doctor` inspects the local compositor, GFN session, audio/mic state, connected gamepads, update channel, and Discord/arRPC sockets read-only, and `update` (supporting `--beta` / `--stable` or `"update_channel"` in `app_settings.json`) downloads, verifies `SHA256SUMS.asc` against the embedded official PGP release signing key plus SHA-256 checksums, and applies the latest release matching the detected install method (RPM, DEB, or local tarball). Desktop notifications use `org.freedesktop.Notifications` over session D-Bus with `notify-send`/`zenity` fallbacks.
