# Frequently asked questions

## Does this app work with Vesktop?

Yes. Turn on **Enable Rich Presence (arRPC)** in the Vesktop settings. The same setting is necessary for Equibop. The optional 30-day game history does not work with Vesktop. It works only with the official Discord client.

## Does the app need an API key or a Discord account login?

No. The app does not ask for your Discord password or a token. It sends the presence through the local Discord IPC socket on your computer. The artwork lookups use public Steam, GOG, and Discord endpoints that do not need a key.

## What data does the app send to the internet?

The app sends the game title to the Steam Store search and to the GOG search to find artwork. It downloads the public Discord list of detectable applications. The updater contacts GitHub Releases. The app does not send other data. Discord receives the presence through the Discord client, as for any other game.

## Why does the presence not show on my profile?

See [No presence in Discord](TROUBLESHOOTING.md#no-presence-in-discord).

## Why does the artwork not match my game?

The app compares the window title with Steam, GOG, and Discord. A title that differs from the store name can cause a wrong match. Use the tray entry **Fix Game Title / Artwork...** to correct the title. See [Wrong artwork or button](TROUBLESHOOTING.md#wrong-artwork-or-button).

## Why do I have to log out on GNOME?

On Wayland, GNOME Shell loads a new extension only at the start of a session. The app needs its extension to read the window title of GeForce NOW. Log out and log in one time after the first installation.

## Can I hide a game?

Yes. Use the tray entry **Hide This Game**. The app adds the title to `ignored_games`. See [Configuration](CONFIGURATION.md#presence-and-detection).

## Can I use my own Discord application?

Yes. Set `custom_client_id` to your application ID. See [Configuration](CONFIGURATION.md#presence-and-detection).

## Can I run a command when a game starts or ends?

Yes. Set `on_game_start_command` and `on_game_stop_command`. The app does not use a shell. See [Hook commands](CONFIGURATION.md#hook-commands).

## Does the app work on X11?

Yes. On X11 and XWayland, the app uses `xprop` and `xdotool` and checks the window title at each polling interval.

## How do I get beta releases?

Run `geforcenow-presence update --beta`, or use the tray entry **Include Pre-release Updates (Beta)**. Run `geforcenow-presence update --stable` to go back to the stable channel.

## How do I know that a download is genuine?

The project signs each release. See [Verifying releases](../README.md#verifying-releases).

## Is this project official?

No. NVIDIA, GeForce NOW, Discord, Valve, and GOG do not support or endorse this project.
