<div align="center">
  <h1>GeForce NOW Rich Presence for Discord (Linux)</h1>
  <p>
    Show the game that you play on <a href="https://international.download.nvidia.com/GFNLinux/flatpak/geforcenow.flatpakrepo">GeForce NOW</a>
    as your Discord Rich Presence on Linux. The presence includes game artwork and the play time.
  </p>

  [![Latest Release](https://img.shields.io/github/v/release/joshmckinney/geforcenow-presence?style=for-the-badge&color=00C853&logo=github)](https://github.com/joshmckinney/geforcenow-presence/releases/latest)
  [![Downloads](https://img.shields.io/github/downloads/joshmckinney/geforcenow-presence/total?style=for-the-badge&color=2962FF&logo=github)](https://github.com/joshmckinney/geforcenow-presence/releases)
  <br>
  [![CI](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/ci.yml/badge.svg)](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/ci.yml)
  [![Security](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/security.yml/badge.svg)](https://github.com/joshmckinney/geforcenow-presence/actions/workflows/security.yml)
  [![License: MIT](https://img.shields.io/github/license/joshmckinney/geforcenow-presence)](LICENSE)
</div>

---

## Quick start

On Fedora, RHEL, or openSUSE, do these steps:

```bash
sudo curl -fsSL https://joshmckinney.github.io/geforcenow-presence/geforcenow-presence.repo -o /etc/yum.repos.d/geforcenow-presence.repo
sudo dnf install geforcenow-presence
systemctl --user enable --now geforcenow-presence
geforcenow-presence doctor
```

For Debian and Ubuntu, see [Installation](#installation). Open GeForce NOW and start a game. Your Discord profile changes in a few seconds. If it does not change, see [Troubleshooting](docs/TROUBLESHOOTING.md).

---

## Features

- **Game detection.** The app finds games in the official GeForce NOW Flatpak, in Electron wrappers, and in browser or PWA sessions. On Niri, Hyprland, Sway, and GNOME Wayland, window events update the presence at once. KDE Plasma and X11 are also supported.
- **Artwork and buttons.** The app gets box art from Steam and GOG. It also uses Discord application icons. The presence can show a **View on Steam** or **View on GOG** button. You do not need an API key.
- **Discord clients.** The app works with Discord (RPM, DEB, Flatpak, Snap), [Vesktop](https://github.com/Vencord/Vesktop), [Equibop](https://github.com/Equicord/Equibop), Legcord, and other IPC or arRPC clients.
- **Quick-Comms and microphone mute.** One key press or controller button combination shows Discord above your game. Another one mutes your microphone. An on-screen indicator is visible above fullscreen games.
- **Gaming Mode.** The app prevents the screen lock. It can pause your music and hold the performance power profile. It can also run your own commands at game start and game end.
- **Controller shortcuts.** Hold `Guide + LB` for Quick-Comms. Hold `Guide + RB` to mute the microphone. Hold `Guide + Back` to pause the presence. You can change the buttons.
- **Tray and CLI.** Use the tray menu to pause the presence, correct a game title, hide a game, or change settings. Use the [CLI](#cli-and-waybar) in scripts and in Waybar.
- **Verified updates.** The updater checks a PGP signature and a SHA-256 checksum before it installs a release. You can select the stable or the beta channel.
- **Languages.** The app has 17 languages. An optional 30-day Discord game history is available.

---

## Requirements

| Item | Details |
| :--- | :--- |
| Operating system | Linux. The project tests on Fedora 43 to 45 with KDE Plasma, Niri, and GNOME. |
| GeForce NOW | The [official NVIDIA Flatpak](https://international.download.nvidia.com/GFNLinux/flatpak/geforcenow.flatpakrepo) (`com.nvidia.geforcenow`), a browser or PWA session at `play.geforcenow.com`, or an Electron wrapper (`geforcenow-electron`, `geforce-infinity`). |
| Browsers | Chrome, Chromium, Edge, Brave, Firefox, LibreWolf, Zen, Vivaldi, Opera, Thorium, Floorp, and Waterfox. This includes installed PWAs. |
| Discord client | Discord, Vesktop, Equibop, Legcord, ArmCord, WebCord, or Dorion. |
| Desktop | KDE Plasma (Wayland or XWayland), Niri, Hyprland, Sway, GNOME (Wayland), or X11. |
| Source build only | Go 1.25 or later, and the GTK3 and Ayatana AppIndicator development headers. See [Building](docs/BUILDING_AND_RELEASING.md#prerequisites). |

> **Note:** For Vesktop and Equibop, turn on **Enable Rich Presence (arRPC)** in the client settings. The optional 30-day game history works only with the official Discord client.

---

## Installation

### Package repositories (recommended)

The package repositories are signed with GPG. Your package manager then installs updates for you.

```bash
# Fedora, RHEL, openSUSE (DNF)
sudo curl -fsSL https://joshmckinney.github.io/geforcenow-presence/geforcenow-presence.repo -o /etc/yum.repos.d/geforcenow-presence.repo
sudo dnf install geforcenow-presence

# Debian, Ubuntu, Mint (APT)
sudo curl -fsSL https://joshmckinney.github.io/geforcenow-presence/geforcenow-presence.gpg -o /usr/share/keyrings/geforcenow-presence.gpg
echo "deb [arch=amd64 signed-by=/usr/share/keyrings/geforcenow-presence.gpg] https://joshmckinney.github.io/geforcenow-presence/apt ./" | sudo tee /etc/apt/sources.list.d/geforcenow-presence.list
sudo apt update && sudo apt install geforcenow-presence
```

### Direct download

Download the `.rpm`, `.deb`, or `.tar.gz` file from the [Releases page](https://github.com/joshmckinney/geforcenow-presence/releases/latest). Then install it:

```bash
# Fedora, RHEL, openSUSE
# Import the signing key first. Fedora 45 and later require this.
sudo rpmkeys --import https://github.com/joshmckinney/geforcenow-presence/releases/latest/download/RPM-GPG-KEY-geforcenow-presence
sudo dnf install ./geforcenow-presence-*.rpm

# Debian, Ubuntu, Mint
sudo apt install ./geforcenow-presence-*.deb
```

#### Verifying releases

Each release contains signed RPM and DEB packages, a signed `SHA256SUMS.asc` file, the public key [`RPM-GPG-KEY-geforcenow-presence`](RPM-GPG-KEY-geforcenow-presence), and GitHub build provenance attestations. The key fingerprint is in [SECURITY.md](SECURITY.md#release-verification).

```bash
# 1. Verify the RPM signature (after you import the public key)
rpmkeys -Kv ./geforcenow-presence-*.rpm

# 2. Verify the signature of SHA256SUMS, then the checksums
gpg --import RPM-GPG-KEY-geforcenow-presence
gpg --verify SHA256SUMS.asc SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS

# 3. Verify the build provenance (optional, needs the GitHub CLI)
gh attestation verify ./geforcenow-presence-*.rpm --repo joshmckinney/geforcenow-presence
```

### Build from source

```bash
git clone https://github.com/joshmckinney/geforcenow-presence.git
cd geforcenow-presence
make install
make enable
```

`make install` does not need `sudo`. It installs these files in your home folder:

| Component | Location |
| :--- | :--- |
| Binary | `~/.local/bin/geforcenow-presence` |
| Settings | `~/.config/geforcenow-presence/app_settings.json` |
| Translations | `~/.local/share/geforcenow-presence/lang/` |
| Logs and cache | `~/.local/state/geforcenow-presence/` |
| GNOME extension | `~/.local/share/gnome-shell/extensions/window-title-server@geforcenow-presence/` |
| Systemd user service | `~/.config/systemd/user/geforcenow-presence.service` |
| Desktop entry | `~/.local/share/applications/geforcenow-presence.desktop` |

> **Important:** On GNOME Wayland, log out and log in again after the first installation. GNOME Shell then loads the window title extension. Other desktops do not need this step.

---

## Usage

### Run in the foreground

Use this mode to find problems.

```bash
./geforcenow-presence
./geforcenow-presence --delay 10      # wait 10 seconds before start
./geforcenow-presence --interval 5    # check every 5 seconds
```

### Manage the background service

```bash
make enable     # start now and start at login
make status     # show the service status
make restart    # restart the service
make disable    # stop the service and do not start at login
```

If you installed a package, use `systemctl --user enable --now geforcenow-presence`.

### CLI and Waybar

Use these commands in scripts, key bindings, and status bars:

| Command | Action |
| :--- | :--- |
| `status [--json \| --waybar]` | Shows the status as text, JSON, or Waybar module JSON. |
| `pause`, `resume`, `toggle` | Pauses, resumes, or toggles the presence. |
| `force "Game Name"` | Sets the game name for a short time. |
| `clear` | Removes the forced name and starts automatic detection again. |
| `comms` | Quick-Comms. Moves focus between GeForce NOW and Discord. |
| `mute [--status] [--json]` | Toggles the microphone mute, or shows the mute state. |
| `test` | Tests the connection to Discord. |
| `update [--check] [--beta \| --stable]` | Checks for a new release, or installs it. |
| `doctor` | Checks the compositor, GeForce NOW, Discord, audio, and controllers. |
| `gamepad-listen` | Prints live controller button names and raw evdev codes for custom bindings. |
| `version`, `--version` | Shows the version. |
| `help`, `--help` | Shows the usage text. |

This example is a Waybar module for `~/.config/waybar/config.jsonc`:

```json
"custom/geforcenow": {
  "exec": "geforcenow-presence status --waybar",
  "return-type": "json",
  "interval": 5,
  "format": "GFN {}",
  "on-click": "geforcenow-presence toggle"
}
```

### System tray

Right-click the tray icon. The menu lets you pause the presence, change the gamepad buttons, and force, correct, or hide a game. The **Configuration** submenu contains the settings. The menu also opens the log and checks for updates. The [tray menu map](docs/CONFIGURATION.md#tray-menu-map) shows the setting for each entry.

### Configuration

The app keeps all settings in `~/.config/geforcenow-presence/app_settings.json`. The [Configuration reference](docs/CONFIGURATION.md) lists all settings and their default values.

---

## Uninstalling

```bash
make uninstall
```

For a package installation, use `dnf remove geforcenow-presence` or `apt remove geforcenow-presence`.

This command stops the service. It removes the binary, translations, service file, desktop entry, and GNOME extension. It keeps your settings and state. To remove them, run:

```bash
rm -rf ~/.config/geforcenow-presence ~/.local/state/geforcenow-presence
```

---

## Documentation

| Document | For | Content |
| :--- | :--- | :--- |
| [Configuration](docs/CONFIGURATION.md) | Users | All settings, hook commands, gamepad buttons, tray menu map |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | Users | Problems and solutions, based on `doctor` |
| [FAQ](docs/FAQ.md) | Users | Short answers to common questions |
| [Architecture](docs/ARCHITECTURE.md) | Contributors | Detection, metadata, Discord IPC, D-Bus API |
| [Contributing](docs/CONTRIBUTING.md) | Contributors | Project layout, checks, how to add a compositor or browser |
| [Building and releasing](docs/BUILDING_AND_RELEASING.md) | Maintainers | Packages, CI, signing, release procedure |
| [Security policy](SECURITY.md) | Everyone | How to report a problem, threat model, release verification |
| [Changelog](CHANGELOG.md) | Everyone | Where to find release notes |

---

## Contributing

We welcome issues and pull requests. Read the [Contributing guide](docs/CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md) first. Add the output of `geforcenow-presence doctor` to each bug report.

We need help with these tasks: more Wayland compositors (River, COSMIC, Labwc), translations (`lang/*.json`), and tests on more distributions, browsers, and Discord clients.

---

## License and credits

This project uses the **MIT License**. See [LICENSE](LICENSE).

- The project started from [GeForce NOW Rich Presence](https://github.com/KarmaDevz/GeForce-NOW-Rich-Presence) by [KarmaDevz](https://github.com/KarmaDevz). [Josh McKinney](https://github.com/joshmckinney) rewrote it in Go for Linux and Wayland.
- The Vesktop support comes from [sdrcgh/geforcenow-presence-vesktop](https://github.com/sdrcgh/geforcenow-presence-vesktop) by [Siadric / sdrcgh](https://github.com/sdrcgh) (MIT License).

## Disclaimer

NVIDIA, GeForce NOW, Discord, Valve, and GOG do not support or endorse this project. All trademarks belong to their owners. See [DISCLAIMER.md](DISCLAIMER.md) for the full disclaimer.
