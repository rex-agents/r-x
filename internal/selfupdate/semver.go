package selfupdate

import (
	"strconv"
	"strings"
)

// Version is a parsed semantic version: vMAJOR.MINOR.PATCH[-PRERELEASE][+BUILD].
type Version struct {
	Major, Minor, Patch int
	Pre                 []string // prerelease identifiers, such as ["rc", "1"]; nil for a release
}

// ParseVersion parses a semantic version with or without its leading v. ok is false for
// anything else, such as "development", "dev" or "(devel)".
func ParseVersion(s string) (v Version, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 { // build metadata doesn't count
		s = s[:i]
	}
	core, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Version{}, false
	}
	nums := [3]int{}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p == "" || (len(p) > 1 && p[0] == '0') {
			return Version{}, false
		}
		nums[i] = n
	}
	v = Version{Major: nums[0], Minor: nums[1], Patch: nums[2]}
	if hasPre {
		if pre == "" {
			return Version{}, false
		}
		v.Pre = strings.Split(pre, ".")
		for _, id := range v.Pre {
			if id == "" {
				return Version{}, false
			}
		}
	}
	return v, true
}

// Prerelease reports whether v is a prerelease, such as v1.2.0-rc.1 or a snapshot.
func (v Version) Prerelease() bool { return len(v.Pre) > 0 }

// Compare orders versions by semver precedence: -1, 0 or 1.
func (v Version) Compare(o Version) int {
	for _, d := range [3]int{v.Major - o.Major, v.Minor - o.Minor, v.Patch - o.Patch} {
		if d != 0 {
			return sign(d)
		}
	}
	// A release outranks its prereleases.
	switch {
	case len(v.Pre) == 0 && len(o.Pre) == 0:
		return 0
	case len(v.Pre) == 0:
		return 1
	case len(o.Pre) == 0:
		return -1
	}
	for i := 0; i < len(v.Pre) && i < len(o.Pre); i++ {
		a, b := v.Pre[i], o.Pre[i]
		na, aerr := strconv.Atoi(a)
		nb, berr := strconv.Atoi(b)
		switch {
		case aerr == nil && berr == nil:
			if na != nb {
				return sign(na - nb)
			}
		case aerr == nil: // numeric identifiers sort before alphanumeric ones
			return -1
		case berr == nil:
			return 1
		default:
			if c := strings.Compare(a, b); c != 0 {
				return c
			}
		}
	}
	return sign(len(v.Pre) - len(o.Pre))
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// IsNewer reports whether latest is a newer release than current, for nagging about it. A
// current that isn't a version (a development build) is never behind, and a prerelease
// latest is never offered.
func IsNewer(latest, current string) bool {
	l, ok := ParseVersion(latest)
	if !ok || l.Prerelease() {
		return false
	}
	c, ok := ParseVersion(current)
	if !ok {
		return false
	}
	return l.Compare(c) > 0
}

// Checkable reports whether a build with this version should look for updates: a release or
// a prerelease, not a development or snapshot build.
func Checkable(version string) bool {
	v, ok := ParseVersion(version)
	if !ok {
		return false
	}
	for _, id := range v.Pre {
		if id == "snapshot" || strings.HasPrefix(id, "snapshot") || id == "dev" || id == "dirty" {
			return false
		}
	}
	return true
}
