# Security Policy

## Reporting a Vulnerability

Use GitHub's private vulnerability reporting:

<https://github.com/joshmckinney/geforcenow-presence/security/advisories/new>

Do not open a public issue, pull request, or discussion for a security
vulnerability before a fix is released.

## No Bounty

There is no bug bounty. This project is maintained on a volunteer basis.
There is no payment, no swag, and no guaranteed CVE. Credit in the published
advisory is offered when the reporter wants it.

## Supported Versions

Only the latest stable release and the current `main` branch are supported.
Older releases and beta builds do not receive security backports.

## Threat Model

`geforcenow-presence` runs as an unprivileged desktop user service inside a
Linux user session. It reads local window titles and process metadata, talks
to Discord over the user's local IPC socket, exposes a session D-Bus control
service (`com.github.joshmckinney.GFNPresence` /
`com.github.joshmckinney.GFNPresence.Control`), fetches game metadata over
HTTPS from public APIs (Discord, Steam, GOG, GitHub Releases), and offers an
optional in-app/CLI updater.

Security reports are evaluated against this model:

- The user's own config directory (`~/.config/geforcenow-presence/`) is
  trusted. Features like `discord_launch_command`, `gfn_launch_command`,
  `on_game_start_command`, and `on_game_stop_command` execute user-configured
  commands by design.
- Processes running under the same UID already share the desktop session,
  session D-Bus, and home directory; cross-UID isolation and untrusted remote
  inputs are the relevant boundaries.

## In Scope

- Updater signature/checksum verification bypass, downgrade, or privilege
  escalation via `sudo` / `pkexec`
- Path traversal, symlink attacks, or arbitrary file overwrite (archive
  extraction, dummy process launcher, cache/config/extension handling)
- Command injection or arbitrary code execution triggered by untrusted window
  titles, remote API responses, or D-Bus inputs
- Release signing, package repository (`RPM`/`APT`), or GitHub Actions CI
  supply-chain vulnerabilities

## Out of Scope

- Arbitrary command execution via user-editable settings (`app_settings.json`
  launch commands, custom overrides) when the attacker already has write
  access to the user's config files
- Same-UID desktop processes calling the session D-Bus control interface or
  reading window titles exposed by the GNOME Shell extension
- Upstream vulnerabilities in GeForce NOW, Discord, Vesktop, Go, GTK,
  AppIndicator, or third-party Go modules (report upstream or open a normal
  dependency update PR)
- Automated scanner dumps, AI-generated reports without verification, or CVE
  requests without a reproducible proof of concept
- Issues that only reproduce on unsupported versions or locally modified
  builds

## What a Report Needs

- The exact version (`geforcenow-presence --version`) or commit hash
- Installation method (DNF/RPM repo, APT/DEB repo, direct package, tarball, or
  source build) and desktop/compositor environment
- Concrete reproduction steps or a minimal proof of concept
- Clear impact: what an attacker gains and from what position

Reports without a proof of concept are closed. Raw scanner output is not
triaged.

## Duplicates

One advisory per root cause. Reports matching an existing private report or
published advisory are closed as duplicates and do not receive a separate
advisory or credit.

## CVE and Disclosure

We publish a repository security advisory once a fix is available in a
release. A CVE is requested only when it meaningfully helps users or
packagers track the issue. Filing a report does not guarantee a CVE, an
advisory, or a fix.

## Release Verification

Official releases are signed with our dedicated RSA-4096 OpenPGP key
([`RPM-GPG-KEY-geforcenow-presence`](RPM-GPG-KEY-geforcenow-presence),
fingerprint `482A F888 7FA3 F114 D9FE 0AC6 EF9C 38EC 2BB6 38CF`) and include
signed `SHA256SUMS.asc` checksums plus GitHub SLSA build provenance
attestations. See [README.md](README.md#verifying-releases) for verification
commands.

## After a Report

- We acknowledge the report and triage it against the threat model above.
- We reproduce it against a supported version (and collaborate in a temporary
  private fork when helpful).
- We ship a fix with a regression test and cut a release.
- We publish the repository advisory with the fixed version and optional
  credit after the fix is available to users.
