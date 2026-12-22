# Troubleshooting

Start with the diagnostic command. It only reads data and is safe to run at any time.

```bash
geforcenow-presence doctor
```

The command shows these items: the desktop and session type, the window tools that it found, the language, the GeForce NOW state and game, the Discord sockets, the D-Bus service, the microphone backend, the controllers, the Gaming Mode settings, the update channel, and the file paths. Each line starts with `[OK]`, `[INFO]`, or `[WARN]`. Add the complete output to each bug report.

The app writes its log to `~/.local/state/geforcenow-presence/geforce_presence.log`. To open the log, use the tray entry **Open Logs**. To read the service log, run:

```bash
journalctl --user -u geforcenow-presence -e
```

## Index

| Problem | Section |
| :--- | :--- |
| The presence does not show in Discord | [No presence in Discord](#no-presence-in-discord) |
| `doctor` finds no Discord socket | [No Discord socket](#no-discord-socket) |
| The game is not detected, or the title is wrong | [Game not detected](#game-not-detected) |
| The artwork or the button is wrong or missing | [Wrong artwork or button](#wrong-artwork-or-button) |
| The tray icon is not visible | [No tray icon](#no-tray-icon) |
| Detection does not work on GNOME Wayland | [GNOME extension not loaded](#gnome-extension-not-loaded) |
| The controller buttons do nothing | [Controller buttons do nothing](#controller-buttons-do-nothing) |
| Quick-Comms or microphone mute does not work | [Quick-Comms or microphone mute fails](#quick-comms-or-microphone-mute-fails) |
| An update fails | [Update fails](#update-fails) |
| A CLI command says that the app is not running | [CLI cannot reach the app](#cli-cannot-reach-the-app) |

## No presence in Discord

1. Run `geforcenow-presence status`. If the state is `paused`, run `geforcenow-presence resume`. You can also use the tray entry **Pause Presence**.
2. Run `geforcenow-presence test`. The command connects to Discord and shows a test status for 5 seconds. It then tells you if Discord accepted the status.
3. In Discord, open **Settings**, **Activity Privacy**. Make sure that **Share your detected activity with others** is on.
4. Check if the game is in `ignored_games`. The tray entry **Hide This Game** adds a title to this list. See [Configuration](CONFIGURATION.md#presence-and-detection).
5. Check if a forced game name is active. Use the tray entry **Clear Override**, or run `geforcenow-presence clear`.
6. Check the settings `show_playing_on_gfn` and `custom_gfn_status`. See [Configuration](CONFIGURATION.md#presence-and-detection).

## No Discord socket

`doctor` shows `No live Discord/Vesktop/arRPC IPC socket found` in this case.

1. Start Discord (or Vesktop, Equibop, Legcord) before the app tries to connect. The app tries again after a connection loss. It cannot connect to a client that is not open.
2. For Vesktop and Equibop, turn on **Enable Rich Presence (arRPC)** in the client settings.
3. For Flatpak and Snap clients, the socket is inside the sandbox. The app searches `$XDG_RUNTIME_DIR`, the usual Flatpak and Snap folders, and `/tmp`. Make sure that the sandbox shows its `discord-ipc-*` socket in the host runtime folder. To see the Flatpak permissions, run `flatpak info --show-permissions <app-id>`. Then restart the client.
4. Run `doctor` again. It lists the socket paths that it tested.

## Game not detected

`doctor` shows `GeForce NOW active` and the detected game when detection works. It also shows the `backend` that found the title.

- **Browser or PWA:** `detect_browser_gfn` must be `true`. The window title must have the format `<Game> on GeForce NOW`. The app reads the title of the window, so the window must exist.
- **Missing window tool:** Each desktop needs one command in your `PATH`: `niri`, `hyprctl`, `swaymsg`, `kdotool` (KDE Plasma 6), or `xprop` and `xdotool` (X11 and XWayland). `doctor` lists the tools that it found.
- **Wrong title:** Use the tray entry **Fix Game Title / Artwork...** to save a permanent correction. For a short-term correction, run `geforcenow-presence force "Game Name"`.

## Wrong artwork or button

- The app looks for artwork in this order: Steam, GOG, and then the Discord application list. It keeps the result for 14 days. When you save a correction in the tray, the app removes the old result.
- To remove all cached artwork, stop the app. Then delete `~/.local/state/geforcenow-presence/art_cache.json`.
- The **View on Steam** or **View on GOG** button needs a store page that matches the game, and `show_steam_button` must be `true`. If a client rejects the buttons, the app sends the presence again without them.
- A game from another store can have only a Discord icon. It can also have no icon.

## No tray icon

The tray uses the StatusNotifier (AppIndicator) protocol.

- GNOME does not show tray icons. Install and turn on the extension **AppIndicator and KStatusNotifierItem Support**.
- Niri, Hyprland, and Sway need a bar that supports StatusNotifier, for example Waybar with the `tray` module.
- A package installation needs `libayatana-appindicator`. See [Requirements](../README.md#requirements).

## GNOME extension not loaded

GNOME Shell on Wayland loads a new extension only at the start of a session.

1. Log out and log in again.
2. Run `gnome-extensions list | grep window-title-server`.
3. If the extension is in the list but off, run `gnome-extensions enable window-title-server@geforcenow-presence`.

## Controller buttons do nothing

- `enable_gamepad_chords` must be `true`.
- Run `geforcenow-presence doctor` and check the `Gamepads detected` section. Each detected node shows its bus (`usb`, `bluetooth`, `virtual`) and whether it is `readable` or `UNREADABLE`.
- If a Bluetooth or USB node shows `UNREADABLE`, add your user to the `input` group and log in again, or install a udev `uaccess` rule for the controller.
- Run `geforcenow-presence gamepad-listen` and press buttons on your controller to confirm events arrive and see the exact button name and `code:<N>` value. You can put any printed `code:<N>` value into `gamepad_bindings` in `app_settings.json`.
- Hold the modifier button first (the default is **Guide**). Then press the action button. You can also set `gamepad_bindings.modifier` to `none` for single-button triggers (for example, `share` or a back paddle). See [Gamepad shortcuts](CONFIGURATION.md#gamepad-shortcuts).
- If Steam is running locally with Steam Input enabled, it may grab the controller (`EVIOCGRAB`) or intercept the Guide button. Select a different modifier in **Gamepad Bindings**, or disable Steam Desktop Layout for that controller.

## Quick-Comms or microphone mute fails

- Microphone mute needs `wpctl` (PipeWire) or `pactl` (PulseAudio). If `doctor` shows `Microphone control unavailable`, install one of them.
- Quick-Comms moves focus to the client in `discord_client`. If the value is `auto`, the app selects a client that runs. If more than one client runs, set the value yourself.
- On Niri, Hyprland, Sway, and KDE Wayland, the indicator uses the `wlr-layer-shell` protocol. If the compositor does not support it, the app shows a desktop notification.
- The commands `comms` and `mute` also work when the app does not run. The indicator works best when the app runs.

## Update fails

- Run `geforcenow-presence update --check`. The command shows if a new release exists on your channel.
- The updater checks the signature and the checksum of each download. If this check fails, do not use the download. Install the release again from the [Releases page](https://github.com/joshmckinney/geforcenow-presence/releases/latest). Then do the steps in [Verifying releases](../README.md#verifying-releases).
- If you installed from the DNF or APT repository, use `dnf upgrade` or `apt upgrade`.

## CLI cannot reach the app

The commands `status`, `pause`, `resume`, `toggle`, `force`, and `clear` use the session D-Bus. They fail when the app does not run. They also fail when you run them in another session, for example with `sudo`, or in an SSH shell without a session bus.

```bash
systemctl --user status geforcenow-presence
echo "$DBUS_SESSION_BUS_ADDRESS"
```

The second command must show an address.

## Get more help

Open a [bug report](https://github.com/joshmckinney/geforcenow-presence/issues/new/choose). Add the complete `geforcenow-presence doctor` output, your distribution, your desktop, your Discord client, and the installation method. To report a security problem, use [private vulnerability reporting](../SECURITY.md). Do not open a public issue.
