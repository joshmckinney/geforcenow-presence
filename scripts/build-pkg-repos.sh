#!/usr/bin/env bash
set -euo pipefail

RELEASE_DIR="${RELEASE_DIR:-release}"
OUT_DIR="${OUT_DIR:-pages}"
REPO_BASE_URL="${REPO_BASE_URL:-https://joshmckinney.github.io/geforcenow-presence}"

gpg_sign() {
  local mode="$1"
  local input="$2"
  local output="$3"

  local args=(--batch --yes --pinentry-mode loopback --digest-algo SHA256)
  if [ -n "${GPG_KEY_ID:-}" ]; then
    args+=(--local-user "${GPG_KEY_ID}")
  fi

  case "${mode}" in
    detach) args+=(--armor --detach-sign) ;;
    clear)  args+=(--clearsign) ;;
    *)
      echo "Unknown signing mode: ${mode}" >&2
      exit 1
      ;;
  esac

  if [ -n "${GPG_PASSPHRASE:-}" ]; then
    printf '%s' "${GPG_PASSPHRASE}" | gpg "${args[@]}" --passphrase-fd 0 --output "${output}" "${input}"
  else
    gpg "${args[@]}" --output "${output}" "${input}"
  fi
}

rm -rf "${OUT_DIR}"
mkdir -p "${OUT_DIR}/rpm" "${OUT_DIR}/apt/pool/main"

# 1. Public GPG keys (ASCII-armored for RPM/DNF + binary keyring for APT)
PUBKEY="${RELEASE_DIR}/RPM-GPG-KEY-geforcenow-presence"
if [ ! -s "${PUBKEY}" ]; then
  echo "Error: public GPG key not found at ${PUBKEY}" >&2
  exit 1
fi
cp "${PUBKEY}" "${OUT_DIR}/RPM-GPG-KEY-geforcenow-presence"
gpg --batch --yes --dearmor --output "${OUT_DIR}/geforcenow-presence.gpg" "${PUBKEY}"

# 2. Build signed RPM repository (DNF / Fedora 45+ compatible)
cp "${RELEASE_DIR}"/*.rpm "${OUT_DIR}/rpm/"
createrepo_c --checksum sha256 "${OUT_DIR}/rpm"
gpg_sign detach "${OUT_DIR}/rpm/repodata/repomd.xml" "${OUT_DIR}/rpm/repodata/repomd.xml.asc"
cp build/package/geforcenow-presence.repo "${OUT_DIR}/geforcenow-presence.repo"

# 3. Build signed flat APT repository (Debian / Ubuntu / Mint)
cp "${RELEASE_DIR}"/*.deb "${OUT_DIR}/apt/pool/main/"
(
  cd "${OUT_DIR}/apt"
  dpkg-scanpackages --multiversion pool/main > Packages
  gzip -k -f Packages
  apt-ftparchive \
    -o APT::FTPArchive::Release::Origin="GeForce NOW Presence" \
    -o APT::FTPArchive::Release::Label="GeForce NOW Presence" \
    -o APT::FTPArchive::Release::Suite="stable" \
    -o APT::FTPArchive::Release::Codename="stable" \
    -o APT::FTPArchive::Release::Architectures="amd64" \
    release . > Release
)
gpg_sign detach "${OUT_DIR}/apt/Release" "${OUT_DIR}/apt/Release.gpg"
gpg_sign clear  "${OUT_DIR}/apt/Release" "${OUT_DIR}/apt/InRelease"

# 4. Verify all generated repository signatures against the public key
verify_home="$(mktemp -d)"
chmod 700 "${verify_home}"
trap 'rm -rf "${verify_home}"' EXIT
GNUPGHOME="${verify_home}" gpg --batch --import "${OUT_DIR}/RPM-GPG-KEY-geforcenow-presence"
GNUPGHOME="${verify_home}" gpg --batch --verify "${OUT_DIR}/rpm/repodata/repomd.xml.asc" "${OUT_DIR}/rpm/repodata/repomd.xml"
GNUPGHOME="${verify_home}" gpg --batch --verify "${OUT_DIR}/apt/Release.gpg" "${OUT_DIR}/apt/Release"
GNUPGHOME="${verify_home}" gpg --batch --verify "${OUT_DIR}/apt/InRelease"

# 5. Simple landing page for GitHub Pages root
cat > "${OUT_DIR}/index.html" <<EOF
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>GeForce NOW Presence — Linux Package Repository</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 760px; margin: 2rem auto; padding: 0 1rem; line-height: 1.6; color: #e5e7eb; background: #111827; }
    pre { background: #1f2937; padding: 1rem; border-radius: 8px; overflow-x: auto; }
    a { color: #34d399; }
  </style>
</head>
<body>
  <h1>GeForce NOW Presence — Official Linux Repository</h1>
  <p>GPG-signed RPM and APT packages for <a href="https://github.com/joshmckinney/geforcenow-presence">joshmckinney/geforcenow-presence</a>.</p>
  <h2>Fedora / RHEL / openSUSE (DNF)</h2>
  <pre>sudo curl -fsSL ${REPO_BASE_URL}/geforcenow-presence.repo -o /etc/yum.repos.d/geforcenow-presence.repo
sudo dnf install geforcenow-presence</pre>
  <h2>Debian / Ubuntu / Mint (APT)</h2>
  <pre>sudo curl -fsSL ${REPO_BASE_URL}/geforcenow-presence.gpg -o /usr/share/keyrings/geforcenow-presence.gpg
echo "deb [arch=amd64 signed-by=/usr/share/keyrings/geforcenow-presence.gpg] ${REPO_BASE_URL}/apt ./" | sudo tee /etc/apt/sources.list.d/geforcenow-presence.list
sudo apt update &amp;&amp; sudo apt install geforcenow-presence</pre>
</body>
</html>
EOF

echo "✅ Signed RPM and APT repositories generated in ${OUT_DIR}/"
