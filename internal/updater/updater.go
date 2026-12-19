package updater

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	latestReleaseURL = "https://api.github.com/repos/joshmckinney/geforcenow-presence/releases/latest"
	allReleasesURL   = "https://api.github.com/repos/joshmckinney/geforcenow-presence/releases?per_page=15"
	releasesPageURL  = "https://github.com/joshmckinney/geforcenow-presence/releases"

	// ChannelStable tracks only official non-prerelease releases.
	ChannelStable = "stable"
	// ChannelBeta includes tagged pre-releases (e.g. -rc.1, -beta.1) alongside stable releases.
	ChannelBeta = "beta"
)

// NormalizeChannel returns "beta" for beta/prerelease channel settings and "stable" otherwise.
func NormalizeChannel(channel string) string {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "beta", "prerelease", "pre-release", "rc":
		return ChannelBeta
	default:
		return ChannelStable
	}
}

// IsBetaChannel reports whether channel opts into pre-release updates.
func IsBetaChannel(channel string) bool {
	return NormalizeChannel(channel) == ChannelBeta
}

// ReleaseAsset represents a downloadable file attached to a GitHub Release.
type ReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// ReleaseInfo holds metadata about a GitHub Release.
type ReleaseInfo struct {
	TagName    string         `json:"tag_name"`
	HTMLURL    string         `json:"html_url"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []ReleaseAsset `json:"assets"`
}

func newGitHubAPIClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("stopped after %d redirects", len(via))
			}
			if req.URL.Scheme != "https" || req.URL.User != nil {
				return fmt.Errorf("refusing unsafe redirect URL")
			}
			if port := req.URL.Port(); port != "" && port != "443" {
				return fmt.Errorf("refusing redirect to non-standard port: %q", port)
			}
			if !strings.EqualFold(req.URL.Hostname(), "api.github.com") {
				return fmt.Errorf("refusing redirect to untrusted API host: %q", req.URL.Hostname())
			}
			return nil
		},
	}
}

// FetchLatestRelease queries GitHub for the latest non-prerelease release metadata.
func FetchLatestRelease() (*ReleaseInfo, error) {
	return FetchLatestReleaseForChannel(false)
}

// FetchLatestReleaseForChannel queries GitHub for the latest release metadata.
// When includePrerelease is true, published pre-releases (e.g. v1.3.0-rc.1) are considered
// alongside stable releases and the highest semantic version is returned.
func FetchLatestReleaseForChannel(includePrerelease bool) (*ReleaseInfo, error) {
	client := newGitHubAPIClient()
	targetURL := latestReleaseURL
	if includePrerelease {
		targetURL = allReleasesURL
	}

	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GeForcePresence-Updater")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	if !includePrerelease {
		var release ReleaseInfo
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxMetadataBytes)).Decode(&release); err != nil {
			return nil, err
		}
		return &release, nil
	}

	var releases []ReleaseInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxMetadataBytes)).Decode(&releases); err != nil {
		return nil, err
	}
	best := selectLatestRelease(releases, true)
	if best == nil {
		return nil, fmt.Errorf("no published releases found")
	}
	return best, nil
}

func selectLatestRelease(releases []ReleaseInfo, includePrerelease bool) *ReleaseInfo {
	var best *ReleaseInfo
	var bestVer string
	for i := range releases {
		r := &releases[i]
		if r.Draft || strings.TrimSpace(r.TagName) == "" {
			continue
		}
		if !includePrerelease && (r.Prerelease || strings.Contains(r.TagName, "-")) {
			continue
		}
		ver := strings.TrimPrefix(strings.TrimSpace(r.TagName), "v")
		if best == nil || isNewer(bestVer, ver) {
			best = r
			bestVer = ver
		}
	}
	return best
}

// CheckForUpdate queries GitHub for the latest stable release tag and compares it to currentVersion.
// It returns the new version string if an update is available, otherwise empty string.
func CheckForUpdate(currentVersion string) (string, error) {
	return CheckForUpdateWithChannel(currentVersion, false)
}

// CheckForUpdateWithChannel queries GitHub for the latest release on the selected channel
// (stable when includePrerelease is false; stable + pre-releases when true).
func CheckForUpdateWithChannel(currentVersion string, includePrerelease bool) (string, error) {
	release, err := FetchLatestReleaseForChannel(includePrerelease)
	if err != nil {
		return "", err
	}

	latest := strings.TrimPrefix(release.TagName, "v")
	current := strings.TrimPrefix(currentVersion, "v")

	if isNewer(current, latest) {
		return release.TagName, nil
	}

	return "", nil
}

// isNewer compares two version strings (e.g., "0.1.0-beta", "1.3.0-rc.1", "1.3.0").
// It handles numeric components and dotted pre-release suffixes.
func isNewer(current, latest string) bool {
	if latest == "" || latest == current {
		return false
	}

	// Split once on "-" to separate core semver from pre-release suffix.
	cCore, cPre, cHasPre := strings.Cut(current, "-")
	lCore, lPre, lHasPre := strings.Cut(latest, "-")

	v1 := strings.Split(cCore, ".")
	v2 := strings.Split(lCore, ".")

	// Compare numeric parts
	for i := 0; i < len(v1) && i < len(v2); i++ {
		var n1, n2 int
		_, _ = fmt.Sscanf(v1[i], "%d", &n1)
		_, _ = fmt.Sscanf(v2[i], "%d", &n2)
		if n1 < n2 {
			return true
		}
		if n1 > n2 {
			return false
		}
	}

	if len(v1) < len(v2) {
		return true
	}
	if len(v1) > len(v2) {
		return false
	}

	// Equal numeric core: stable release is newer than a pre-release of the same version
	// (e.g., 1.3.0-rc.1 vs 1.3.0 -> 1.3.0 is newer).
	if cHasPre && !lHasPre {
		return true
	}
	if !cHasPre && lHasPre {
		return false
	}

	// Both have pre-release suffixes: compare dot-separated identifiers numerically when possible
	// (e.g., rc.10 > rc.2, rc.1 > beta.2).
	if cHasPre && lHasPre {
		return comparePrerelease(cPre, lPre) < 0
	}

	return false
}

func comparePrerelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		if errA == nil && errB == nil {
			if na < nb {
				return -1
			}
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
		return 1
	}
	if len(pa) < len(pb) {
		return -1
	}
	if len(pa) > len(pb) {
		return 1
	}
	return 0
}

func GetReleasesURL() string {
	return releasesPageURL
}
