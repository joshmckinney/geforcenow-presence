# GeForce NOW Rich Presence — Agent & Contributor Instructions

Go desktop daemon, CLI, GTK system tray, and GNOME Shell extension that
detects GeForce NOW sessions on Linux (Wayland/X11) and updates Discord /
Vesktop / arRPC Rich Presence.

## Build, Format, Lint & Test Commands

Run all checks locally before committing:

```bash
gofmt -s -w .
go vet ./...
go test -v -race ./...
make build
```

When available locally, also run:

```bash
golangci-lint run --timeout=5m
govulncheck ./...
shellcheck -x scripts/build-pkg-repos.sh build/package/postinstall.sh build/package/preremove.sh
```

Build dependencies on Linux:

- Go 1.25+
- Debian/Ubuntu: `libgtk-3-dev libayatana-appindicator3-dev`
- Fedora/RHEL: `gtk3-devel libayatana-appindicator-gtk3-devel`

## Repository Layout

- `main.go`, `cli.go` — Daemon entry point, embedded locales, single-instance lock, CLI subcommands (`status`, `comms`, `mute`, `pause`, `resume`, `toggle`, `force`, `clear`, `test`, `update`, `doctor`, `gamepad-listen`).
- `internal/comms/` — Quick-Comms compositor switcher (including Niri centered floating overlay), pure-Go Wayland `wlr-layer-shell` fullscreen OSD pill, and PipeWire/PulseAudio mic mute.
- `internal/config/` — Persistent user settings (`app_settings.json`).
- `internal/dbussvc/` — Session D-Bus service (`com.github.joshmckinney.GFNPresence`) and CLI client helpers.
- `internal/detector/` — Process/window detection, event-driven compositor watchers, embedded GNOME Shell extension copy.
- `internal/discord/` — Discord IPC client, socket discovery, detectable apps cache.
- `internal/gamemode/` — Automatic Gaming Mode (idle inhibit, MPRIS auto-pause/resume, power-profiles-daemon hold, lifecycle hooks).
- `internal/gamepad/` — Pure-Go Linux `evdev` controller chord listener with customizable bindings.
- `internal/i18n/` — POSIX/BCP-47 locale detection, embedded fallback loader, 17-locale parity tests.
- `internal/launcher/` — GFN/Discord launcher and optional 30-day Game History dummy process manager.
- `internal/metadata/`, `internal/steam/`, `internal/gog/`, `internal/titlematch/` — Cover art pipeline and sequel-aware title matching.
- `internal/presence/` — Main presence loop, pause/stealth, game overrides.
- `internal/ui/` — GTK system tray, dynamic status icons, desktop notifications.
- `internal/updater/` — GitHub Releases checker and GPG + SHA-256 verified in-app/CLI updater.
- `gnome-extension/` — GNOME Shell extension source (`window-title-server@geforcenow-presence`).
- `lang/` — 17 embedded JSON locale files.
- `build/package/`, `nfpm.yaml`, `scripts/build-pkg-repos.sh` — Packaging and signed RPM/APT repo generator.

## Important Invariants

1. **17-locale parity (`lang/*.json`)**: Any change to user-facing keys in `lang/en.json` must be reflected in **every** file in `lang/*.json` while preserving `fmt` placeholders (`%s`, `%d`). Verified automatically by `TestLocaleFilesParity` in `internal/i18n/`.
2. **GNOME extension parity**: Keep `gnome-extension/extension.js` and `gnome-extension/metadata.json` byte-for-byte identical to `internal/detector/extension.js` and `internal/detector/metadata.json`. Verified automatically by `TestExtensionFilesInSync` in `internal/detector/`.
3. **Release signing key parity**: Keep `RPM-GPG-KEY-geforcenow-presence` (repo root) byte-for-byte identical to `internal/updater/release-signing-key.asc` (embedded in the updater for `SHA256SUMS.asc` verification). Verified automatically by `TestEmbeddedPublicKeyMatchesRepoRoot` in `internal/updater/`.
4. **Documentation sync**: Keep `README.md`, `docs/CONFIGURATION.md` (verified by `TestConfigKeysDocumented`), `docs/TROUBLESHOOTING.md`, `docs/CONTRIBUTING.md`, `docs/ARCHITECTURE.md`, and `docs/BUILDING_AND_RELEASING.md` updated whenever CLI flags, config keys, packaging, or security verification flows change.
5. **Security & CI**:
   - Follow `SECURITY.md` for vulnerability reporting and threat model boundaries.
   - Pin third-party GitHub Actions to full commit SHAs with version comments, keep least-privilege `permissions:` per workflow/job, and keep `main` changes going through pull requests.
   - Never commit private signing keys (`GPG_PRIVATE_KEY` lives exclusively in the tag-restricted `release` GitHub Environment).
