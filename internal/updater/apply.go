package updater

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	openpgp "github.com/ProtonMail/go-crypto/openpgp/v2"
)

const (
	expectedSigningKeyFingerprint = "482AF8887FA3F114D9FE0AC6EF9C38EC2BB638CF"
	releaseDownloadPathPrefix     = "/joshmckinney/geforcenow-presence/releases/download/"

	maxMetadataBytes int64 = 1 << 20   // 1 MiB for release API JSON, SHA256SUMS, SHA256SUMS.asc
	maxAssetBytes    int64 = 256 << 20 // 256 MiB for .tar.gz / .rpm / .deb download
	maxBinaryBytes   int64 = 128 << 20 // 128 MiB for extracted binary
	maxLangFileBytes int64 = 1 << 20   // 1 MiB per extracted locale JSON
)

//go:embed release-signing-key.asc
var embeddedSigningKey []byte

// InstallMethod indicates how the running binary was installed.
type InstallMethod string

const (
	InstallRPM   InstallMethod = "rpm"
	InstallDEB   InstallMethod = "deb"
	InstallLocal InstallMethod = "local"
)

// UpdateResult summarizes the outcome of ApplyUpdate.
type UpdateResult struct {
	TagName      string
	Method       InstallMethod
	UpToDate     bool
	NeedsRestart bool
	Message      string
}

// DetectInstallMethod checks whether exePath belongs to an RPM package, DEB package, or local install.
func DetectInstallMethod(exePath string) InstallMethod {
	resolved, err := filepath.EvalSymlinks(exePath)
	if err == nil && resolved != "" {
		exePath = resolved
	}

	if _, err := exec.LookPath("rpm"); err == nil {
		if exec.Command("rpm", "-qf", exePath).Run() == nil {
			return InstallRPM
		}
	}
	if _, err := exec.LookPath("dpkg"); err == nil {
		if exec.Command("dpkg", "-S", exePath).Run() == nil {
			return InstallDEB
		}
	}
	return InstallLocal
}

// SelectAsset picks the release asset matching method along with the SHA256SUMS asset.
func SelectAsset(assets []ReleaseAsset, method InstallMethod) (target *ReleaseAsset, checksums *ReleaseAsset) {
	var wantExt string
	switch method {
	case InstallRPM:
		wantExt = ".rpm"
	case InstallDEB:
		wantExt = ".deb"
	default:
		wantExt = ".tar.gz"
	}

	for i := range assets {
		a := &assets[i]
		if a.Name == "SHA256SUMS" {
			checksums = a
			continue
		}
		if strings.HasSuffix(a.Name, wantExt) && target == nil {
			target = a
		}
	}
	return target, checksums
}

// SelectChecksumsSignature picks the detached PGP signature asset for SHA256SUMS.
func SelectChecksumsSignature(assets []ReleaseAsset) *ReleaseAsset {
	for i := range assets {
		if assets[i].Name == "SHA256SUMS.asc" {
			return &assets[i]
		}
	}
	return nil
}

// ParseSHA256Sums parses standard `sha256sum` output ("<hash>  <filename>").
func ParseSHA256Sums(content string) map[string]string {
	sums := make(map[string]string)
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 {
			name := strings.TrimPrefix(fields[1], "*")
			sums[filepath.Base(name)] = strings.ToLower(fields[0])
		}
	}
	return sums
}

// VerifyDetachedPGPSignature verifies an ASCII-armored detached OpenPGP signature
// over message using armoredPubKey with openpgp/v2 strict hash algorithm checks.
func VerifyDetachedPGPSignature(message, armoredSig, armoredPubKey []byte) error {
	_, err := verifyDetachedPGPSignature(message, armoredSig, armoredPubKey)
	return err
}

func verifyDetachedPGPSignature(message, armoredSig, armoredPubKey []byte) (*openpgp.Entity, error) {
	keyring, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(armoredPubKey))
	if err != nil {
		return nil, fmt.Errorf("read PGP public key: %w", err)
	}
	if len(keyring) == 0 {
		return nil, fmt.Errorf("PGP keyring is empty")
	}

	_, signer, err := openpgp.VerifyArmoredDetachedSignature(
		keyring,
		bytes.NewReader(message),
		bytes.NewReader(armoredSig),
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("invalid PGP signature: %w", err)
	}
	if signer == nil || signer.PrimaryKey == nil {
		return nil, fmt.Errorf("PGP signature missing signer key")
	}
	return signer, nil
}

// VerifyReleaseChecksumsSignature verifies SHA256SUMS against SHA256SUMS.asc
// using the pinned official release signing key embedded in the binary.
func VerifyReleaseChecksumsSignature(sumsContent, armoredSig []byte) error {
	keyring, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(embeddedSigningKey))
	if err != nil {
		return fmt.Errorf("load embedded release signing key: %w", err)
	}
	if len(keyring) != 1 || keyring[0].PrimaryKey == nil {
		return fmt.Errorf("embedded release signing keyring must contain exactly 1 primary key, got %d", len(keyring))
	}
	gotKeyFpr := strings.ToUpper(hex.EncodeToString(keyring[0].PrimaryKey.Fingerprint))
	if gotKeyFpr != expectedSigningKeyFingerprint {
		return fmt.Errorf("embedded release signing key fingerprint mismatch: got %s, want %s", gotKeyFpr, expectedSigningKeyFingerprint)
	}

	_, signer, err := openpgp.VerifyArmoredDetachedSignature(
		keyring,
		bytes.NewReader(sumsContent),
		bytes.NewReader(armoredSig),
		nil,
	)
	if err != nil {
		return fmt.Errorf("invalid PGP signature: %w", err)
	}
	if signer == nil || signer.PrimaryKey == nil {
		return fmt.Errorf("PGP signature missing signer key")
	}
	gotSignerFpr := strings.ToUpper(hex.EncodeToString(signer.PrimaryKey.Fingerprint))
	if gotSignerFpr != expectedSigningKeyFingerprint {
		return fmt.Errorf("PGP signer fingerprint mismatch: got %s, want %s", gotSignerFpr, expectedSigningKeyFingerprint)
	}
	return nil
}

// VerifyFileSHA256 verifies a downloaded file's SHA-256 digest against expectedHex.
func VerifyFileSHA256(filePath, expectedHex string) error {
	expected := strings.ToLower(strings.TrimSpace(expectedHex))
	if len(expected) != 64 {
		return fmt.Errorf("invalid expected SHA-256 hash: %q", expectedHex)
	}

	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != expected {
		return fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", filepath.Base(filePath), got, expected)
	}
	return nil
}

// validateAssetMatchesReleaseTag binds the signed artifact filename in SHA256SUMS
// to the expected release tag so an attacker cannot replay an older signed release
// under a newly spoofed GitHub release tag (downgrade attack).
func validateAssetMatchesReleaseTag(assetName, tagName string, method InstallMethod) error {
	base := filepath.Base(assetName)
	ver := strings.TrimPrefix(strings.TrimSpace(tagName), "v")
	if ver == "" {
		return fmt.Errorf("empty release tag")
	}
	// nfpm normalizes prerelease hyphens to '~' (and Makefile normalizes '~' to '.' for GitHub Releases).
	normVer := strings.ReplaceAll(ver, "-", ".")
	rpmVer := strings.ReplaceAll(ver, "-", "_")

	var matches bool
	switch method {
	case InstallLocal:
		matches = base == fmt.Sprintf("geforcenow-presence-linux-amd64-%s.tar.gz", tagName) ||
			base == fmt.Sprintf("geforcenow-presence-linux-amd64-v%s.tar.gz", ver)
	case InstallDEB:
		matches = strings.HasPrefix(base, fmt.Sprintf("geforcenow-presence_%s_", ver)) ||
			strings.HasPrefix(base, fmt.Sprintf("geforcenow-presence_%s_", normVer))
		matches = matches && strings.HasSuffix(base, ".deb")
	case InstallRPM:
		matches = strings.HasPrefix(base, fmt.Sprintf("geforcenow-presence-%s-", ver)) ||
			strings.HasPrefix(base, fmt.Sprintf("geforcenow-presence-%s-", normVer)) ||
			strings.HasPrefix(base, fmt.Sprintf("geforcenow-presence-%s-", rpmVer))
		matches = matches && strings.HasSuffix(base, ".rpm")
	default:
		return fmt.Errorf("unsupported install method: %s", method)
	}
	if !matches {
		return fmt.Errorf("release asset %q does not match expected version %q", base, tagName)
	}
	return nil
}

// validateReleaseDownloadURL enforces HTTPS downloads strictly from this repository's
// expected release tag on GitHub Releases.
func validateReleaseDownloadURL(rawURL, expectedTag string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("refusing non-HTTPS download URL: %q", rawURL)
	}
	if u.User != nil {
		return fmt.Errorf("refusing download URL with embedded credentials")
	}
	if !strings.EqualFold(u.Host, "github.com") {
		return fmt.Errorf("refusing untrusted download host: %q", u.Host)
	}
	tag := strings.TrimSpace(expectedTag)
	if tag == "" || strings.ContainsAny(tag, "/\\") || strings.Contains(tag, "..") {
		return fmt.Errorf("invalid expected release tag: %q", expectedTag)
	}
	wantPrefix := releaseDownloadPathPrefix + tag + "/"
	if !strings.HasPrefix(u.Path, wantPrefix) || strings.Contains(u.Path, "..") {
		return fmt.Errorf("refusing unexpected release download path: %q", u.Path)
	}
	return nil
}

func validateRedirectURL(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return fmt.Errorf("stopped after %d redirects", len(via))
	}
	if req.URL.Scheme != "https" {
		return fmt.Errorf("refusing redirect to non-HTTPS URL: %q", req.URL.String())
	}
	if req.URL.User != nil {
		return fmt.Errorf("refusing redirect with embedded credentials")
	}
	if port := req.URL.Port(); port != "" && port != "443" {
		return fmt.Errorf("refusing redirect to non-standard port: %q", port)
	}
	host := strings.ToLower(req.URL.Hostname())
	if host != "github.com" && (!strings.HasSuffix(host, ".githubusercontent.com") || host == ".githubusercontent.com") {
		return fmt.Errorf("refusing redirect to untrusted host: %q", req.URL.Hostname())
	}
	return nil
}

// ApplyUpdate downloads, verifies via PGP signature + SHA-256, and applies the latest stable release
// appropriate for the current installation method (atomic binary swap for local installs,
// sudo/pkexec package manager for RPM/DEB).
func ApplyUpdate(currentVersion string, interactive bool) (*UpdateResult, error) {
	return ApplyUpdateWithChannel(currentVersion, interactive, false)
}

// ApplyUpdateWithChannel downloads, verifies via PGP signature + SHA-256, and applies the latest
// release on the selected channel (including pre-releases when includePrerelease is true).
func ApplyUpdateWithChannel(currentVersion string, interactive bool, includePrerelease bool) (*UpdateResult, error) {
	release, err := FetchLatestReleaseForChannel(includePrerelease)
	if err != nil {
		return nil, fmt.Errorf("fetch latest release: %w", err)
	}

	latest := strings.TrimPrefix(release.TagName, "v")
	current := strings.TrimPrefix(currentVersion, "v")
	if !isNewer(current, latest) {
		return &UpdateResult{
			TagName:  release.TagName,
			UpToDate: true,
			Message:  "Already on the latest version",
		}, nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("locate current executable: %w", err)
	}
	method := DetectInstallMethod(exePath)

	asset, checksumsAsset := SelectAsset(release.Assets, method)
	if asset == nil {
		return nil, fmt.Errorf("no %s release asset found for %s", method, release.TagName)
	}
	if checksumsAsset == nil {
		return nil, fmt.Errorf("missing SHA256SUMS from release %s; refusing unverified update", release.TagName)
	}
	sigAsset := SelectChecksumsSignature(release.Assets)
	if sigAsset == nil {
		return nil, fmt.Errorf("missing SHA256SUMS.asc signature from release %s; refusing unverified update", release.TagName)
	}

	assetName := filepath.Base(asset.Name)
	if err := validateAssetMatchesReleaseTag(assetName, release.TagName, method); err != nil {
		return nil, err
	}

	tmpDir, err := os.MkdirTemp("", "gfn-presence-update-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	sumsPath := filepath.Join(tmpDir, "SHA256SUMS")
	if err := downloadFile(checksumsAsset.BrowserDownloadURL, release.TagName, sumsPath, maxMetadataBytes); err != nil {
		return nil, fmt.Errorf("download SHA256SUMS: %w", err)
	}
	sigPath := filepath.Join(tmpDir, "SHA256SUMS.asc")
	if err := downloadFile(sigAsset.BrowserDownloadURL, release.TagName, sigPath, maxMetadataBytes); err != nil {
		return nil, fmt.Errorf("download SHA256SUMS.asc: %w", err)
	}

	sumsBytes, err := os.ReadFile(sumsPath)
	if err != nil {
		return nil, err
	}
	sigBytes, err := os.ReadFile(sigPath)
	if err != nil {
		return nil, err
	}
	if err := VerifyReleaseChecksumsSignature(sumsBytes, sigBytes); err != nil {
		return nil, fmt.Errorf("verify SHA256SUMS.asc signature: %w", err)
	}

	sums := ParseSHA256Sums(string(sumsBytes))
	expectedHash, ok := sums[assetName]
	if !ok {
		return nil, fmt.Errorf("checksum for %s not found in SHA256SUMS", assetName)
	}

	assetPath := filepath.Join(tmpDir, assetName)
	if err := downloadFile(asset.BrowserDownloadURL, release.TagName, assetPath, maxAssetBytes); err != nil {
		return nil, fmt.Errorf("download %s: %w", assetName, err)
	}
	if err := VerifyFileSHA256(assetPath, expectedHash); err != nil {
		return nil, err
	}

	switch method {
	case InstallLocal:
		if err := extractAndReplaceLocal(assetPath, exePath); err != nil {
			return nil, err
		}
		return &UpdateResult{
			TagName:      release.TagName,
			Method:       method,
			NeedsRestart: true,
			Message:      fmt.Sprintf("Updated local installation to %s", release.TagName),
		}, nil

	case InstallRPM:
		if err := installSystemPackage("rpm", assetPath, interactive); err != nil {
			return nil, err
		}
		return &UpdateResult{
			TagName:      release.TagName,
			Method:       method,
			NeedsRestart: true,
			Message:      fmt.Sprintf("Updated RPM package to %s", release.TagName),
		}, nil

	case InstallDEB:
		if err := installSystemPackage("deb", assetPath, interactive); err != nil {
			return nil, err
		}
		return &UpdateResult{
			TagName:      release.TagName,
			Method:       method,
			NeedsRestart: true,
			Message:      fmt.Sprintf("Updated DEB package to %s", release.TagName),
		}, nil
	}

	return nil, fmt.Errorf("unsupported install method: %s", method)
}

func downloadFile(urlStr, expectedTag, dstPath string, maxBytes int64) error {
	if err := validateReleaseDownloadURL(urlStr, expectedTag); err != nil {
		return err
	}

	client := &http.Client{
		Timeout:       2 * time.Minute,
		CheckRedirect: validateRedirectURL,
	}
	req, err := http.NewRequest("GET", urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "GeForcePresence-Updater")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, urlStr)
	}

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(resp.Body, maxBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dstPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dstPath)
		return closeErr
	}
	if n > maxBytes {
		_ = os.Remove(dstPath)
		return fmt.Errorf("download %s exceeded maximum allowed size (%d bytes)", filepath.Base(dstPath), maxBytes)
	}
	return nil
}

func extractAndReplaceLocal(tarGzPath, exePath string) error {
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}

	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip archive: %w", err)
	}
	defer func() { _ = gzr.Close() }()

	tr := tar.NewReader(gzr)
	exeDir := filepath.Dir(exePath)
	xdgData := os.Getenv("XDG_DATA_HOME")
	if xdgData == "" {
		xdgData = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}
	userLangDir := filepath.Clean(filepath.Join(xdgData, "geforcenow-presence", "lang"))
	var langRoot *os.Root
	if info, err := os.Stat(userLangDir); err == nil && info.IsDir() {
		if r, err := os.OpenRoot(userLangDir); err == nil {
			langRoot = r
			defer func() { _ = langRoot.Close() }()
		}
	}

	binaryUpdated := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}

		if strings.Contains(hdr.Name, "..") || filepath.IsAbs(hdr.Name) {
			return fmt.Errorf("unsafe archive entry path: %q", hdr.Name)
		}
		cleanName := filepath.Clean(hdr.Name)
		if strings.HasPrefix(cleanName, "..") || filepath.IsAbs(cleanName) {
			return fmt.Errorf("unsafe archive entry path: %q", hdr.Name)
		}

		base := filepath.Base(cleanName)
		// Match top-level binary "<release>/geforcenow-presence"
		if base == "geforcenow-presence" && strings.Count(cleanName, string(filepath.Separator)) <= 1 {
			out, err := os.CreateTemp(exeDir, ".geforcenow-presence.new-*")
			if err != nil {
				return fmt.Errorf("create staged binary: %w", err)
			}
			tmpBin := out.Name()
			n, copyErr := io.Copy(out, io.LimitReader(tr, maxBinaryBytes+1))
			closeErr := out.Close()
			if copyErr != nil {
				_ = os.Remove(tmpBin)
				return copyErr
			}
			if closeErr != nil {
				_ = os.Remove(tmpBin)
				return closeErr
			}
			if n > maxBinaryBytes {
				_ = os.Remove(tmpBin)
				return fmt.Errorf("extracted binary exceeded maximum allowed size (%d bytes)", maxBinaryBytes)
			}
			if err := os.Chmod(tmpBin, 0755); err != nil {
				_ = os.Remove(tmpBin)
				return fmt.Errorf("chmod staged binary: %w", err)
			}
			if err := os.Rename(tmpBin, exePath); err != nil {
				_ = os.Remove(tmpBin)
				return fmt.Errorf("atomic replace binary: %w", err)
			}
			binaryUpdated = true
			continue
		}

		// Refresh user locale files if ~/.local/share/geforcenow-presence/lang exists
		if langRoot != nil && strings.Contains(cleanName, "/lang/") && isSafeLocaleFilename(base) {
			langDst := filepath.Join(userLangDir, base)
			if strings.HasPrefix(langDst, userLangDir+string(filepath.Separator)) {
				data, err := io.ReadAll(io.LimitReader(tr, maxLangFileBytes+1))
				if err == nil && int64(len(data)) <= maxLangFileBytes {
					_ = langRoot.WriteFile(base, data, 0644)
				}
			}
		}
	}

	if !binaryUpdated {
		return fmt.Errorf("archive %s did not contain geforcenow-presence binary", filepath.Base(tarGzPath))
	}
	return nil
}

// isSafeLocaleFilename allows strictly single-component locale JSON names (e.g. "en.json", "pt-BR.json").
func isSafeLocaleFilename(name string) bool {
	if !strings.HasSuffix(name, ".json") {
		return false
	}
	stem := strings.TrimSuffix(name, ".json")
	if stem == "" {
		return false
	}
	for _, r := range stem {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func installSystemPackage(kind, pkgPath string, interactive bool) error {
	var pkgCmd []string
	switch kind {
	case "rpm":
		if _, err := exec.LookPath("dnf"); err == nil {
			pkgCmd = []string{"dnf", "install", "-y", pkgPath}
		} else {
			pkgCmd = []string{"rpm", "-Uvh", pkgPath}
		}
	case "deb":
		pkgCmd = []string{"apt-get", "install", "-y", pkgPath}
	default:
		return fmt.Errorf("unknown package type: %s", kind)
	}

	if interactive {
		if _, err := exec.LookPath("sudo"); err == nil {
			cmd := exec.Command("sudo", pkgCmd...)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			return cmd.Run()
		}
	}

	if _, err := exec.LookPath("pkexec"); err == nil {
		cmd := exec.Command("pkexec", pkgCmd...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("pkexec %s failed: %w (%s)", pkgCmd[0], err, strings.TrimSpace(string(out)))
		}
		return nil
	}

	return fmt.Errorf("neither sudo nor pkexec available; install manually with: sudo %s", strings.Join(pkgCmd, " "))
}
