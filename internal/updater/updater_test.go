package updater

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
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

func TestSelectAsset(t *testing.T) {
	assets := []ReleaseAsset{
		{Name: "geforcenow-presence-1.1.0-1.x86_64.rpm", BrowserDownloadURL: "https://example/rpm"},
		{Name: "geforcenow-presence_1.1.0_amd64.deb", BrowserDownloadURL: "https://example/deb"},
		{Name: "geforcenow-presence-linux-amd64-v1.1.0.tar.gz", BrowserDownloadURL: "https://example/tar"},
		{Name: "SHA256SUMS", BrowserDownloadURL: "https://example/sums"},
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
