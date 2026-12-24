// Package version describes the running PiliFlow build and provides SemVer
// helpers used by the update check.
package version

import (
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
)

const (
	RepoOwner   = "ZiyuZ"
	RepoName    = "PiliFlow"
	RepoURL     = "https://github.com/ZiyuZ/PiliFlow"
	ReleasesURL = "https://github.com/ZiyuZ/PiliFlow/releases"
)

// Override is an optional build-time version override, set with
// -ldflags "-X github.com/ZiyuZ/PiliFlow/internal/version.Override=v0.2.0".
var Override string

const devVersion = "0.1.0-dev"

// Info describes the running build.
type Info struct {
	Version   string
	Commit    string
	BuildTime string
	GoVersion string
	OS        string
	Arch      string
	IsDev     bool
}

// Current returns information about the running build. The version is
// resolved from Override, then mygo.App.Version(), then "0.1.0-dev".
func Current() Info {
	ver := strings.TrimSpace(Override)
	if ver == "" {
		if v := strings.TrimSpace(mygo.App.Version()); v != "" && Normalize(v) != "0.0.0" {
			ver = v
		}
	}
	ver = Normalize(ver)
	if ver == "" {
		ver = devVersion
	}
	commit, buildTime := vcsInfo()
	return Info{
		Version:   ver,
		Commit:    commit,
		BuildTime: buildTime,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		IsDev:     strings.Contains(strings.ToLower(ver), "dev") || os.Getenv("MYGO_DEV") != "",
	}
}

func vcsInfo() (commit, buildTime string) {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "", ""
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev := strings.TrimSpace(s.Value)
			if len(rev) > 7 {
				rev = rev[:7]
			}
			commit = rev
		case "vcs.time":
			buildTime = strings.TrimSpace(s.Value)
		}
	}
	return commit, buildTime
}

// Normalize trims surrounding spaces and a leading v or V prefix.
func Normalize(v string) string {
	v = strings.TrimSpace(v)
	for len(v) > 0 && (v[0] == 'v' || v[0] == 'V') {
		v = strings.TrimSpace(v[1:])
	}
	return v
}

// IsPrerelease reports whether v carries a SemVer prerelease suffix.
func IsPrerelease(v string) bool {
	s := Normalize(v)
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	return strings.Contains(s, "-")
}

type semver struct {
	major, minor, patch int
	pre                 []string
}

func parseSemver(v string) semver {
	s := Normalize(v)
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var pre []string
	if i := strings.IndexByte(s, '-'); i >= 0 {
		prePart := s[i+1:]
		s = s[:i]
		if prePart != "" {
			pre = strings.Split(prePart, ".")
		}
	}
	parts := strings.Split(s, ".")
	var nums [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		nums[i] = parseNumeric(parts[i])
	}
	return semver{major: nums[0], minor: nums[1], patch: nums[2], pre: pre}
}

func parseNumeric(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// Compare compares two versions according to SemVer 2.0 precedence. It
// returns -1 when a < b, 0 when a == b, and +1 when a > b. Build metadata is
// ignored and a leading v/V prefix is accepted.
func Compare(a, b string) int {
	av, bv := parseSemver(a), parseSemver(b)
	if c := cmpInt(av.major, bv.major); c != 0 {
		return c
	}
	if c := cmpInt(av.minor, bv.minor); c != 0 {
		return c
	}
	if c := cmpInt(av.patch, bv.patch); c != 0 {
		return c
	}
	return comparePrerelease(av.pre, bv.pre)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func comparePrerelease(a, b []string) int {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	// A version without a prerelease suffix has higher precedence.
	if len(a) == 0 {
		return 1
	}
	if len(b) == 0 {
		return -1
	}
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if c := compareIdentifier(a[i], b[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	default:
		return 0
	}
}

func compareIdentifier(a, b string) int {
	an, aNumeric := numericID(a)
	bn, bNumeric := numericID(b)
	switch {
	case aNumeric && bNumeric:
		// Compare arbitrary-length digit strings without overflow.
		if len(an) != len(bn) {
			if len(an) < len(bn) {
				return -1
			}
			return 1
		}
		return strings.Compare(an, bn)
	case aNumeric:
		// Numeric identifiers always have lower precedence than non-numeric.
		return -1
	case bNumeric:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// numericID reports whether s is a non-empty run of ASCII digits and returns
// it without leading zeros so numeric comparison works by length then bytes.
func numericID(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return "", false
		}
	}
	s = strings.TrimLeft(s, "0")
	if s == "" {
		s = "0"
	}
	return s, true
}

// IsNewer reports whether remote is a newer version than current.
func IsNewer(remote, current string) bool {
	return Compare(remote, current) > 0
}
