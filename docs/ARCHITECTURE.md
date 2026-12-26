# Architecture

This document describes how `geforcenow-presence` changes a GeForce NOW session into a Discord Rich Presence. It also describes the other parts of the app: Quick-Comms, Gaming Mode, controller shortcuts, the D-Bus service, and the updater. For contribution tasks, see [CONTRIBUTING.md](CONTRIBUTING.md). For settings, see [CONFIGURATION.md](CONFIGURATION.md).

## Contents

- [System overview](#system-overview)
- [Presence pipeline](#presence-pipeline)
  - [1. Process and session detection](#1-process-and-session-detection)
  - [2. Window title detection](#2-window-title-detection)
  - [3. Title cleanup and overrides](#3-title-cleanup-and-overrides)
  - [4. Artwork and metadata](#4-artwork-and-metadata)
  - [5. Discord IPC and clients](#5-discord-ipc-and-clients)
  - [6. Optional Game History (process spoofing)](#6-optional-game-history-process-spoofing)
- [Other components](#other-components)
  - [7. Quick-Comms and on-screen indicator](#7-quick-comms-and-on-screen-indicator)
  - [8. Gaming Mode](#8-gaming-mode)
  - [9. Controller shortcuts](#9-controller-shortcuts)
  - [10. D-Bus service, CLI, and updater](#10-d-bus-service-cli-and-updater)
- [D-Bus API](#d-bus-api)
- [Package map](#package-map)

## System overview

```mermaid
flowchart LR
    subgraph Desktop
        C["Compositor or display<br/>(GNOME, Niri, Hyprland, Sway, KDE, X11)"]
        D["Discord, Vesktop, Equibop<br/>(Rich Presence IPC or arRPC)"]
        P["PipeWire, PulseAudio,<br/>MPRIS, power-profiles-daemon"]
    end
    subgraph Daemon["geforcenow-presence (Go)"]
        DET[detector]
        PRES[presence loop]
        META[metadata]
        RPC[discord IPC client]
        FEAT["comms, gamemode, gamepad"]
        BUS[dbussvc]
        UI["ui (GTK tray)"]
    end
    NET["Steam, GOG, Discord API, GitHub Releases"]
    C -- "window titles and events" --> DET
    DET --> PRES
    PRES --> META
    META -- HTTPS --> NET
    PRES --> RPC
    RPC -- "SET_ACTIVITY (Unix socket)" --> D
    PRES --> FEAT
    FEAT <--> P
    BUS <--> PRES
    UI <--> PRES
    CLI["CLI, Waybar, key bindings"] -- "session D-Bus" --> BUS
```

The app is one Go binary. One loop (`internal/presence`) connects detection, metadata, and Discord. The other components start from this loop or from the D-Bus service.

### One presence update

```mermaid
sequenceDiagram
    participant W as Window watcher or poll timer
    participant D as detector
    participant P as presence loop
    participant M as metadata
    participant R as discord IPC
    W->>P: window event (debounced) or timer tick
    P->>D: DetectState()
    D-->>P: GeForce NOW state and window title
    P->>P: clean title, apply game_overrides and ignored_games
    P->>M: request artwork and store URL
    M-->>P: artwork URL (cache, Steam, GOG, or Discord icon)
    P->>R: SET_ACTIVITY (name, artwork, buttons, start time)
    R-->>P: result (if Discord rejects buttons, send again without them)
    P-->>P: notify Gaming Mode and status listeners
```

## Presence pipeline

### 1. Process and session detection

Code: `internal/detector`, `internal/launcher`

`detector.DetectState()` reads `/proc` and looks for a native GeForce NOW process. It finds the official `GeForceNOW` Flatpak, `geforcenow-electron`, and `geforce-infinity`. It ignores the Chromium and Electron helper processes (`--type=`). If `detect_browser_gfn` is on, it also looks for GeForce NOW windows in a browser or PWA (`play.geforcenow.com`).

### 2. Window title detection

Code: `internal/detector/detector.go`, `internal/detector/watch.go`, `gnome-extension/`

Wayland isolates the window titles of different applications. The detector therefore uses one backend for each environment:

| Environment          | Query                                                                                                                         | Event source                                  |
| :------------------- | :---------------------------------------------------------------------------------------------------------------------------- | :-------------------------------------------- |
| GNOME Wayland        | The bundled Shell extension `window-title-server@geforcenow-presence` on the session D-Bus (`GetWindowTitles`, `GetGFNTitle`) | The `TitleChanged` signal of the extension    |
| Niri                 | `niri msg -j windows`                                                                                                         | `niri msg --json event-stream`                |
| Hyprland             | `hyprctl clients -j`                                                                                                          | Window events on the Hyprland `.socket2.sock` |
| Sway                 | `swaymsg -t get_tree`                                                                                                         | `swaymsg -m -t subscribe '["window"]'`        |
| KDE Plasma 6 Wayland | `kdotool`, if installed                                                                                                       | None (polling only)                           |
| XWayland and X11     | `xprop` and `xdotool`                                                                                                         | None (polling only)                           |

If an event watcher is active, a window change starts a check after a short delay (debounce). The poll timer (`polling_interval`) always runs as a backup.

### 3. Title cleanup and overrides

Code: `cleanTitle()` in `internal/detector`, overrides in `internal/presence`

GeForce NOW window titles contain translated text, for example `" on GeForce NOW"`, `" auf GeForce NOW"`, `" sur GeForce NOW"`, and `"GeForce NOW で ..."`. They can also contain the symbols `®` and `™`. `cleanTitle()` removes this text and gives a clean name, for example `Example Game`. The app then applies `game_overrides` and `ignored_games`. A temporary override (`force`) has priority over both.

### 4. Artwork and metadata

Code: `internal/metadata`, `internal/steam`, `internal/gog`

The app does not need a developer key or OAuth. It keeps results for 14 days in `$XDG_STATE_HOME/geforcenow-presence/art_cache.json`. When you save a title correction in the tray, the app removes the old result. The app uses these sources in this order:

1. **Disk cache.** It gives results for games that you played before. It works offline.
2. **Steam Store search** (`store.steampowered.com/api/storesearch/`). The app prefers `library_600x900.jpg`, and uses `header.jpg` if the first image does not exist. The result also gives the Steam URL for the **View on Steam** button.
3. **GOG** (`embed.gog.com/games/ajax/filtered`). The app uses GOG when Steam has no good match. The result gives the cover and the GOG URL for the **View on GOG** button.
4. **Discord application icon.** The app uses the `icon` or `cover_image` URL from the Discord list of detectable applications. This source covers games from other stores.

### 5. Discord IPC and clients

Code: `internal/discord`, `internal/titlematch`

The app saves the public list of detectable Discord applications in `discord_apps_cache.json` (in `$XDG_STATE_HOME/geforcenow-presence/`). The `internal/titlematch` scorer compares the game title with this list to find the Discord client ID. The scorer understands sequel numbers and Roman numerals. The app sends the artwork in `large_image`. It can also send a small GeForce NOW icon and `buttons` in `SET_ACTIVITY`.

#### Client detection

- The app reads `/proc` one time. It looks for Discord, Vesktop, Equibop, Legcord, ArmCord, WebCord, Dorion, Electron wrappers, and Flatpak wrappers. It handles `argv[0]` with NUL characters and with the spaces that Chromium and Electron write.
- If the app finds no client process, it tests the sockets directly. This finds a separate `arRPC` and clients that the app does not know.

#### Socket detection

- The app searches `$XDG_RUNTIME_DIR`, the preferred Flatpak and Snap paths, all other Flatpak sandboxes (`app/*/discord-ipc-*` and `.flatpak/*/xdg-run/discord-ipc-*`), and `/tmp`.
- `Connect()` tries each socket. It skips sockets that are old or do not answer. It stops at the first socket that completes the `v=1` handshake. The read timeout is 5 seconds.
- `SetActivity()` reads replies with `evt == "ERROR"`. If a client rejects `buttons`, it sends the activity again without them.

### 6. Optional Game History (process spoofing)

Code: `internal/launcher`

The 30-day history of the official Discord client needs a local process with the name of the game executable. If `enable_game_history` is on, the app does these steps:

1. It reads the executable name (for example `game.exe`) from the matched Discord application.
2. It starts a small dummy process with this name. The process runs in a private folder (mode `0700`). The app checks the path for traversal and symbolic links. The folder is `$XDG_RUNTIME_DIR/geforcenow-presence-dummies`. If this folder is not available, the app uses `$XDG_CACHE_HOME/geforcenow-presence/geforcenow-presence-dummies`, and then a random temporary folder.
3. It sends the PID of the process in `SET_ACTIVITY`. The official Discord client then records the session.

> **Note:** This feature works only with the official Discord client. Vesktop and arRPC do not scan local processes.

## Other components

### 7. Quick-Comms and on-screen indicator

Code: `internal/comms`, `gnome-extension/`

Quick-Comms moves focus between GeForce NOW and Discord, Vesktop, Equibop, or Legcord. It works on Niri, Hyprland, Sway, KDE KWin, X11, and GNOME Wayland.

- **Niri:** The app makes the Discord window float, sets its size, and centers it outside the screen. It then shows the window above GeForce NOW. When you toggle back, it restores the original workspace and tiling.
- **GNOME Wayland:** The bundled Shell extension provides `ToggleComms` (floats the window above fullscreen GeForce NOW) and `ShowOSD` (shows the native Shell indicator).
- **Niri, Hyprland, Sway, KDE Wayland:** A small indicator for microphone mute and pause shows above fullscreen games. It uses `zwlr_layer_shell_v1` (`LAYER_OVERLAY`), has no external dependency, and does not take mouse clicks. If this protocol is not available, the app shows a desktop notification.
- **Microphone mute:** `wpctl` (PipeWire) or `pactl` (PulseAudio) mutes the default microphone. The app also detects active voice capture streams.

### 8. Gaming Mode

Code: `internal/gamemode`

Gaming Mode starts with a game session and stops when the session ends or when the app exits.

- `org.freedesktop.ScreenSaver.Inhibit` prevents the screen blank and the screen lock. If it is not available, the app uses `org.gnome.SessionManager`.
- `org.mpris.MediaPlayer2` pauses the players that play. When the game ends, the app resumes only these players.
- `power-profiles-daemon` (`HoldProfile("performance")` on the system bus) holds the profile during the session. The app then restores the previous profile.
- `disable_wifi_power_save` disables Wi-Fi power saving on active wireless interfaces via `iw dev <iface> set power_save off` (falling back to `sudo -n`) without disconnecting, and restores `on` when the session ends.
- The hooks `on_game_start_command` and `on_game_stop_command` run without a shell. They get `GFN_GAME` and `GFN_EVENT` in the environment. The timeout is 15 seconds.

### 9. Controller shortcuts

Code: `internal/gamepad`

A Go `evdev` listener finds controllers through `/sys/class/input/event*/device/capabilities/key`. It maps button combinations to actions and ignores repeated presses for a short time (cooldown). The default combinations are `Guide + LB` (Quick-Comms), `Guide + RB` (microphone mute), and `Guide + Back` (pause or resume). To change them, use the tray entry **Gamepad Bindings** or the key `gamepad_bindings`. See [Configuration](CONFIGURATION.md#gamepad-shortcuts).

### 10. D-Bus service, CLI, and updater

Code: `internal/dbussvc`, `cli.go`, `internal/updater`, `internal/ui`

- The app exports the [D-Bus API](#d-bus-api) on the user session bus. The commands `status`, `comms`, `mute`, `pause`, `resume`, `toggle`, `force`, `clear`, and `test` use this API. The commands `comms` and `mute` also work without the app.
- `doctor` reads the state of the compositor, the GeForce NOW session, audio, controllers, the update channel, and the Discord and arRPC sockets. It does not change anything.
- `update` (with `--beta`, `--stable`, or `update_channel`) downloads the release for your installation type (RPM, DEB, or tarball). It checks `SHA256SUMS.asc` against the release signing key that is part of the binary. It checks the SHA-256 checksums. It then installs the release.
- Desktop notifications use `org.freedesktop.Notifications` on the session bus. If this is not available, the app uses `notify-send` or `zenity`.

## D-Bus API

| Item        | Value                                         |
| :---------- | :-------------------------------------------- |
| Bus         | Session                                       |
| Name        | `com.github.joshmckinney.GFNPresence`         |
| Object path | `/com/github/joshmckinney/GFNPresence`        |
| Interface   | `com.github.joshmckinney.GFNPresence.Control` |

### Methods

| Method          | Input            | Output             | Description                                                |
| :-------------- | :--------------- | :----------------- | :--------------------------------------------------------- |
| `ForceGame`     | `gameName` (`s`) | None               | Sets the game name.                                        |
| `ClearOverride` | None             | None               | Removes the forced name and starts automatic detection.    |
| `SetPaused`     | `paused` (`b`)   | None               | Pauses or resumes the presence.                            |
| `TogglePause`   | None             | `paused` (`b`)     | Toggles the pause state and returns the new state.         |
| `GetStatus`     | None             | `statusJson` (`s`) | Returns the status as JSON.                                |
| `ToggleComms`   | None             | `target` (`s`)     | Toggles Quick-Comms and returns the window that has focus. |
| `ToggleMicMute` | None             | `muted` (`b`)      | Toggles the microphone mute and returns the new state.     |

### Signals

| Signal          | Arguments          | Description                                                |
| :-------------- | :----------------- | :--------------------------------------------------------- |
| `StatusChanged` | `statusJson` (`s`) | Sent when the state, the game, or the pause state changes. |

**Status JSON.** `GetStatus`, `StatusChanged`, and `geforcenow-presence status --json` use this format:

```json
{
  "state": "playing",
  "game": "Example Game",
  "elapsed_secs": 1234,
  "paused": false,
  "client_id": "...",
  "override": "",
  "method": "niri"
}
```

The keys `client_id`, `override`, and `method` are not present when they are empty. This example calls `GetStatus`:

```bash
busctl --user call com.github.joshmckinney.GFNPresence \
  /com/github/joshmckinney/GFNPresence \
  com.github.joshmckinney.GFNPresence.Control GetStatus
```

## Package map

| Package                                           | Task                                                                        |
| :------------------------------------------------ | :-------------------------------------------------------------------------- |
| `main.go`, `cli.go`                               | Program start, single-instance lock, embedded translations, CLI commands    |
| `internal/presence`                               | Main loop, pause, overrides, button fallback                                |
| `internal/detector`                               | Process and window detection, compositor watchers, embedded GNOME extension |
| `internal/metadata`, `steam`, `gog`, `titlematch` | Artwork lookup and title matching                                           |
| `internal/discord`                                | IPC client, socket detection, application cache                             |
| `internal/launcher`                               | GeForce NOW and Discord launchers, Game History dummy process               |
| `internal/comms`                                  | Quick-Comms, on-screen indicator, microphone mute                           |
| `internal/gamemode`, `gamepad`                    | Gaming Mode and controller shortcuts                                        |
| `internal/dbussvc`                                | D-Bus service and client functions                                          |
| `internal/config`, `i18n`                         | Settings and translations                                                   |
| `internal/ui`                                     | Tray, status icons, notifications                                           |
| `internal/updater`                                | Verified updater                                                            |
