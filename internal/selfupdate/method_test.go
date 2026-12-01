package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectMethod(t *testing.T) {
	brew := DefaultBrewPrefixes
	for _, tc := range []struct {
		name               string
		version, exe, real string
		prefixes           []string
		want               Method
	}{
		{"apple silicon cask symlink", "v0.9.0", "/opt/homebrew/bin/rux", "/opt/homebrew/Caskroom/r-x/0.9.0/rux", brew, MethodHomebrew},
		{"intel cask symlink", "v0.9.0", "/usr/local/bin/rux", "/usr/local/Caskroom/r-x/0.9.0/rux", brew, MethodHomebrew},
		{"linuxbrew cask", "v0.9.0", "/home/linuxbrew/.linuxbrew/bin/rux", "/home/linuxbrew/.linuxbrew/Caskroom/r-x/0.9.0/rux", brew, MethodHomebrew},
		{"per-user linuxbrew, reported by brew --prefix", "v0.9.0", "/home/me/.linuxbrew/bin/rux", "/home/me/.linuxbrew/Caskroom/r-x/0.9.0/rux", []string{"/home/me/.linuxbrew"}, MethodHomebrew},
		{"a formula in the Cellar", "v0.9.0", "/usr/local/bin/rux", "/usr/local/Cellar/r-x/0.9.0/bin/rux", brew, MethodHomebrew},
		{"anywhere under /opt/homebrew", "v0.9.0", "/opt/homebrew/bin/rux", "/opt/homebrew/bin/rux", brew, MethodHomebrew},
		{"custom prefix we weren't told about", "v0.9.0", "/tools/brew/bin/rux", "/tools/brew/Caskroom/r-x/0.9.0/rux", nil, MethodHomebrew},
		{"archive in /usr/local/bin (Intel brew's prefix, but not brew's)", "v0.9.0", "/usr/local/bin/rux", "/usr/local/bin/rux", brew, MethodArchive},
		{"archive in ~/.local/bin", "v0.9.0", "/home/me/.local/bin/rux", "/home/me/.local/bin/rux", brew, MethodArchive},
		{"symlink out of a brew bin into an archive dir", "v0.9.0", "/opt/homebrew/bin/rux", "/home/me/r-x/rux", brew, MethodArchive},
		{"symlink into the Caskroom from elsewhere", "v0.9.0", "/home/me/bin/rux", "/opt/homebrew/Caskroom/r-x/0.9.0/rux", brew, MethodHomebrew},
		{"prefix name match isn't a path match", "v0.9.0", "/opt/homebrewer/rux", "/opt/homebrewer/rux", brew, MethodArchive},
		{"dev build, even in brew's prefix", "development", "/opt/homebrew/bin/rux", "/opt/homebrew/Caskroom/r-x/0.9.0/rux", brew, MethodDev},
		{"snapshot build", "v0.9.1-snapshot+abc", "/usr/local/bin/rux", "/usr/local/bin/rux", brew, MethodDev},
		{"go run", "development", "/tmp/go-build123/b001/exe/rux", "", brew, MethodDev},
		{"no resolved path", "v0.9.0", "/usr/local/bin/rux", "", brew, MethodArchive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectMethod(tc.version, tc.exe, tc.real, tc.prefixes); got != tc.want {
				t.Errorf("DetectMethod(%q, %q, %q) = %s, want %s", tc.version, tc.exe, tc.real, got, tc.want)
			}
		})
	}
}

// A real symlink, the way brew links a cask's binary, resolved on a real filesystem (on
// macOS t.TempDir is under /var, a symlink to /private/var, so both sides are resolved).
func TestDetectMethodRealSymlink(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "homebrew")
	cask := filepath.Join(prefix, "Caskroom", "r-x", "0.9.0")
	bin := filepath.Join(prefix, "bin")
	for _, d := range []string{cask, bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cask, "rux"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(bin, "rux")
	if err := os.Symlink(filepath.Join(cask, "rux"), link); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}
	realPrefix, _ := filepath.EvalSymlinks(prefix)
	if got := DetectMethod("v0.9.0", link, real, []string{realPrefix}); got != MethodHomebrew {
		t.Errorf("got %s for %s → %s", got, link, real)
	}
	// Unresolved prefix, resolved binary (the /var vs /private/var mismatch): the Caskroom
	// segment still identifies it.
	if got := DetectMethod("v0.9.0", link, real, []string{prefix}); got != MethodHomebrew {
		t.Errorf("got %s with an unresolved prefix", got)
	}
}

func TestUpdateCommand(t *testing.T) {
	if UpdateCommand(MethodHomebrew) != "brew upgrade --cask rex-agents/tap/r-x" || UpdateCommand(MethodArchive) != "rux update" || UpdateCommand(MethodDev) != "" {
		t.Error("unexpected update commands")
	}
}
