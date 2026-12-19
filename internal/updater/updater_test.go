package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp/armor"
	openpgp "github.com/ProtonMail/go-crypto/openpgp/v2"
)

func TestIsNewer(t *testing.T) {
	tests := []struct {
		name    string
		current string
		latest  string
		want    bool
	}{
		{"beta to 1.0.0 stable", "0.4.1-beta", "1.0.0", true},
		{"beta to 1.0.0-rc1", "0.4.1-beta", "1.0.0-rc1", true},
		{"dirty beta commit to 1.0.0", "0.4.1-beta-10-g7d64de4", "1.0.0", true},
		{"rc1 to 1.0.0 stable", "1.0.0-rc1", "1.0.0", true},
		{"beta to rc1 same base", "1.0.0-beta", "1.0.0-rc1", true},
		{"dev to 1.0.0", "dev", "1.0.0", true},
		{"equal stable versions", "1.0.0", "1.0.0", false},
		{"equal prerelease versions", "1.0.0-rc1", "1.0.0-rc1", false},
		{"downgrade stable to older", "1.0.0", "0.4.1-beta", false},
		{"stable to prerelease same base", "1.0.0", "1.0.0-rc1", false},
		{"stable 1.2.1 to 1.3.0-rc.1", "1.2.1", "1.3.0-rc.1", true},
		{"rc.1 to rc.2", "1.3.0-rc.1", "1.3.0-rc.2", true},
		{"rc.2 to rc.10 numeric", "1.3.0-rc.2", "1.3.0-rc.10", true},
		{"rc.10 to rc.2 no downgrade", "1.3.0-rc.10", "1.3.0-rc.2", false},
		{"rc.1 to stable 1.3.0", "1.3.0-rc.1", "1.3.0", true},
		{"empty latest", "0.4.1-beta", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isNewer(tt.current, tt.latest); got != tt.want {
				t.Errorf("isNewer(%q, %q) = %v, want %v", tt.current, tt.latest, got, tt.want)
			}
		})
	}
}

func TestSelectLatestReleaseAndChannels(t *testing.T) {
	if NormalizeChannel("beta") != ChannelBeta || !IsBetaChannel("BETA") || !IsBetaChannel("rc") {
		t.Fatal("expected beta channel normalization to match beta/rc")
	}
	if NormalizeChannel("") != ChannelStable || IsBetaChannel("stable") {
		t.Fatal("expected empty/stable to normalize to stable")
	}

	releases := []ReleaseInfo{
		{TagName: "v1.3.0-rc.2", Prerelease: true, Draft: true}, // draft ignored
		{TagName: "v1.2.2", Prerelease: false},                  // latest stable
		{TagName: "v1.3.0-rc.1", Prerelease: true},              // newer prerelease
		{TagName: "v1.2.1", Prerelease: false},                  // older stable
	}

	stable := selectLatestRelease(releases, false)
	if stable == nil || stable.TagName != "v1.2.2" {
		t.Fatalf("stable channel selected %+v, want v1.2.2", stable)
	}

	beta := selectLatestRelease(releases, true)
	if beta == nil || beta.TagName != "v1.3.0-rc.1" {
		t.Fatalf("beta channel selected %+v, want v1.3.0-rc.1", beta)
	}

	// Once v1.3.0 stable ships, beta channel picks v1.3.0 over v1.3.0-rc.1
	releases = append(releases, ReleaseInfo{TagName: "v1.3.0", Prerelease: false})
	betaAfterStable := selectLatestRelease(releases, true)
	if betaAfterStable == nil || betaAfterStable.TagName != "v1.3.0" {
		t.Fatalf("beta channel after stable selected %+v, want v1.3.0", betaAfterStable)
	}
}

func TestSelectAsset(t *testing.T) {
	assets := []ReleaseAsset{
		{Name: "geforcenow-presence-1.1.0-1.x86_64.rpm", BrowserDownloadURL: "https://example/rpm"},
		{Name: "geforcenow-presence_1.1.0_amd64.deb", BrowserDownloadURL: "https://example/deb"},
		{Name: "geforcenow-presence-linux-amd64-v1.1.0.tar.gz", BrowserDownloadURL: "https://example/tar"},
		{Name: "SHA256SUMS", BrowserDownloadURL: "https://example/sums"},
		{Name: "SHA256SUMS.asc", BrowserDownloadURL: "https://example/sums.asc"},
	}

	rpm, sums := SelectAsset(assets, InstallRPM)
	if rpm == nil || rpm.Name != "geforcenow-presence-1.1.0-1.x86_64.rpm" || sums == nil {
		t.Fatalf("SelectAsset(RPM) = (%+v, %+v)", rpm, sums)
	}

	deb, _ := SelectAsset(assets, InstallDEB)
	if deb == nil || deb.Name != "geforcenow-presence_1.1.0_amd64.deb" {
		t.Fatalf("SelectAsset(DEB) = %+v", deb)
	}

	loc, _ := SelectAsset(assets, InstallLocal)
	if loc == nil || loc.Name != "geforcenow-presence-linux-amd64-v1.1.0.tar.gz" {
		t.Fatalf("SelectAsset(Local) = %+v", loc)
	}

	sig := SelectChecksumsSignature(assets)
	if sig == nil || sig.Name != "SHA256SUMS.asc" {
		t.Fatalf("SelectChecksumsSignature() = %+v, want SHA256SUMS.asc", sig)
	}
}

func TestParseAndVerifySHA256(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "sample.rpm")
	payload := []byte("signed-rpm-payload-bytes")
	if err := os.WriteFile(filePath, payload, 0644); err != nil {
		t.Fatalf("write sample: %v", err)
	}

	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	parsed := ParseSHA256Sums(hexSum + "  sample.rpm\n" + hexSum + " *other.deb\n")
	if parsed["sample.rpm"] != hexSum || parsed["other.deb"] != hexSum {
		t.Fatalf("ParseSHA256Sums unexpected map: %+v", parsed)
	}

	if err := VerifyFileSHA256(filePath, hexSum); err != nil {
		t.Fatalf("VerifyFileSHA256 valid hash failed: %v", err)
	}

	badHash := "0000000000000000000000000000000000000000000000000000000000000000"
	if err := VerifyFileSHA256(filePath, badHash); err == nil {
		t.Fatal("expected VerifyFileSHA256 to reject tampered hash")
	}
}

func TestEmbeddedPublicKeyMatchesRepoRoot(t *testing.T) {
	repoKeyPath := filepath.Join("..", "..", "RPM-GPG-KEY-geforcenow-presence")
	repoKey, err := os.ReadFile(repoKeyPath)
	if err != nil {
		t.Fatalf("read repo signing key %s: %v", repoKeyPath, err)
	}
	if !bytes.Equal(embeddedSigningKey, repoKey) {
		t.Fatal("internal/updater/release-signing-key.asc is out of sync with RPM-GPG-KEY-geforcenow-presence")
	}

	keyring, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(embeddedSigningKey))
	if err != nil {
		t.Fatalf("parse embedded release signing key: %v", err)
	}
	if len(keyring) != 1 || keyring[0].PrimaryKey == nil {
		t.Fatalf("expected 1 primary signing key, got %d", len(keyring))
	}
	gotFpr := strings.ToUpper(hex.EncodeToString(keyring[0].PrimaryKey.Fingerprint))
	if gotFpr != expectedSigningKeyFingerprint {
		t.Fatalf("embedded key fingerprint = %s, want %s", gotFpr, expectedSigningKeyFingerprint)
	}
}

func TestVerifyDetachedPGPSignature(t *testing.T) {
	entity, err := openpgp.NewEntity("Test Release Signer", "", "test@example.com", nil)
	if err != nil {
		t.Fatalf("create test PGP entity: %v", err)
	}
	otherEntity, err := openpgp.NewEntity("Untrusted Signer", "", "other@example.com", nil)
	if err != nil {
		t.Fatalf("create untrusted PGP entity: %v", err)
	}

	armorPub := func(e *openpgp.Entity) []byte {
		var buf bytes.Buffer
		w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
		if err != nil {
			t.Fatalf("armor public key: %v", err)
		}
		if err := e.Serialize(w); err != nil {
			t.Fatalf("serialize public key: %v", err)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("close armor writer: %v", err)
		}
		return buf.Bytes()
	}

	pubKey := armorPub(entity)
	otherPubKey := armorPub(otherEntity)

	message := []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef  geforcenow-presence.tar.gz\n")
	var sigBuf bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&sigBuf, []*openpgp.Entity{entity}, bytes.NewReader(message), nil); err != nil {
		t.Fatalf("sign message: %v", err)
	}

	if err := VerifyDetachedPGPSignature(message, sigBuf.Bytes(), pubKey); err != nil {
		t.Fatalf("VerifyDetachedPGPSignature valid signature failed: %v", err)
	}

	tampered := append([]byte(nil), message...)
	tampered[0] = 'f'
	if err := VerifyDetachedPGPSignature(tampered, sigBuf.Bytes(), pubKey); err == nil {
		t.Fatal("expected VerifyDetachedPGPSignature to reject tampered message")
	}

	if err := VerifyDetachedPGPSignature(message, sigBuf.Bytes(), otherPubKey); err == nil {
		t.Fatal("expected VerifyDetachedPGPSignature to reject signature from untrusted key")
	}

	if err := VerifyDetachedPGPSignature(message, []byte("not-a-signature"), pubKey); err == nil {
		t.Fatal("expected VerifyDetachedPGPSignature to reject malformed signature")
	}
}

func TestValidateAssetMatchesReleaseTag(t *testing.T) {
	valid := []struct {
		asset  string
		tag    string
		method InstallMethod
	}{
		{"geforcenow-presence-linux-amd64-v1.2.0.tar.gz", "v1.2.0", InstallLocal},
		{"geforcenow-presence_1.2.0_amd64.deb", "v1.2.0", InstallDEB},
		{"geforcenow-presence-1.2.0-1.x86_64.rpm", "v1.2.0", InstallRPM},
		{"geforcenow-presence_1.2.0.beta_amd64.deb", "v1.2.0-beta", InstallDEB},
		{"geforcenow-presence-1.2.0.beta-1.x86_64.rpm", "v1.2.0-beta", InstallRPM},
		{"geforcenow-presence-linux-amd64-v1.3.0-rc.1.tar.gz", "v1.3.0-rc.1", InstallLocal},
		{"geforcenow-presence_1.3.0.rc.1_amd64.deb", "v1.3.0-rc.1", InstallDEB},
		{"geforcenow-presence-1.3.0.rc.1-1.x86_64.rpm", "v1.3.0-rc.1", InstallRPM},
	}
	for _, tt := range valid {
		if err := validateAssetMatchesReleaseTag(tt.asset, tt.tag, tt.method); err != nil {
			t.Errorf("validateAssetMatchesReleaseTag(%q, %q, %s) failed: %v", tt.asset, tt.tag, tt.method, err)
		}
	}

	// Reject signed older artifact replayed under a spoofed newer tag (downgrade attack)
	invalid := []struct {
		asset  string
		tag    string
		method InstallMethod
	}{
		{"geforcenow-presence-linux-amd64-v1.1.0.tar.gz", "v9.9.9", InstallLocal},
		{"geforcenow-presence_1.1.0_amd64.deb", "v9.9.9", InstallDEB},
		{"geforcenow-presence-1.1.0-1.x86_64.rpm", "v9.9.9", InstallRPM},
		{"geforcenow-presence-linux-amd64-v1.2.0.tar.gz", "", InstallLocal},
	}
	for _, tt := range invalid {
		if err := validateAssetMatchesReleaseTag(tt.asset, tt.tag, tt.method); err == nil {
			t.Errorf("validateAssetMatchesReleaseTag(%q, %q, %s) succeeded, want error", tt.asset, tt.tag, tt.method)
		}
	}
}

func TestValidateReleaseDownloadURL(t *testing.T) {
	valid := "https://github.com/joshmckinney/geforcenow-presence/releases/download/v1.1.0/SHA256SUMS"
	if err := validateReleaseDownloadURL(valid, "v1.1.0"); err != nil {
		t.Fatalf("validateReleaseDownloadURL(%q) failed: %v", valid, err)
	}

	invalid := []struct {
		raw string
		tag string
	}{
		{"http://github.com/joshmckinney/geforcenow-presence/releases/download/v1.1.0/SHA256SUMS", "v1.1.0"},
		{"https://evil.example.com/joshmckinney/geforcenow-presence/releases/download/v1.1.0/SHA256SUMS", "v1.1.0"},
		{"https://github.com/other/repo/releases/download/v1.1.0/SHA256SUMS", "v1.1.0"},
		{"https://github.com/joshmckinney/geforcenow-presence/releases/download/v1.1.0/../../evil", "v1.1.0"},
		{"https://user:pass@github.com/joshmckinney/geforcenow-presence/releases/download/v1.1.0/SHA256SUMS", "v1.1.0"},
		{"https://github.com/joshmckinney/geforcenow-presence/releases/download/v1.0.0/SHA256SUMS", "v1.1.0"},
	}
	for _, tt := range invalid {
		if err := validateReleaseDownloadURL(tt.raw, tt.tag); err == nil {
			t.Errorf("validateReleaseDownloadURL(%q, %q) succeeded, want error", tt.raw, tt.tag)
		}
	}
}

func TestValidateRedirectURL(t *testing.T) {
	allowed := []string{
		"https://objects.githubusercontent.com/github-production-release-asset-2e65be/asset",
		"https://release-assets.githubusercontent.com/github-production-release-asset/asset",
		"https://github.com/joshmckinney/geforcenow-presence/releases/download/v1.1.0/asset",
		"https://objects.githubusercontent.com:443/asset",
	}
	for _, raw := range allowed {
		u, _ := url.Parse(raw)
		if err := validateRedirectURL(&http.Request{URL: u}, nil); err != nil {
			t.Errorf("validateRedirectURL(%q) failed: %v", raw, err)
		}
	}

	rejected := []string{
		"http://objects.githubusercontent.com/asset",
		"https://evil.example.com/asset",
		"https://githubusercontent.com.evil.com/asset",
		"https://objects.githubusercontent.com:8443/asset",
	}
	for _, raw := range rejected {
		u, _ := url.Parse(raw)
		if err := validateRedirectURL(&http.Request{URL: u}, nil); err == nil {
			t.Errorf("validateRedirectURL(%q) succeeded, want error", raw)
		}
	}
}

func TestExtractAndReplaceLocal(t *testing.T) {
	tmpDir := t.TempDir()
	exePath := filepath.Join(tmpDir, "geforcenow-presence")
	if err := os.WriteFile(exePath, []byte("old-binary"), 0755); err != nil {
		t.Fatalf("write old binary: %v", err)
	}

	tarPath := filepath.Join(tmpDir, "release.tar.gz")
	f, err := os.Create(tarPath)
	if err != nil {
		t.Fatalf("create archive: %v", err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	newBin := []byte("new-binary-v1.1.0")
	if err := tw.WriteHeader(&tar.Header{
		Name: "geforcenow-presence-v1.1.0/geforcenow-presence",
		Mode: 0755,
		Size: int64(len(newBin)),
	}); err != nil {
		t.Fatalf("write tar header: %v", err)
	}
	if _, err := tw.Write(newBin); err != nil {
		t.Fatalf("write tar payload: %v", err)
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()

	if err := extractAndReplaceLocal(tarPath, exePath); err != nil {
		t.Fatalf("extractAndReplaceLocal failed: %v", err)
	}

	got, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("read replaced binary: %v", err)
	}
	if string(got) != string(newBin) {
		t.Fatalf("replaced binary = %q, want %q", string(got), string(newBin))
	}
}

func TestExtractAndReplaceLocalUpdatesLangAndRejectsZipSlip(t *testing.T) {
	xdgData := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdgData)
	langDir := filepath.Join(xdgData, "geforcenow-presence", "lang")
	if err := os.MkdirAll(langDir, 0755); err != nil {
		t.Fatalf("mkdir langDir: %v", err)
	}

	buildTar := func(entries map[string][]byte) string {
		tarPath := filepath.Join(t.TempDir(), "release.tar.gz")
		f, err := os.Create(tarPath)
		if err != nil {
			t.Fatalf("create archive: %v", err)
		}
		gz := gzip.NewWriter(f)
		tw := tar.NewWriter(gz)
		for name, body := range entries {
			if err := tw.WriteHeader(&tar.Header{
				Name: name,
				Mode: 0644,
				Size: int64(len(body)),
			}); err != nil {
				t.Fatalf("write tar header %s: %v", name, err)
			}
			if _, err := tw.Write(body); err != nil {
				t.Fatalf("write tar body %s: %v", name, err)
			}
		}
		_ = tw.Close()
		_ = gz.Close()
		_ = f.Close()
		return tarPath
	}

	exePath := filepath.Join(t.TempDir(), "geforcenow-presence")
	if err := os.WriteFile(exePath, []byte("old"), 0755); err != nil {
		t.Fatalf("write exe: %v", err)
	}

	goodTar := buildTar(map[string][]byte{
		"geforcenow-presence-v1.2.1/geforcenow-presence": []byte("new-bin"),
		"geforcenow-presence-v1.2.1/lang/pt-BR.json":     []byte(`{"ok":"OK"}`),
		"geforcenow-presence-v1.2.1/lang/bad.name.json":  []byte(`{"ignored":true}`),
	})
	if err := extractAndReplaceLocal(goodTar, exePath); err != nil {
		t.Fatalf("extractAndReplaceLocal valid archive failed: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(langDir, "pt-BR.json")); err != nil || string(data) != `{"ok":"OK"}` {
		t.Fatalf("pt-BR.json not updated: data=%q err=%v", string(data), err)
	}
	if _, err := os.Stat(filepath.Join(langDir, "bad.name.json")); !os.IsNotExist(err) {
		t.Fatal("unsafe locale filename bad.name.json should not be written")
	}

	badTar := buildTar(map[string][]byte{
		"geforcenow-presence-v1.2.1/lang/../../escape.json": []byte(`{"evil":true}`),
		"geforcenow-presence-v1.2.1/geforcenow-presence":    []byte("new-bin"),
	})
	if err := extractAndReplaceLocal(badTar, exePath); err == nil {
		t.Fatal("extractAndReplaceLocal succeeded on archive containing '..', want error")
	}
	if _, err := os.Stat(filepath.Join(xdgData, "escape.json")); !os.IsNotExist(err) {
		t.Fatal("escape.json was written outside langDir")
	}
}
