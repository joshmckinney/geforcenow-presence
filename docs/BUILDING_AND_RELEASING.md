# Building and releasing

This document is for maintainers. It describes how to build the app, how the CI workflows work, and how to publish a signed release.

## Build from source

### Prerequisites

- Go 1.25 or later
- GTK3 and Ayatana AppIndicator development headers (the tray needs them):
  - Debian and Ubuntu: `sudo apt install libgtk-3-dev libayatana-appindicator3-dev`
  - Fedora and RHEL: `sudo dnf install gtk3-devel libayatana-appindicator-gtk3-devel`

### Compile and test

```bash
go vet ./...
go test -v -race ./...
make build
```

`make build` uses these hardening options: PIE (`-buildmode=pie`), `-trimpath`, full RELRO (`-Wl,-z,relro,-z,now`), and the C flags `-O2 -D_FORTIFY_SOURCE=2 -fstack-protector-strong`.

---

## Packages and release files

### Tarball (`make release`)

This target builds the binary and creates `release/geforcenow-presence-linux-amd64-<VERSION>.tar.gz`. The tarball contains the binary, the default settings, the translations, the GNOME extension, and the Makefile. The target also writes `SHA256SUMS`.

### Full distribution (`make dist`)

This target builds the tarball, the `.deb` package, and the `.rpm` package in `release/`. It uses `nfpm` v2.49.0 and checks the checksum of the download. It also writes one `SHA256SUMS` file.

```bash
make dist
```

If `NFPM_SIGNING_KEY_FILE` is not set, the packages are not signed. To sign packages on your computer, set `NFPM_SIGNING_KEY_FILE` and `NFPM_PASSPHRASE`. You can also set `NFPM_SIGNING_KEY_ID`.

To build for older glibc versions, run `make docker-release`. This target runs `make dist` in the Debian Bookworm container from `Dockerfile.build`.

---

## Versioning

The Makefile sets `VERSION` from `git describe --tags --always --dirty`. It writes the value to `main.version` with `-ldflags`.

| Git state | Version example |
| :--- | :--- |
| On a tag | `v1.2.3` |
| Commits after a tag | `v1.2.3-2-g1f0a536` |
| Uncommitted changes | The version ends with `-dirty` |

The app writes the version to the log at startup and shows it in the tray menu.

---

## CI workflows

The workflows are in `.github/workflows/`.

| Workflow | Trigger | Task |
| :--- | :--- | :--- |
| `ci.yml`, `lint.yml`, `test.yml`, `build.yml` | Push to `main`, pull request | Runs `gofmt -s`, `go vet`, `golangci-lint`, `go test -race`, and `make build`. |
| `security.yml` | Push to `main`, pull request, weekly | Runs `govulncheck`, `shellcheck`, and CodeQL for `go`, `actions`, and `javascript-typescript`. |
| `docs.yml` | Pull request that changes documentation | Runs `markdownlint` and a link check. |
| `release.yml` | Tag `v*` | Builds, signs, verifies, and publishes a release. |

All workflows use the smallest `permissions:` that they need. All third-party actions use a full commit SHA. The repository setting `sha_pinning_required` enforces this rule.

### Release workflow

`release.yml` runs in the `release` environment. Only tags that match `v*` can use this environment. The workflow does these steps:

1. It runs `make dist` with GPG signing.
2. It signs `SHA256SUMS` and creates `SHA256SUMS.asc`.
3. It verifies the checksums. It verifies the RPM signature with the Fedora policy `%_pkgverify_level all`.
4. It creates the build provenance attestation (`actions/attest`).
5. It creates a **draft** GitHub Release and uploads the files. It then publishes the release. The repository uses immutable releases, so you cannot change a published release.
6. For stable tags (tags without `-`), it builds the signed RPM repository (`createrepo_c`) and APT repository (`InRelease`) with `scripts/build-pkg-repos.sh`. It publishes them on GitHub Pages.

A tag with `-`, for example `v1.3.0-rc.1`, is a pre-release. The workflow does not publish it to GitHub Pages. Only users of the beta channel get this release. They set `"update_channel": "beta"` or run `geforcenow-presence update --beta`.

**One-time setup for GitHub Pages:** In GitHub, open **Settings**, **Pages**. Set **Source** to **GitHub Actions**.

---

## Release signing

Fedora 45 and later use RPM 6.1 with `rpm-sequoia`. These versions set `%_pkgverify_level all` as the default. They reject unsigned packages and packages with weak or SHA-1 signatures. The project signs releases with a separate RSA-4096 (SHA-256) OpenPGP key. This key meets the Fedora crypto policies `DEFAULT`, `FUTURE`, and `FIPS`. It also works with the OpenPGP signer in `nfpm`.

- The public key is `RPM-GPG-KEY-geforcenow-presence`. It is in the repository and in each release.
- The key fingerprint is in [SECURITY.md](../SECURITY.md#release-verification). This is the only place where the fingerprint is written down.
- The file `.github/release.yml` sorts the generated release notes by label.

### Publish a release

1. Merge all pull requests for the release into `main`.
2. Create and push a tag:

   ```bash
   git checkout main && git pull
   git tag vX.Y.Z
   git push origin vX.Y.Z
   ```

3. Wait for the `Release` workflow to complete.
4. Open the release page. Make sure that all files are present.

### Set up the signing key (one time)

Use a separate RSA-4096 key. Do not use your personal GPG key. `nfpm` needs a complete exported secret key. It does not work with a key that you export with `--export-secret-subkeys`.

```bash
# 1. Create the key (expiry: 3 years, you can renew it)
gpg --full-generate-key

# 2. Export the PUBLIC key. It is safe to publish.
gpg --armor --export <KEY_FINGERPRINT> > RPM-GPG-KEY-geforcenow-presence
cp RPM-GPG-KEY-geforcenow-presence internal/updater/release-signing-key.asc
# Set expectedSigningKeyFingerprint in internal/updater/apply.go to <KEY_FINGERPRINT>

# 3. Upload the encrypted private key to the 'release' environment.
#    Never commit it.
gpg --armor --export-secret-keys <KEY_FINGERPRINT> | gh secret set GPG_PRIVATE_KEY --env release
```

### Configure the release environment

1. In GitHub, open **Settings**, **Environments**. Create an environment with the name `release`.
2. Under **Deployment branches and tags**, select **Selected branches and tags**. Add the tag rule `v*`. Pull requests and branch pushes then cannot read the signing secrets.
3. Add these environment secrets:
   - `GPG_PRIVATE_KEY`: the encrypted release signing key (ASCII armor)
   - `GPG_PASSPHRASE`: the passphrase of the key
   - `GPG_KEY_ID` (optional): the key ID in hexadecimal, if the exported key ring has more than one key

### Verify a build on Fedora 45 or later

This test uses a temporary RPM database. It does not change your system keys.

```bash
rpmdb="$(mktemp -d)"
rpmkeys --dbpath "$rpmdb" --import RPM-GPG-KEY-geforcenow-presence
rpmkeys --dbpath "$rpmdb" -Kv --define '_pkgverify_level all' release/*.rpm
rm -rf "$rpmdb"
```

### Renew or replace the key

Renew the key before it expires (every 3 years):

1. Run `gpg --edit-key <KEY_FINGERPRINT>`. Enter `expire`, then `3y`, then `save`. The fingerprint stays the same, so users do not need to trust a new key.
2. Export the key again to `RPM-GPG-KEY-geforcenow-presence`. Copy it to `internal/updater/release-signing-key.asc`. The test `TestEmbeddedPublicKeyMatchesRepoRoot` checks that both files are identical.
3. Update `GPG_PRIVATE_KEY` in the `release` environment.

If you replace the key with a new key (new fingerprint), also change `expectedSigningKeyFingerprint` in `internal/updater/apply.go`. Also change the fingerprint in [SECURITY.md](../SECURITY.md#release-verification).

---

## Local and system installation

| | Local user installation (`make install`) | System package (`.deb`, `.rpm`) |
| :--- | :--- | :--- |
| Scope | Current user | All users |
| Paths | `~/.local/bin`, `~/.local/share`, `~/.config` | `/usr/bin`, `/usr/share`, `/etc` |
| Permissions | `sudo` is not necessary | `sudo` is necessary |
| Removal | `make uninstall` | `apt remove` or `dnf remove` |
