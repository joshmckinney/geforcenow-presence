package updater

import "testing"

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
