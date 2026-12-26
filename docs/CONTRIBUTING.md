# Contributing

Thank you for your interest in GeForce NOW Rich Presence. We welcome bug reports, translations, compositor support, and pull requests. Follow the [Code of Conduct](../CODE_OF_CONDUCT.md) in all project spaces.

## Report a bug

1. Run `geforcenow-presence doctor`.
2. Open an issue with the **Bug Report** template.
3. Add the complete output of `doctor`.

To report a security problem, use [private vulnerability reporting](../SECURITY.md). Do not open a public issue.

## Project layout

```text
geforcenow-presence/
├── main.go                    # Entry point, daemon loop, embedded locales, signals, lock
├── cli.go                     # CLI commands
├── Makefile                   # Build, install, uninstall, and packaging targets
├── go.mod                     # Go module
├── nfpm.yaml                  # DEB and RPM package definition
├── build/package/             # Systemd service, desktop entry, .repo template, package scripts
├── scripts/build-pkg-repos.sh # Signed RPM and APT repository generator
├── config/                    # Default settings template
├── gnome-extension/           # GNOME Shell extension source (keep in sync with internal/detector/)
├── lang/                      # Translation files (17 locales)
├── docs/                      # Documentation
└── internal/
    ├── comms/                 # Quick-Comms, Wayland indicator, microphone mute
    ├── config/                # Settings (app_settings.json)
    ├── dbussvc/               # Session D-Bus service and client functions
    ├── detector/              # Process and window detection, compositor watchers
    ├── discord/               # IPC client, socket detection, application cache
    ├── gamemode/              # Idle inhibit, MPRIS pause, power profile, Wi-Fi power save, hooks
    ├── gamepad/               # evdev controller shortcuts
    ├── gog/                   # GOG artwork and store URL lookup
    ├── i18n/                  # Language detection and translation loader
    ├── launcher/              # GeForce NOW and Discord launchers, dummy process
    ├── metadata/              # Artwork pipeline
    ├── presence/              # Main presence loop
    ├── steam/                 # Steam Store lookup
    ├── titlematch/            # Game title matcher
    ├── ui/                    # GTK tray, icons, notifications
    └── updater/               # Verified updater
```

For a description of each component, see [ARCHITECTURE.md](ARCHITECTURE.md).

## Set up and check your changes

Install Go 1.25 or later. Install the GTK3 and Ayatana AppIndicator development headers. See [Building](BUILDING_AND_RELEASING.md#prerequisites).

Run these commands before you open a pull request:

```bash
gofmt -s -w .
go vet ./...
go test -v -race ./...
make build
```

If the tools are installed, also run:

```bash
golangci-lint run --timeout=5m
govulncheck ./...
shellcheck -x scripts/build-pkg-repos.sh build/package/postinstall.sh build/package/preremove.sh
```

CI runs the same checks. It also runs CodeQL for Go, GitHub Actions, and JavaScript.

## Pull request workflow

1. Create a branch from `main`. Direct pushes to `main` are not possible.
2. Make your change. Keep each pull request to one topic.
3. Run the checks above.
4. Open a pull request. Fill in the pull request template.
5. Wait for all required checks to pass. The required checks are `All Checks`, `lint`, `test`, `build`, `Go Vulnerability Check`, `ShellCheck`, and `CodeQL (Go)`.

The release notes use the pull request labels. Use `feat` or `enhancement` for features, `fix` or `bug` for bug fixes, `docs` or `documentation` for documentation, and `build`, `ci`, `chore`, or `dependencies` for maintenance.

## Rules that tests enforce

| Rule                                                                                                                    | Test                                   |
| :---------------------------------------------------------------------------------------------------------------------- | :------------------------------------- |
| Each key in `lang/en.json` exists in all files in `lang/*.json`, with the same `%s` and `%d` placeholders.              | `TestLocaleFilesParity`                |
| `gnome-extension/extension.js` and `gnome-extension/metadata.json` are identical to the copies in `internal/detector/`. | `TestExtensionFilesInSync`             |
| `RPM-GPG-KEY-geforcenow-presence` is identical to `internal/updater/release-signing-key.asc`.                           | `TestEmbeddedPublicKeyMatchesRepoRoot` |
| Each key in `AppSettings` is in [CONFIGURATION.md](CONFIGURATION.md).                                                   | `TestConfigKeysDocumented`             |

## Change GitHub Actions workflows

- Pin each third-party action to a full commit SHA. Add the version as a comment. The repository setting rejects actions that are not pinned.
- Give each workflow and job the smallest `permissions:` that it needs.
- Never commit a private signing key. The release environment keeps `GPG_PRIVATE_KEY`.

## Add or update a translation

All translation files are in `lang/*.json`. The build embeds them in the binary.

1. If you add or change a user-facing key in `lang/en.json`, change **all** files in `lang/*.json`.
2. To add a language `<code>`:
   1. Copy `lang/en.json` to `lang/<code>.json`.
   2. Set `"_language_name"` to the name of the language in that language.
   3. Translate all values. Keep the `%s` and `%d` placeholders.
   4. Add `<code>` to `knownLocales` in `internal/i18n/i18n.go`.
   5. Run `go test -v ./internal/i18n/...`.

## Add a Wayland compositor

1. In `internal/detector/detector.go`, add a method `getWindows<Compositor>() ([]windowInfo, bool)`. It must query the compositor and return the `AppID` and `Title` of each window.
2. Add the method to the fallback chain in `detectGFNWindow()`. The function `selectGFNWindow()` handles window priority and browser or PWA matching.
3. Optional: Add an event watcher in `internal/detector/watch.go`. Connect it in `Detector.Watch()`.
4. Add unit tests for the parser in `internal/detector/detector_test.go`.

## Add browser support

The app detects Chrome, Chromium, Brave, Edge, Firefox, LibreWolf, Zen, Vivaldi, Opera, Thorium, Floorp, and Waterfox. To add a browser:

1. In `internal/detector/detector.go`, add its `app_id` or `WM_CLASS` to `browserAppIDHints`. Add its window title ending to `browserTitleSuffixes`.
2. Add test cases to `TestExtractBrowserGFNTitle` in `internal/detector/detector_test.go`.

## Correct a game title

- Temporary correction: Use the tray entry **Force Game Name...**, or run `geforcenow-presence force "<Game>"`.
- Permanent correction: Use the tray entry **Fix Game Title / Artwork...** while you play. You can also add `"game_overrides": { "Detected Title": "Clean Name" }` to `~/.config/geforcenow-presence/app_settings.json`.

## Documentation rules

- Update `README.md` and the files in `docs/` when you change a CLI flag, a setting, packaging, or a security check.
- Write short sentences. Use the active voice. Write one instruction in each sentence.
- Do not use emojis in documentation, log messages, or translations.
- Use one name for one thing. Do not repeat a fact in more than one place. Link to the main source.
