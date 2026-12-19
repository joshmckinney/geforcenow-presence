<div align="center">
  <h1>GeForce NOW Rich Presence for Discord (Linux)</h1>
  <p>
    Automatically display the game you are playing on <a href="https://international.download.nvidia.com/GFNLinux/flatpak/geforcenow.flatpakrepo">GeForce NOW</a>
    as your Discord Rich Presence on Linux, with game artwork and elapsed playtime.
  </p>

  [![Latest Release](https://img.shields.io/github/v/release/joshmckinney/geforcenow-presence?style=for-the-badge&color=00C853&logo=github)](https://github.com/joshmckinney/geforcenow-presence/releases/latest)
  [![Downloads](https://img.shields.io/github/downloads/joshmckinney/geforcenow-presence/total?style=for-the-badge&color=2962FF&logo=github)](https://github.com/joshmckinney/geforcenow-presence/releases)
  <br>
  [![CI](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/ci.yml/badge.svg)](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/ci.yml)
  [![Test](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/test.yml/badge.svg)](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/test.yml)
  [![Build](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/build.yml/badge.svg)](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/build.yml)
  [![Lint](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/lint.yml/badge.svg)](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/lint.yml)
  [![Security](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/security.yml/badge.svg)](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/security.yml)
</div>

---

## Features

- **Multi-client Discord support** — Works with official Discord (native RPM/DEB, Flatpak, Snap), [Vesktop](https://github.com/Vencord/Vesktop) (native & Flatpak via arRPC), [Equibop](https://github.com/Equicord/Equibop), and other IPC/arRPC-compatible clients.
- **Quick-Comms & PipeWire mic mute** — One-keystroke or gamepad toggle (`geforcenow-presence comms` / `mute`) that pops Vesktop/Discord as a floating overlay right over GeForce NOW (and restores its original tiling/workspace on toggle-back in Niri and GNOME Wayland, with native IPC switching on Hyprland, Sway, KDE, and X11) plus global PipeWire/PulseAudio mic mute with a fullscreen-visible `wlr-layer-shell` / GNOME Shell OSD pill.
- **Automatic Gaming Mode** — While a GeForce NOW game is active, automatically inhibits desktop screen lock/idle (essential for gamepad play), optionally pauses active MPRIS music players and resumes them on exit, optionally holds `performance` power profile via `power-profiles-daemon`, and runs optional `on_game_start_command` / `on_game_stop_command` hooks.
- **Pure-Go Gamepad Shortcuts** — Hold `Guide + LB` (Quick-Comms), `Guide + RB` (Mic Mute), or `Guide + Back` (Pause Presence) directly from any standard Linux controller (`/dev/input/event*`)—with live custom button remapping right from the system tray (`Gamepad Bindings`) or `app_settings.json`.
- **Automatic & instant game detection** — Detects both the official GeForce NOW Flatpak and **Browser / PWA** sessions (Chrome, Chromium, Edge, Brave, Firefox, Vivaldi) with event-driven instant updates on Niri, Hyprland, Sway, and GNOME Wayland, plus KDE Plasma (`kdotool` / XWayland) and X11 support.
- **Box art, Discord app icons & clickable buttons** — Looks up crisp Steam box art (`library_600x900.jpg` with `header.jpg` fallback), GOG covers + store links, and official Discord app icons (covering titles from other storefronts as well with zero API keys), caches lookups to disk, uses strict sequel-aware matching (`titlematch`) for Discord Client IDs, and optionally shows **"View on Steam"** or **"View on GOG"** buttons.
- **Zero-JSON system tray & persistent config** — Pause/resume presence, **Hide This Game**, **Fix Game Title / Artwork…**, or **Test Discord Presence** in one click, pick your preferred **Discord Client** (`Auto`, `Discord`, `Vesktop`, `Equibop`, `Legcord`) and **GeForce NOW Client** (`Auto`, `Official Flatpak`, `Browser`, `Browser PWA`, `GeForce NOW Electron`), manage polling interval, startup delay, status icon colors, language (17 embedded locales), browser/PWA detection, auto-start, and PGP + SHA-256 verified in-app updates (stable or beta).
- **Optional 30-day Game History** — Spoofs the matched game executable via a lightweight dummy process so official Discord records GeForce NOW sessions in activity history (disabled by default).
- **CLI, Waybar & diagnostics** — Control the running daemon (`status --json`, `status --waybar`, `pause`, `resume`, `toggle`, `force`, `clear`) over session D-Bus, apply verified updates (`update`), run `geforcenow-presence doctor` for instant troubleshooting, and receive native Freedesktop desktop notifications.
- **XDG-compliant & lightweight** — Compiled Go binary with a systemd user service and single-instance lock file.

---

## Requirements

| Requirement | Details |
|:---|:---|
| **OS** | Linux (tested on Fedora 43–45 with KDE Plasma, Niri, and GNOME) |
| **GeForce NOW** | [Official NVIDIA Flatpak](https://international.download.nvidia.com/GFNLinux/flatpak/geforcenow.flatpakrepo) (`com.nvidia.geforcenow`), **Browser / PWA** (`play.geforcenow.com` in Chrome, Chromium, Edge, Brave, Firefox, Vivaldi), or 3rd-party Electron wrappers (`geforcenow-electron`, `geforce-infinity`) |
| **Discord Client** | Official Discord (RPM/DEB, Flatpak, Snap), [Vesktop](https://github.com/Vencord/Vesktop) (native or Flatpak), [Equibop](https://github.com/Equicord/Equibop), Legcord, ArmCord, WebCord, or Dorion |
| **Desktop / Compositor** | KDE Plasma (Wayland/XWayland), Niri, Hyprland, Sway, GNOME (Wayland), or X11 |
| **Build Dependencies** *(source builds only)* | Go 1.25+, GTK3 & Ayatana AppIndicator dev headers:<br>• Debian/Ubuntu: `libgtk-3-dev libayatana-appindicator3-dev`<br>• Fedora/RHEL: `gtk3-devel libayatana-appindicator-gtk3-devel` |

> **Notes:**
> - **Browser & PWA sessions:** Supported out of the box for Chrome, Chromium, Edge, Brave, Firefox, and Vivaldi (including installed `play.geforcenow.com` PWAs). Toggle **Detect GeForce NOW in Browser / PWA** in the tray menu (or `"detect_browser_gfn"` in `app_settings.json`) to restrict detection strictly to the Flatpak app.
> - **Vesktop / arRPC:** Ensure **Enable Rich Presence (arRPC)** is enabled in Vesktop settings. Optional 30-day **Game History** (dummy process spoofing) only applies to the official Discord desktop client, as Vesktop uses web-based arRPC rather than local process scanning.
> - **Multiple Discord / GeForce NOW clients:** Choose your preferred launch targets under **Configuration → Discord Client** (`auto`, `discord`, `vesktop`, `equibop`, `legcord`) and **Configuration → GeForce NOW Client** (`auto`, `flatpak`, `browser`, `pwa`, `geforcenow-electron`), or set `"discord_launch_command"` / `"gfn_launch_command"` in `~/.config/geforcenow-presence/app_settings.json` for custom wrappers or flags.
> - **Ignored games, overrides & lifecycle hooks:** Use the tray (**Hide This Game** / **Fix Game Title / Artwork…**) or configure `"ignored_games"`, `"game_overrides"`, `"custom_client_id"`, `"on_game_start_command"`, and `"on_game_stop_command"` (receives `GFN_GAME` and `GFN_EVENT`) in `~/.config/geforcenow-presence/app_settings.json`.
> - **Localized Discord status:** The `"Playing on GeForce NOW"` status line automatically matches your active UI language. To pin a specific string (e.g., English on international servers), set `"custom_gfn_status"` in `~/.config/geforcenow-presence/app_settings.json`.

---

## Installation

### Native Package Repositories (Recommended — Automatic OS Updates)

Add the GPG-signed repository once so `dnf upgrade`, `apt upgrade`, GNOME Software, and KDE Discover update `geforcenow-presence` automatically:

```bash
# Fedora / RHEL / openSUSE (DNF)
sudo curl -fsSL https://joshmckinney.github.io/geforcenow-presence/geforcenow-presence.repo -o /etc/yum.repos.d/geforcenow-presence.repo
sudo dnf install geforcenow-presence

# Debian / Ubuntu / Mint (APT)
sudo curl -fsSL https://joshmckinney.github.io/geforcenow-presence/geforcenow-presence.gpg -o /usr/share/keyrings/geforcenow-presence.gpg
echo "deb [arch=amd64 signed-by=/usr/share/keyrings/geforcenow-presence.gpg] https://joshmckinney.github.io/geforcenow-presence/apt ./" | sudo tee /etc/apt/sources.list.d/geforcenow-presence.list
sudo apt update && sudo apt install geforcenow-presence
```

### Direct Package Download

Or download the latest `.rpm`, `.deb`, or `.tar.gz` release directly from the [Releases page](https://github.com/joshmckinney/geforcenow-presence/releases/latest) and install with your package manager:

```bash
# Fedora / RHEL / openSUSE
# 1. Import the official release signing key (required on Fedora 45+)
sudo rpmkeys --import https://github.com/joshmckinney/geforcenow-presence/releases/latest/download/RPM-GPG-KEY-geforcenow-presence
# 2. Install the signed RPM
sudo dnf install ./geforcenow-presence-*.rpm

# Debian / Ubuntu / Mint
sudo apt install ./geforcenow-presence-*.deb
```

#### Verifying Releases

Official releases include signed RPM/DEB packages, a GPG-signed `SHA256SUMS.asc`, the public key [`RPM-GPG-KEY-geforcenow-presence`](RPM-GPG-KEY-geforcenow-presence), and GitHub SLSA build provenance attestations.

- **Official Release Signing Key Fingerprint:** `482A F888 7FA3 F114 D9FE 0AC6 EF9C 38EC 2BB6 38CF`

```bash
# 1. Verify RPM signature (after importing RPM-GPG-KEY-geforcenow-presence)
rpmkeys -Kv ./geforcenow-presence-*.rpm

# 2. Verify SHA256SUMS signature and artifact checksums (.tar.gz, .deb, .rpm)
gpg --import RPM-GPG-KEY-geforcenow-presence
gpg --verify SHA256SUMS.asc SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS

# 3. Verify GitHub Actions build provenance (optional, requires GitHub CLI)
gh attestation verify ./geforcenow-presence-*.rpm --repo joshmckinney/geforcenow-presence
```

### Build from Source

```bash
git clone https://github.com/joshmckinney/geforcenow-presence.git
cd geforcenow-presence
make install
make enable
```

`make install` installs everything under your home directory (no `sudo` required):

| Component | Location |
|:---|:---|
| **Binary** | `~/.local/bin/geforcenow-presence` |
| **Config** | `~/.config/geforcenow-presence/app_settings.json` |
| **Translations** | `~/.local/share/geforcenow-presence/lang/` |
| **Logs & Cache** | `~/.local/state/geforcenow-presence/` |
| **GNOME Extension** | `~/.local/share/gnome-shell/extensions/window-title-server@geforcenow-presence/` |
| **Systemd Service** | `~/.config/systemd/user/geforcenow-presence.service` |
| **Desktop Entry** | `~/.local/share/applications/geforcenow-presence.desktop` |

> **GNOME Wayland only:** After the first install, log out and back in so GNOME Shell loads the window-title extension. KDE Plasma, Niri, Hyprland, Sway, and X11 work immediately without logging out.

---

## Usage

### Foreground (Debugging)

```bash
./geforcenow-presence
./geforcenow-presence --delay 10    # wait 10s before starting
./geforcenow-presence --interval 5  # poll every 5s
```

### Service Management

```bash
make enable     # start now and enable on login
make status     # check service status
make restart    # restart the background service
make disable    # stop and disable auto-start
```

### CLI & Waybar Integration

Control or inspect a running daemon from scripts, keybindings, or status bars:

```bash
geforcenow-presence status             # human-readable status
geforcenow-presence status --json      # JSON status payload
geforcenow-presence status --waybar    # Waybar custom module JSON
geforcenow-presence comms              # Quick-Comms: toggle focus between GFN and Discord/Vesktop
geforcenow-presence mute               # toggle PipeWire/PulseAudio mic mute with OSD feedback
geforcenow-presence mute --status      # query current microphone mute state (--json supported)
geforcenow-presence pause              # pause Discord Rich Presence
geforcenow-presence resume             # resume Discord Rich Presence
geforcenow-presence toggle             # toggle pause state
geforcenow-presence force "Example Game"
geforcenow-presence clear              # resume automatic detection
geforcenow-presence test               # verify live Discord / Vesktop RPC connectivity
geforcenow-presence update             # download, PGP + SHA-256 verify, and apply latest release
geforcenow-presence update --check     # check if a newer release is available
geforcenow-presence update --beta      # check/install pre-releases (e.g. -rc.1) using the beta channel
geforcenow-presence doctor             # diagnose compositor, GFN & Discord IPC
```

Example **Waybar** module (`~/.config/waybar/config.jsonc`):

```json
"custom/geforcenow": {
  "exec": "geforcenow-presence status --waybar",
  "return-type": "json",
  "interval": 5,
  "format": "🎮 {}",
  "on-click": "geforcenow-presence toggle"
}
```

### System Tray

Right-click the tray icon to:
- **Pause Presence** / resume broadcasting without stopping the daemon
- **Gamepad Shortcuts** & **Gamepad Bindings** — enable/disable controller chords in one click and remap **Modifier**, **Quick-Comms**, **Mic Mute**, and **Pause Presence** live (or disable individual actions / reset to defaults)
- Override, fix permanently, or hide games (**Force Game Name...** / **Fix Game Title / Artwork...** / **Hide This Game** / **Clear Override**)
- **Configuration** (organized into submenus):
  - **Presence & Detection** — toggle `"Playing on GeForce NOW"` status, `"View on Steam"` / `"View on GOG"` button, Browser/PWA detection, 30-day Game History, polling interval (applied live), and **Test Discord Presence**
  - **Gaming Mode** — toggle **Prevent Screen Lock While Gaming**, **Auto-Pause Music While Gaming**, and **Performance Power Profile**
  - **Startup & Launch** — toggle auto-start on login, launch-with-app options, and startup delay
  - **Discord Client** & **GeForce NOW Client** — pick your preferred launch targets
  - **Custom Status Colors** & **Language** (17 embedded locales)
  - **Open Configuration Folder**
- **Open Logs** (`~/.local/state/geforcenow-presence/geforce_presence.log`)
- **Updates** — view current version, check for PGP + SHA-256 verified updates, and opt into **Include Pre-release Updates (Beta)** (when an update is found, a 1-click **Update Available** item appears at the top of the tray)

---

## Uninstalling

```bash
make uninstall
```

This stops and disables the systemd service and removes the binary, translations, service file, desktop entry, and GNOME extension. User config and state files are preserved; remove them manually if desired:

```bash
rm -rf ~/.config/geforcenow-presence ~/.local/state/geforcenow-presence
```

---

## Documentation

- [Architecture & Design](docs/ARCHITECTURE.md) — Detection pipeline, metadata lookup, and Discord IPC mechanics.
- [Building & Releasing](docs/BUILDING_AND_RELEASING.md) — Source compilation, packaging (`.tar.gz`, `.deb`, `.rpm`), and CI/CD.
- [Contributing](docs/CONTRIBUTING.md) — Project layout and guides for adding compositors or browser support.
- [Security Policy](SECURITY.md) — Private vulnerability reporting, threat model, and release verification.

---

## Contributing

Issues and pull requests are welcome on [GitHub](https://github.com/joshmckinney/geforcenow-presence/issues). Please include the output of `geforcenow-presence doctor` when filing bug reports. Help is especially appreciated for:
- Additional Wayland compositors (River, COSMIC, Labwc, etc.)
- Translations and localization review (`lang/*.json`)
- Testing across distributions, browsers, and Discord clients

---

## License & Credits

Licensed under the **MIT License** — see [LICENSE](LICENSE) for details.

- Originally inspired by [GeForce NOW Rich Presence](https://github.com/KarmaDevz/GeForce-NOW-Rich-Presence) by [KarmaDevz](https://github.com/KarmaDevz), rewritten in Go for Linux/Wayland by [Josh McKinney](https://github.com/joshmckinney).
- Vesktop support adapted from [sdrcgh/geforcenow-presence-vesktop](https://github.com/sdrcgh/geforcenow-presence-vesktop) by [Siadric / sdrcgh](https://github.com/sdrcgh) (MIT License).

---

## Disclaimer

This project is not affiliated with NVIDIA, GeForce NOW, Discord, Valve, or GOG. All trademarks belong to their respective owners. See [LICENSE](LICENSE) for full terms.
