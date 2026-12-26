# Configuration reference

This document lists all settings of GeForce NOW Rich Presence. It also shows the default values and the tray menu entry for each setting.

## Settings file

The app keeps all settings in one JSON file:

```text
~/.config/geforcenow-presence/app_settings.json
```

- The tray menu writes to the same file. You can change most settings from the tray.
- If the user file does not exist, the app reads `/etc/geforcenow-presence/app_settings.json`. If that file does not exist, the app uses the default values. The app then saves the result to the user file.
- The app ignores unknown keys.
- If the file contains invalid JSON, the app writes an error to the log and uses the default values.
- To see the active values of the main settings, run `geforcenow-presence doctor`.

The file [`config/app_settings.json`](../config/app_settings.json) contains the default values.

## Presence and detection

| Key                   | Type             | Default | Description                                                                                                                                                                                                                                            |
| :-------------------- | :--------------- | :------ | :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `show_playing_on_gfn` | boolean          | `true`  | Shows the "Playing on GeForce NOW" status line.                                                                                                                                                                                                        |
| `custom_gfn_status`   | string           | empty   | Replaces the translated status line with a fixed text.                                                                                                                                                                                                 |
| `show_steam_button`   | boolean          | `true`  | Shows the **View on Steam** or **View on GOG** button when the app finds a store page. This key controls both stores.                                                                                                                                  |
| `detect_browser_gfn`  | boolean          | `true`  | Detects GeForce NOW in a browser or an installed PWA. Set to `false` to detect only the native app.                                                                                                                                                    |
| `polling_interval`    | integer, seconds | `10`    | Sets the fallback check interval. Niri, Hyprland, Sway, and GNOME send window events, so the interval is only a backup. The value must be greater than 0. The `--interval` flag has priority.                                                          |
| `enable_game_history` | boolean          | `false` | Starts a dummy process with the name of the game executable. The official Discord client then records the game in its 30-day history. Vesktop does not use this setting. See [Game History](ARCHITECTURE.md#6-optional-game-history-process-spoofing). |
| `custom_client_id`    | string           | empty   | Sets your own Discord application ID. The app then does not look up the ID from the Discord application list.                                                                                                                                          |
| `ignored_games`       | array of strings | empty   | Lists the games that never create a presence. The tray entry **Hide This Game** adds a title to this list.                                                                                                                                             |
| `game_overrides`      | object           | empty   | Maps a detected title to a corrected title. The app applies the map before it looks up artwork and the client ID. The tray entry **Fix Game Title / Artwork...** writes to this map.                                                                   |

Example:

```json
{
  "game_overrides": { "Some Game: Definitive Edition": "Some Game" },
  "ignored_games": ["Launcher"]
}
```

## Startup and clients

| Key                       | Type             | Default  | Description                                                                                                                                                                                                                          |
| :------------------------ | :--------------- | :------- | :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `startup_delay`           | integer, seconds | `5`      | Sets the wait time before the app starts. The wait gives the desktop session and Discord time to start. The value `0` turns the delay off. The `--delay` flag has priority.                                                          |
| `start_gfn_on_launch`     | boolean          | `false`  | Starts GeForce NOW when the app starts.                                                                                                                                                                                              |
| `gfn_client`              | string           | `auto`   | Selects the GeForce NOW target to start. Values: `auto`, `flatpak`, `browser`, `pwa`, `geforcenow-electron`.                                                                                                                         |
| `gfn_launch_command`      | string           | empty    | Replaces the start action of `gfn_client` with your own command.                                                                                                                                                                     |
| `start_discord_on_launch` | boolean          | `false`  | Starts Discord when the app starts.                                                                                                                                                                                                  |
| `discord_client`          | string           | `auto`   | Selects the Discord client. Values: `auto`, `discord`, `vesktop`, `equibop`, `legcord`. Quick-Comms also uses this value to select the window.                                                                                       |
| `discord_launch_command`  | string           | empty    | Replaces the start action of `discord_client` with your own command.                                                                                                                                                                 |
| `language`                | string           | empty    | Sets the interface language, for example `de`, `pt-BR`, or `zh-TW`. If the value is empty, the app reads `GEFORCE_LANG`, `LC_ALL`, `LC_MESSAGES`, and `LANG`, in this order. The folder `lang/` contains the 17 available languages. |
| `update_channel`          | string           | `stable` | Selects the update channel. Values: `stable`, `beta`. The beta channel includes pre-releases, for example `-rc.1`. The commands `update --beta` and `update --stable` also set this key.                                             |

## Gaming Mode

Gaming Mode starts when a GeForce NOW game starts. It stops when the game ends.

| Key                         | Type    | Default | Description                                                                                                                                                                            |
| :-------------------------- | :------ | :------ | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `inhibit_idle_on_game`      | boolean | `true`  | Prevents the screen lock and the idle screen blank.                                                                                                                                    |
| `auto_pause_media`          | boolean | `false` | Pauses media players that play at the moment (MPRIS).                                                                                                                                  |
| `auto_resume_media`         | boolean | `true`  | Resumes only the players that the app paused. This key has an effect only if `auto_pause_media` is `true`.                                                                             |
| `performance_power_profile` | boolean | `false` | Holds the `performance` profile in `power-profiles-daemon`. The app restores the previous profile when the game ends.                                                                  |
| `disable_wifi_power_save`   | boolean | `false` | Disables Wi-Fi power saving on active wireless interfaces via `iw` (no disconnect) and restores it when the game ends. Requires `CAP_NET_ADMIN` or a `NOPASSWD` sudoers rule for `iw`. |
| `on_game_start_command`     | string  | empty   | Runs a command when a game starts.                                                                                                                                                     |
| `on_game_stop_command`      | string  | empty   | Runs a command when a game ends.                                                                                                                                                       |

### Wi-Fi power-save permission (optional)

`disable_wifi_power_save` is opt-in and the package does not install any privileged files. To allow passwordless toggling without wildcards, replace `<iface>` with your wireless interface (for example `wlp2s0`) and add `/etc/sudoers.d/gfn-wifi-powersave` (`chmod 0440`):

```text
%wheel ALL=(root) NOPASSWD: /usr/bin/iw dev <iface> set power_save off, /usr/bin/iw dev <iface> set power_save on
```

### Hook commands

The app splits a hook command into arguments. The app honors quotation marks. The app starts the program directly and does not use a shell. Pipes, redirects, and `&&` do not work. To use them, put the commands in a script and start the script.

Each hook runs in the background. The app stops a hook after 15 seconds. The app sets these environment variables:

| Variable    | Value                            |
| :---------- | :------------------------------- |
| `GFN_GAME`  | The cleaned game title.          |
| `GFN_EVENT` | The event that started the hook. |

## Gamepad shortcuts

| Key                             | Type    | Default  | Description                                                                                                     |
| :------------------------------ | :------ | :------- | :-------------------------------------------------------------------------------------------------------------- |
| `enable_gamepad_chords`         | boolean | `true`   | Listens for controller button combinations on `/dev/input/event*`.                                              |
| `gamepad_bindings.modifier`     | string  | `guide`  | Sets the button that you hold first.                                                                            |
| `gamepad_bindings.quick_comms`  | string  | `lb`     | Sets the button that starts Quick-Comms with the modifier.                                                      |
| `gamepad_bindings.mic_mute`     | string  | `rb`     | Sets the button that mutes the microphone with the modifier.                                                    |
| `gamepad_bindings.toggle_pause` | string  | `select` | Sets the button that pauses or resumes the presence with the modifier. This is the **Back** or **View** button. |

Valid button names: `guide`, `lb`, `rb`, `lt`, `rt`, `select`, `start`, `share`, `a`, `b`, `x`, `y`, `l3`, `r3`, `dpad_up`, `dpad_down`, `dpad_left`, `dpad_right`, `paddle1`–`paddle4`, or any raw Linux evdev code (`code:<decimal>` or `0x<hex>`, for example `code:172` or `0xac`). Use `none` to turn off one action, or set `gamepad_bindings.modifier` to `none` for single-button triggers (useful for a dedicated Share button or back paddle).

The `guide` and `select` names automatically match both wired (`BTN_MODE`, `BTN_SELECT`) and Bluetooth HID (`KEY_HOMEPAGE`, `KEY_BACK`) event codes, including split Bluetooth Consumer Control nodes.

Your user account must have read access to the controller device. Normally, this means that your user is in the `input` group, or that a udev rule gives access. Run `geforcenow-presence doctor` to check detected controllers and read permissions, or `geforcenow-presence gamepad-listen` to print live button names and raw evdev codes.

## Appearance

| Key             | Type   | Default   | Description                                                      |
| :-------------- | :----- | :-------- | :--------------------------------------------------------------- |
| `status_colors` | object | see below | Sets the tray icon color for each state, as a hexadecimal color. |

Default colors: `playing` is `#2ecc71`, `waiting` is `#f1c40f`, `error` is `#e74c3c`, and `disconnected` is `#e74c3c`. The tray menu changes `playing`, `waiting`, and `error`.

## Daemon flags

| Flag                   | Default                                | Overrides          |
| :--------------------- | :------------------------------------- | :----------------- |
| `--delay <seconds>`    | `0` (the app uses `startup_delay`)     | `startup_delay`    |
| `--interval <seconds>` | `10` (the app uses `polling_interval`) | `polling_interval` |

For the CLI commands, see [CLI and Waybar](../README.md#cli-and-waybar).

## Files and folders

| Purpose                   | Path                                                         |
| :------------------------ | :----------------------------------------------------------- |
| Settings                  | `~/.config/geforcenow-presence/app_settings.json`            |
| Log                       | `~/.local/state/geforcenow-presence/geforce_presence.log`    |
| Artwork cache (14 days)   | `~/.local/state/geforcenow-presence/art_cache.json`          |
| Discord application cache | `~/.local/state/geforcenow-presence/discord_apps_cache.json` |

The app uses `XDG_CONFIG_HOME` and `XDG_STATE_HOME` if they are set.

## Tray menu map

| Tray entry                                             | Setting                                                                                                     |
| :----------------------------------------------------- | :---------------------------------------------------------------------------------------------------------- |
| Pause Presence                                         | None. The app does not save this state.                                                                     |
| Gamepad Shortcuts, Gamepad Bindings                    | `enable_gamepad_chords`, `gamepad_bindings.*`                                                               |
| Force Game Name...                                     | None. The app does not save this state. The `force` command does the same.                                  |
| Fix Game Title / Artwork...                            | `game_overrides`                                                                                            |
| Hide This Game                                         | `ignored_games`                                                                                             |
| Configuration, Presence and Detection                  | `show_playing_on_gfn`, `show_steam_button`, `detect_browser_gfn`, `enable_game_history`, `polling_interval` |
| Configuration, Gaming Mode                             | `inhibit_idle_on_game`, `auto_pause_media`, `performance_power_profile`, `disable_wifi_power_save`          |
| Configuration, Startup and Launch                      | `start_gfn_on_launch`, `start_discord_on_launch`, `startup_delay`                                           |
| Configuration, Startup and Launch, Auto-start on Login | None. This entry turns the systemd user service (or an XDG autostart entry) on or off.                      |
| Configuration, Discord Client and GeForce NOW Client   | `discord_client`, `gfn_client`                                                                              |
| Configuration, Custom Status Colors and Language       | `status_colors`, `language`                                                                                 |
| Updates, Include Pre-release Updates (Beta)            | `update_channel`                                                                                            |

These settings have no tray entry. Edit the JSON file to change them: `custom_gfn_status`, `custom_client_id`, `discord_launch_command`, `gfn_launch_command`, `on_game_start_command`, `on_game_stop_command`, `auto_resume_media`.
