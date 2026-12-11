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
- **`ci.yml`, `lint.yml`, `test.yml`, `build.yml`**: Run `go vet`, `golangci-lint`, `go test`, and `make build` on pushes to `main` and pull requests.
- **`release.yml`**: Triggered on `v*` tags in the protected `release` GitHub Environment; runs `make dist` with GPG signing, signs `SHA256SUMS` (`SHA256SUMS.asc`), verifies checksums and strict Fedora RPM signatures (`%_pkgverify_level all`), attaches SLSA build provenance attestations (`actions/attest`), and publishes `.tar.gz`, `.deb`, `.rpm`, `SHA256SUMS`, `SHA256SUMS.asc`, and `RPM-GPG-KEY-geforcenow-presence` to a GitHub Release.

---

## Release Signing & Key Management

Starting with **Fedora 45** (RPM 6.1 + `rpm-sequoia`), RPM enforces `%_pkgverify_level all` by default and rejects unsigned packages or weak/SHA-1 signatures. Official releases are signed with an **RSA-4096 (SHA-256)** OpenPGP key, which satisfies Fedora's `DEFAULT`, `FUTURE`, and `FIPS` crypto-policies as well as `nfpm`'s native Go OpenPGP signer.

### One-Time Key Setup (Offline Master Key + CI Signing Subkey)

Keep your master private key offline and export **only** a dedicated signing subkey (`[S]`) for GitHub Actions:

```bash
# 1. Generate a primary RSA-4096 key (certify/sign, 2-year expiry)
gpg --full-generate-key

# 2. Add a dedicated RSA-4096 signing-only subkey ([S]) for CI
gpg --edit-key <MASTER_KEY_FINGERPRINT>
# In the gpg prompt:
#   addkey -> RSA (sign only) -> 4096 -> 2y -> save

# 3. Export the PUBLIC key to commit to the repo root (safe to publish)
gpg --armor --export <MASTER_KEY_FINGERPRINT> > RPM-GPG-KEY-geforcenow-presence

# 4. Export ONLY the signing subkey for GitHub Actions (NEVER commit this!)
gpg --armor --export-secret-subkeys <SUBKEY_ID>! | wl-copy  # or xclip
```

### Configuring GitHub Actions (`release` Environment)

1. In GitHub → **Settings → Environments**, create an environment named **`release`**.
2. Under **Deployment branches and tags**, restrict deployments to **Selected branches and tags** and add tag rule **`v*`** (this ensures pull requests and non-release workflows can never access signing secrets).
3. Add the following environment secrets:
   - **`GPG_PRIVATE_KEY`**: The ASCII-armored signing subkey from step 4 above.
   - **`GPG_PASSPHRASE`**: Passphrase protecting the signing subkey.
   - **`GPG_KEY_ID`** *(optional)*: Specific subkey ID (hex) if your keyring contains multiple signing keys.

### Local Verification (Fedora 45+)

```bash
# Test against an isolated temporary RPM database without modifying system keys
rpmdb="$(mktemp -d)"
rpmkeys --dbpath "$rpmdb" --import RPM-GPG-KEY-geforcenow-presence
rpmkeys --dbpath "$rpmdb" -Kv --define '_pkgverify_level all' release/*.rpm
rm -rf "$rpmdb"
```

### Key Rotation

Before the CI signing subkey expires:
1. Extend its expiration or add a new `[S]` subkey using your offline master key.
2. Update `RPM-GPG-KEY-geforcenow-presence` in the repository and update the `GPG_PRIVATE_KEY` (and `GPG_KEY_ID`, if changed) secret in the `release` GitHub Environment.

---

## Local vs. System Installation

| | Local User Install (`make install`) | System Package (`.deb` / `.rpm`) |
|:---|:---|:---|
| **Scope** | Current user only | All users |
| **Paths** | `~/.local/bin`, `~/.local/share`, `~/.config` | `/usr/bin`, `/usr/share`, `/etc` |
| **Permissions** | No `sudo` required | Requires `sudo` |
| **Removal** | `make uninstall` | `apt remove` / `dnf remove` |
