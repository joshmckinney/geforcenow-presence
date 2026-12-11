# Contributing

## Project Layout

```text
geforcenow-presence/
├── main.go                           # Entry point, CLI flags, logging, signal handling
├── Makefile                          # Build, install, uninstall, and packaging targets
├── go.mod                            # Go module (systray, godbus/dbus)
├── nfpm.yaml                         # DEB/RPM package definitions
├── internal/
│   ├── config/                       # Persistent app settings (app_settings.json)
│   ├── dbussvc/                      # D-Bus service for external game overrides
│   ├── detector/                     # Window title detection (GNOME, Niri, Hyprland, X11)
│   ├── discord/                      # Discord IPC client, socket discovery, apps cache
│   ├── gog/                          # GOG cover art fallback lookup
│   ├── i18n/                         # Locale detection and translation loader
│   ├── launcher/                     # GFN/Discord/Vesktop process detection, launcher, dummy proc
│   ├── metadata/                     # Cover art pipeline (Steam -> GOG)
│   ├── presence/                     # Presence monitoring loop and state management
│   ├── steam/                        # Steam Store search lookup
│   ├── titlematch/                   # Strict game title matcher (Roman numeral & sequel aware)
│   ├── ui/                           # GTK system tray and dynamic status icons
│   └── updater/                      # GitHub Releases update checker
├── gnome-extension/                  # GNOME Shell extension source (reference copy)
├── config/                           # Default config templates
└── lang/                             # Translation JSON files (17 locales)
```

## Development Checks

Before opening a pull request, run:

```bash
gofmt -s -w .
go vet ./...
go test -v -race ./...
make build
```

If you add or modify user-facing strings, update all locale files in `lang/*.json`.

## Adding a Wayland Compositor

1. Add a `getGFNTitle<Compositor>()` method in `internal/detector/detector.go` that queries the compositor's IPC/D-Bus for window titles.
2. Wire it into the fallback chain in `getGFNWindowTitle()`.
3. Add unit tests for the JSON/output parser in `internal/detector/detector_test.go`.

## Adding Browser Support

Browser and PWA detection is built in for Chrome, Chromium, Brave, Edge, Firefox, LibreWolf, Zen, Vivaldi, Opera, Thorium, Floorp, and Waterfox. To add another browser:
1. Add its `app_id` / `WM_CLASS` hint to `browserAppIDHints` and its window title suffix to `browserTitleSuffixes` in `internal/detector/detector.go`.
2. Add test cases to `TestExtractBrowserGFNTitle` in `internal/detector/detector_test.go`.

## Manual Game Overrides

If a game title does not match Steam/GOG artwork or Discord's app registry, right-click the system tray icon and select **Force Game Name...** to override the title sent to Discord.
