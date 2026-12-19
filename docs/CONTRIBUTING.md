# Contributing

Thanks for your interest in contributing to **GeForce NOW Rich Presence**! Bug reports, translations, compositor integrations, and pull requests are all welcome.

## Project Layout

```text
geforcenow-presence/
├── main.go                           # Entry point, daemon loop, embedded locales, signal/lock handling
├── cli.go                            # CLI subcommands (status, comms, mute, pause/resume/toggle, force/clear, test, update, doctor)
├── Makefile                          # Build, install, uninstall, and packaging targets
├── go.mod                            # Go module (systray, godbus/dbus, ProtonMail/go-crypto)
├── nfpm.yaml                         # DEB/RPM package definitions
├── build/package/                    # Systemd service, desktop entry, .repo template, package scripts
├── scripts/build-pkg-repos.sh        # Signed RPM (createrepo_c) and APT (InRelease) repository generator
├── internal/
│   ├── comms/                        # Quick-Comms compositor switcher, Wayland OSD, PipeWire/PulseAudio mic mute
│   ├── config/                       # Persistent app settings (app_settings.json)
│   ├── dbussvc/                      # Session D-Bus control service, client helpers, and StatusChanged signal
│   ├── detector/                     # Native + Browser/PWA detection & event-driven watchers (GNOME, Niri, Hyprland, Sway, KDE KWin, X11)
│   ├── discord/                      # Discord IPC client, dynamic socket discovery, apps cache (v2 with icons)
│   ├── gamemode/                     # Gaming Mode automation (idle inhibit, MPRIS auto-pause, power profiles, hooks)
│   ├── gamepad/                      # Pure-Go Linux evdev controller chord listener with custom bindings
│   ├── gog/                          # GOG cover art & store URL fallback lookup
│   ├── i18n/                         # POSIX/BCP-47 locale detection, embedded fallback loader, parity tests
│   ├── launcher/                     # Configurable GFN/Discord launcher, /proc detection, UID-scoped dummy proc
│   ├── metadata/                     # Art pipeline (14-day disk cache -> Steam -> GOG -> Discord native icons)
│   ├── presence/                     # Presence monitoring loop, pause/stealth, game overrides, RPC button fallback
│   ├── steam/                        # Steam Store search & URL lookup
│   ├── titlematch/                   # Strict game title matcher (Roman numeral & sequel aware)
│   ├── ui/                           # GTK system tray, dynamic status icons, native D-Bus notifications
│   └── updater/                      # GitHub Releases checker & PGP + SHA-256 verified in-app/CLI updater
├── gnome-extension/                  # GNOME Shell extension source (keep in sync with internal/detector/)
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

CI runs `gofmt -s`, `go vet`, pinned `golangci-lint`, `go test -race`, `make build`, `govulncheck`, `shellcheck`, and CodeQL on every pull request. For security issues, please use private vulnerability reporting as described in [SECURITY.md](../SECURITY.md).

## Adding or Updating Translations

All locale files live in `lang/*.json` and are embedded into the binary at build time.
1. If you add or modify any user-facing key in `lang/en.json`, update **every** file in `lang/*.json`.
2. To add a new language `<code>.json`:
   - Copy `lang/en.json` to `lang/<code>.json`, set `"_language_name"` to the language's native display name, and translate all values while preserving `%s` / `%d` placeholders.
   - Add `<code>` to `knownLocales` in `internal/i18n/i18n.go`.
   - Run `go test -v ./internal/i18n/...` — `TestLocaleFilesParity` automatically verifies valid JSON, 100% key parity, matching `fmt` placeholders, and `knownLocales` sync.

## Adding a Wayland Compositor

1. Add a `getWindows<Compositor>() ([]windowInfo, bool)` method in `internal/detector/detector.go` that queries the compositor's IPC/D-Bus and returns window `{AppID, Title}` entries.
2. Wire it into the fallback chain in `detectGFNWindow()` (window prioritization and Browser/PWA matching are handled automatically by `selectGFNWindow()`).
3. *(Optional)* Add an event-driven watcher in `internal/detector/watch.go` and hook it into `Detector.Watch()`.
4. Add unit tests for the JSON/output parser in `internal/detector/detector_test.go`.

## Adding Browser Support

Browser and PWA detection is built in for Chrome, Chromium, Brave, Edge, Firefox, LibreWolf, Zen, Vivaldi, Opera, Thorium, Floorp, and Waterfox. To add another browser:
1. Add its `app_id` / `WM_CLASS` hint to `browserAppIDHints` and its window title suffix to `browserTitleSuffixes` in `internal/detector/detector.go`.
2. Add test cases to `TestExtractBrowserGFNTitle` in `internal/detector/detector_test.go`.

## Game Overrides & Filing Bug Reports

- **Temporary override**: Right-click the tray icon → **Force Game Name...** (or run `geforcenow-presence force "<Game>"`).
- **Permanent override**: Right-click the tray icon → **Fix Game Title / Artwork...** while playing, or add `"game_overrides": { "Detected Title": "Clean Name" }` to `~/.config/geforcenow-presence/app_settings.json`.
- **Reporting bugs**: Please use the GitHub Bug Report template and paste the output of `geforcenow-presence doctor`.
