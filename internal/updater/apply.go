package updater

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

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
	defer f.Close()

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

// ApplyUpdate downloads, verifies via SHA-256, and applies the latest release appropriate
// for the current installation method (atomic binary swap for local installs, pkexec/package manager for RPM/DEB).
func ApplyUpdate(currentVersion string, interactive bool) (*UpdateResult, error) {
	release, err := FetchLatestRelease()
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
		return nil, fmt.Errorf("SHA256SUMS missing from release %s; refusing unverified update", release.TagName)
	}

	tmpDir, err := os.MkdirTemp("", "gfn-presence-update-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	sumsPath := filepath.Join(tmpDir, "SHA256SUMS")
	if err := downloadFile(checksumsAsset.BrowserDownloadURL, sumsPath); err != nil {
		return nil, fmt.Errorf("download SHA256SUMS: %w", err)
	}
	sumsBytes, err := os.ReadFile(sumsPath)
	if err != nil {
		return nil, err
	}
	sums := ParseSHA256Sums(string(sumsBytes))
	expectedHash, ok := sums[asset.Name]
	if !ok {
		return nil, fmt.Errorf("checksum for %s not found in SHA256SUMS", asset.Name)
	}

	assetPath := filepath.Join(tmpDir, asset.Name)
	if err := downloadFile(asset.BrowserDownloadURL, assetPath); err != nil {
		return nil, fmt.Errorf("download %s: %w", asset.Name, err)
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

func downloadFile(urlStr, dstPath string) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	req, err := http.NewRequest("GET", urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "GeForcePresence-Updater")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, urlStr)
	}

	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func extractAndReplaceLocal(tarGzPath, exePath string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip archive: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	exeDir := filepath.Dir(exePath)
	xdgData := os.Getenv("XDG_DATA_HOME")
	if xdgData == "" {
		xdgData = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}
	userLangDir := filepath.Join(xdgData, "geforcenow-presence", "lang")
	updateLangDir := false
	if info, err := os.Stat(userLangDir); err == nil && info.IsDir() {
		updateLangDir = true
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

		cleanName := filepath.Clean(hdr.Name)
		if strings.HasPrefix(cleanName, "..") || filepath.IsAbs(cleanName) {
			return fmt.Errorf("unsafe archive entry path: %q", hdr.Name)
		}

		base := filepath.Base(cleanName)
		// Match top-level binary "<release>/geforcenow-presence"
		if base == "geforcenow-presence" && strings.Count(cleanName, string(filepath.Separator)) <= 1 {
			tmpBin := filepath.Join(exeDir, ".geforcenow-presence.new")
			out, err := os.OpenFile(tmpBin, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
			if err != nil {
				return fmt.Errorf("write staged binary: %w", err)
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				_ = os.Remove(tmpBin)
				return copyErr
			}
			if closeErr != nil {
				_ = os.Remove(tmpBin)
				return closeErr
			}
			if err := os.Rename(tmpBin, exePath); err != nil {
				_ = os.Remove(tmpBin)
				return fmt.Errorf("atomic replace binary: %w", err)
			}
			binaryUpdated = true
			continue
		}

		// Refresh user locale files if ~/.local/share/geforcenow-presence/lang exists
		if updateLangDir && strings.HasSuffix(base, ".json") && strings.Contains(cleanName, "/lang/") {
			langDst := filepath.Join(userLangDir, base)
			data, err := io.ReadAll(tr)
			if err == nil {
				_ = os.WriteFile(langDst, data, 0644)
			}
		}
	}

	if !binaryUpdated {
		return fmt.Errorf("archive %s did not contain geforcenow-presence binary", filepath.Base(tarGzPath))
	}
	return nil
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
