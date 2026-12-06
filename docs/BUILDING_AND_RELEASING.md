# Building and Releasing

## Building from Source

### Prerequisites
- Go 1.25+
- GTK3 and Ayatana AppIndicator development headers (required by the system tray):
  - **Debian / Ubuntu:** `sudo apt install libgtk-3-dev libayatana-appindicator3-dev`
  - **Fedora / RHEL:** `sudo dnf install gtk3-devel libayatana-appindicator-gtk3-devel`

### Compile & Test

```bash
go vet ./...
go test -v -race ./...
make build
```

---

## Packaging & Release Artifacts

### Tarball Only (`make release`)

Builds the binary and creates `release/geforcenow-presence-linux-amd64-<VERSION>.tar.gz` (containing the binary, default config, translations, GNOME extension, and Makefile) along with `SHA256SUMS`.

### Full Distribution (`make dist`)

Builds the tarball, `.deb`, and `.rpm` packages (using `nfpm`) in `release/` and writes a combined `SHA256SUMS`:

```bash
make dist
```

For older glibc compatibility, `make docker-release` runs `make dist` inside the Debian Bullseye build container (`Dockerfile.build`).

---

## Versioning

The `Makefile` derives `VERSION` from `git describe --tags --always --dirty` and injects it into `main.version` via `-ldflags`:

- **Tagged commit:** `v0.2.2-beta`
- **Commits after tag:** `v0.2.2-beta-2-g1f0a536`
- **Uncommitted changes:** appends `-dirty`

The embedded version is logged on startup and shown in the system tray menu.

---

## CI/CD Workflows

GitHub Actions workflows under `.github/workflows/`:
- **`ci.yml`, `lint.yml`, `test.yml`, `build.yml`**: Run `go vet`, `golangci-lint`, `go test`, and `make build` on pushes to `main` and pull requests.
- **`release.yml`**: Triggered on `v*` tags; runs `make dist` and publishes the `.tar.gz`, `.deb`, `.rpm`, and `SHA256SUMS` assets to a GitHub Release.

---

## Local vs. System Installation

| | Local User Install (`make install`) | System Package (`.deb` / `.rpm`) |
|:---|:---|:---|
| **Scope** | Current user only | All users |
| **Paths** | `~/.local/bin`, `~/.local/share`, `~/.config` | `/usr/bin`, `/usr/share`, `/etc` |
| **Permissions** | No `sudo` required | Requires `sudo` |
| **Removal** | `make uninstall` | `apt remove` / `dnf remove` |
