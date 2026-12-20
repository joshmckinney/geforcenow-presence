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

`make build` compiles with PIE (`-buildmode=pie`), stripped build paths (`-trimpath`), Full RELRO (`-Wl,-z,relro,-z,now`), and hardened cgo flags (`-O2 -D_FORTIFY_SOURCE=2 -fstack-protector-strong`).

---

## Packaging & Release Artifacts

### Tarball Only (`make release`)

Builds the binary and creates `release/geforcenow-presence-linux-amd64-<VERSION>.tar.gz` (containing the binary, default config, translations, GNOME extension, and Makefile) along with `SHA256SUMS`.

### Full Distribution (`make dist`)

Builds the tarball, `.deb`, and `.rpm` packages (using `nfpm` v2.49.0, checksum-verified on download) in `release/` and writes a combined `SHA256SUMS`:

```bash
make dist
```

Local `make dist` builds produce unsigned packages by default when `NFPM_SIGNING_KEY_FILE` is unset. To sign locally, set `NFPM_SIGNING_KEY_FILE`, `NFPM_PASSPHRASE`, and optionally `NFPM_SIGNING_KEY_ID` in your environment.

For older glibc compatibility, `make docker-release` runs `make dist` inside the Debian Bookworm build container (`Dockerfile.build`).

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
- **`ci.yml`, `lint.yml`, `test.yml`, `build.yml`, `security.yml`**: Run `gofmt -s`, `go vet`, pinned `golangci-lint`, `go test -race`, `make build`, `govulncheck`, `shellcheck`, and CodeQL analysis (`go`, `actions`, `javascript-typescript`) on pushes to `main` and pull requests (with least-privilege `permissions:` and SHA-pinned GitHub Actions).
- **`release.yml`**: Triggered on `v*` tags in the protected `release` GitHub Environment; runs `make dist` with GPG signing, signs `SHA256SUMS` (`SHA256SUMS.asc`), verifies checksums and strict Fedora RPM signatures (`%_pkgverify_level all`), attaches SLSA build provenance attestations (`actions/attest`), publishes `.tar.gz`, `.deb`, `.rpm`, `SHA256SUMS`, `SHA256SUMS.asc`, and `RPM-GPG-KEY-geforcenow-presence` to a GitHub Release, and (for stable tags without `-`) publishes signed RPM (`createrepo_c`) and APT (`InRelease`) repositories to **GitHub Pages** (`scripts/build-pkg-repos.sh`). Pre-release tags containing `-` (e.g. `v1.3.0-rc.1`) skip GitHub Pages repo publishing and are delivered only to users opted into the Beta update channel (`"update_channel": "beta"` or `geforcenow-presence update --beta`).
  - *One-time GitHub setup for automatic RPM/APT repo publishing:* In GitHub → **Settings → Pages**, set **Source** to **GitHub Actions**.

---

## Release Signing & Key Management

Starting with **Fedora 45** (RPM 6.1 + `rpm-sequoia`), RPM enforces `%_pkgverify_level all` by default and rejects unsigned packages or weak/SHA-1 signatures. Official releases are signed with a dedicated **RSA-4096 (SHA-256)** OpenPGP key, which satisfies Fedora's `DEFAULT`, `FUTURE`, and `FIPS` crypto-policies and works cleanly with `nfpm`'s native Go OpenPGP signer.

- **Public Key (in repo & releases):** `RPM-GPG-KEY-geforcenow-presence`
- **Fingerprint:** `482A F888 7FA3 F114 D9FE 0AC6 EF9C 38EC 2BB6 38CF`
- **Auto-generated Release Notes:** Categorized via `.github/release.yml` whenever a `v*` tag is pushed.

### Cutting a Release

Merge pull requests to `main` as usual. When ready to publish a release:

```bash
git checkout main && git pull
git tag v0.4.0
git push origin v0.4.0
```

GitHub Actions (`release.yml`) automatically runs in the `v*`-restricted `release` environment, builds and signs `.rpm` / `.deb` / `SHA256SUMS.asc`, verifies the RPM under Fedora's strict `_pkgverify_level all` policy, attaches SLSA provenance attestations, and publishes an immutable GitHub Release (uploading assets to a draft release before publishing).

### One-Time Key Setup (Dedicated Release Signing Key)

Use a dedicated RSA-4096 signing key separate from personal GPG keys (note: `nfpm` requires a standalone exported secret key rather than a `--export-secret-subkeys` stub):

```bash
# 1. Generate a dedicated RSA-4096 signing key (3-year renewable expiry)
gpg --full-generate-key

# 2. Export the PUBLIC key to commit to the repo root and embedded updater copy (safe to publish)
gpg --armor --export <KEY_FINGERPRINT> > RPM-GPG-KEY-geforcenow-presence
cp RPM-GPG-KEY-geforcenow-presence internal/updater/release-signing-key.asc
# Update expectedSigningKeyFingerprint in internal/updater/apply.go to match <KEY_FINGERPRINT>

# 3. Upload the passphrase-encrypted private key to the 'release' GitHub Environment (NEVER commit!)
gpg --armor --export-secret-keys <KEY_FINGERPRINT> | gh secret set GPG_PRIVATE_KEY --env release
```

### Configuring GitHub Actions (`release` Environment)

1. In GitHub → **Settings → Environments**, create an environment named **`release`**.
2. Under **Deployment branches and tags**, restrict deployments to **Selected branches and tags** and add tag rule **`v*`** (ensuring pull requests and branch pushes can never access signing secrets).
3. Add the following environment secrets:
   - **`GPG_PRIVATE_KEY`**: The ASCII-armored encrypted release signing key.
   - **`GPG_PASSPHRASE`**: Passphrase protecting the signing key.
   - **`GPG_KEY_ID`** *(optional)*: Key ID (hex) if the exported keyring contains multiple keys.

### Local Verification (Fedora 45+)

```bash
# Test against an isolated temporary RPM database without modifying system keys
rpmdb="$(mktemp -d)"
rpmkeys --dbpath "$rpmdb" --import RPM-GPG-KEY-geforcenow-presence
rpmkeys --dbpath "$rpmdb" -Kv --define '_pkgverify_level all' release/*.rpm
rm -rf "$rpmdb"
```

### Key Renewal & Rotation

Before the key expires (every 3 years):
1. Extend the expiration date with `gpg --edit-key <KEY_FINGERPRINT>` (`expire` → `3y` → `save`) — this keeps the same fingerprint so existing users do not need to trust a new key.
2. Re-export `RPM-GPG-KEY-geforcenow-presence` to the repository, copy it to `internal/updater/release-signing-key.asc` (enforced by `TestEmbeddedPublicKeyMatchesRepoRoot`), and update `GPG_PRIVATE_KEY` in the `release` GitHub Environment. If rotating to a *new* key with a different fingerprint, also update `expectedSigningKeyFingerprint` in `internal/updater/apply.go` and the documented fingerprint in `README.md`, `SECURITY.md`, and this file.

---

## Local vs. System Installation

| | Local User Install (`make install`) | System Package (`.deb` / `.rpm`) |
|:---|:---|:---|
| **Scope** | Current user only | All users |
| **Paths** | `~/.local/bin`, `~/.local/share`, `~/.config` | `/usr/bin`, `/usr/share`, `/etc` |
| **Permissions** | No `sudo` required | Requires `sudo` |
| **Removal** | `make uninstall` | `apt remove` / `dnf remove` |
