package version

import "testing"

func TestSemVerCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.1.0", 0},
		{"0.1.0", "v0.1.0", 0},
		{"V0.1.0", "0.1.0", 0},
		{"1.2.3", "1.2.3+build.5", 0},
		{"0.1.0", "0.2.0", -1},
		{"0.2.0", "0.1.0", 1},
		{"0.9.9", "1.0.0", -1},
		{"0.1.2", "0.1.10", -1},

		// Stable releases outrank prereleases of the same version.
		{"0.2.0", "0.2.0-rc.1", 1},
		{"0.2.0-rc.1", "0.2.0", -1},
		{"0.1.0", "0.1.0-dev", 1},
		{"0.1.0-dev", "0.1.0", -1},

		// Prerelease identifiers follow SemVer ordering.
		{"0.2.0-rc.1", "0.2.0-beta.2", 1},
		{"0.2.0-beta.2", "0.2.0-beta.1", 1},
		{"0.2.0-beta.1", "0.2.0-alpha.10", 1},
		{"0.2.0-alpha.10", "0.2.0-alpha.2", 1},
		{"0.2.0-alpha.2", "0.2.0-alpha.10", -1},
		{"0.2.0-alpha.10", "0.2.0-alpha.10", 0},

		// Numeric identifiers sort before alphanumeric identifiers.
		{"0.2.0-alpha.1", "0.2.0-alpha.beta", -1},
		{"0.2.0-alpha.beta", "0.2.0-alpha.1", 1},
		{"0.2.0-alpha.beta", "0.2.0-alpha.alpha", 1},

		// A longer prerelease identifier list outranks its prefix.
		{"0.2.0-alpha.1", "0.2.0-alpha", 1},
		{"0.2.0-alpha", "0.2.0-alpha.1", -1},

		// Release candidates of a newer version beat older stable releases.
		{"0.3.0-alpha.1", "0.2.0", 1},
		{"0.2.0", "0.3.0-alpha.1", -1},
	}
	for _, tc := range cases {
		if got := Compare(tc.a, tc.b); got != tc.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
		if got := Compare(tc.b, tc.a); got != -tc.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tc.b, tc.a, got, -tc.want)
		}
	}
}

func TestIsNewer(t *testing.T) {
	cases := []struct {
		remote, current string
		want            bool
	}{
		{"0.2.0", "0.1.0", true},
		{"v0.2.0", "0.1.0", true},
		{"0.2.0", "0.2.0", false},
		{"0.1.0", "0.2.0", false},
		{"0.1.0", "0.1.0-dev", true},
		{"0.1.0-dev", "0.1.0", false},
		{"0.1.0-dev", "0.1.0-dev", false},
		{"0.2.0-rc.1", "0.2.0-beta.2", true},
		{"0.2.0-beta.2", "0.2.0-rc.1", false},
		{"0.2.0", "0.2.0-rc.1", true},
		{"0.2.0-alpha.10", "0.2.0-alpha.2", true},
		{"0.2.0-alpha.2", "0.2.0-alpha.10", false},
		{"0.3.0-alpha.1", "0.2.0", true},
	}
	for _, tc := range cases {
		if got := IsNewer(tc.remote, tc.current); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.remote, tc.current, got, tc.want)
		}
	}
}
