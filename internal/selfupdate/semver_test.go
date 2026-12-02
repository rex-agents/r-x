package selfupdate

import "testing"

func TestParseVersion(t *testing.T) {
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{"v1.2.3", true}, {"1.2.3", true}, {"v0.9.0-rc.1", true}, {"v1.0.0+build.5", true},
		{"v1.0.1-snapshot+abc1234", true},
		{"development", false}, {"dev", false}, {"(devel)", false}, {"", false}, {"v1.2", false},
		{"v01.2.3", false}, {"v1.2.3-", false}, {"v1.2.3-rc..1", false}, {"v1.x.3", false},
	} {
		if _, ok := ParseVersion(tc.in); ok != tc.ok {
			t.Errorf("ParseVersion(%q) ok = %v, want %v", tc.in, ok, tc.ok)
		}
	}
}

func TestCompare(t *testing.T) {
	// Each is lower than the next (semver.org's precedence example, and more).
	order := []string{"v0.9.0", "v0.10.0", "v1.0.0-alpha", "v1.0.0-alpha.1", "v1.0.0-alpha.beta", "v1.0.0-beta",
		"v1.0.0-beta.2", "v1.0.0-beta.11", "v1.0.0-rc.1", "v1.0.0", "v1.0.1", "v1.1.0", "v2.0.0"}
	for i := range order {
		for j := range order {
			a, _ := ParseVersion(order[i])
			b, _ := ParseVersion(order[j])
			want := sign(i - j)
			if got := a.Compare(b); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", order[i], order[j], got, want)
			}
		}
	}
	a, _ := ParseVersion("v1.0.0+one")
	b, _ := ParseVersion("v1.0.0+two")
	if a.Compare(b) != 0 {
		t.Error("build metadata should not affect precedence")
	}
}

func TestIsNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.9.1", "v0.9.0", true},
		{"v0.10.0", "v0.9.9", true}, // numeric, not lexical
		{"v0.9.0", "v0.9.0", false},
		{"v0.8.0", "v0.9.0", false},
		{"v1.0.0", "v1.0.0-rc.2", true},  // a release beats its prerelease
		{"v1.0.0-rc.3", "v0.9.0", false}, // prereleases are never offered
		{"v1.0.0", "development", false}, // dev builds don't nag
		{"v1.0.0", "", false},
		{"garbage", "v0.9.0", false},
	} {
		if got := IsNewer(tc.latest, tc.current); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}

func TestCheckable(t *testing.T) {
	for v, want := range map[string]bool{
		"v0.9.0": true, "v1.0.0-rc.1": true,
		"development": false, "v0.9.1-snapshot+abc123": false, "": false,
	} {
		if got := Checkable(v); got != want {
			t.Errorf("Checkable(%q) = %v, want %v", v, got, want)
		}
	}
}
