package version

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestRepositoryConstants(t *testing.T) {
	if RepoOwner != "ZiyuZ" || RepoName != "PiliFlow" {
		t.Fatalf("unexpected repo identity: %s/%s", RepoOwner, RepoName)
	}
	if RepoURL != "https://github.com/ZiyuZ/PiliFlow" {
		t.Fatalf("unexpected repo url: %s", RepoURL)
	}
	if ReleasesURL != "https://github.com/ZiyuZ/PiliFlow/releases" {
		t.Fatalf("unexpected releases url: %s", ReleasesURL)
	}
}

func TestNormalizeAndPrerelease(t *testing.T) {
	cases := map[string]string{
		"  v0.2.0 ": "0.2.0",
		"V1.0.0":    "1.0.0",
		"0.1.0":     "0.1.0",
		"":          "",
		"  ":        "",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}

	pre := []string{"0.2.0-rc.1", "v0.1.0-dev", "1.0.0-alpha", "1.0.0-beta.2"}
	for _, v := range pre {
		if !IsPrerelease(v) {
			t.Errorf("IsPrerelease(%q) = false, want true", v)
		}
	}
	stable := []string{"0.2.0", "v0.1.0", "1.2.3+build.7", ""}
	for _, v := range stable {
		if IsPrerelease(v) {
			t.Errorf("IsPrerelease(%q) = true, want false", v)
		}
	}
}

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

func TestCurrentResolution(t *testing.T) {
	oldOverride := Override
	oldAppVersion := mygo.App.Version()
	t.Cleanup(func() {
		Override = oldOverride
		mygo.App.SetVersion(oldAppVersion)
	})
	t.Setenv("MYGO_DEV", "")

	Override = "v1.2.3"
	mygo.App.SetVersion("9.9.9")
	info := Current()
	if info.Version != "1.2.3" || info.IsDev {
		t.Fatalf("Override should win: %+v", info)
	}
	if info.GoVersion != runtime.Version() || info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		t.Fatalf("runtime info mismatch: %+v", info)
	}
	if len(info.Commit) > 7 {
		t.Fatalf("commit not trimmed to 7 chars: %q", info.Commit)
	}

	Override = ""
	mygo.App.SetVersion("v2.0.0-rc.1")
	info = Current()
	if info.Version != "2.0.0-rc.1" || info.IsDev {
		t.Fatalf("app version resolution failed: %+v", info)
	}

	mygo.App.SetVersion("0.0.0")
	info = Current()
	if info.Version != "0.1.0-dev" || !info.IsDev {
		t.Fatalf("fallback dev version failed: %+v", info)
	}

	mygo.App.SetVersion("")
	Override = "0.2.0-dev"
	if info = Current(); info.Version != "0.2.0-dev" || !info.IsDev {
		t.Fatalf("dev version not marked dev: %+v", info)
	}

	Override = "0.2.0"
	t.Setenv("MYGO_DEV", "1")
	if info = Current(); info.Version != "0.2.0" || !info.IsDev {
		t.Fatalf("MYGO_DEV not honored: %+v", info)
	}
	if !strings.HasPrefix(runtime.Version(), "go") && runtime.Version() == "" {
		t.Fatal("runtime version missing")
	}
	if os.Getenv("MYGO_DEV") == "" {
		t.Fatal("test environment did not set MYGO_DEV")
	}
}
