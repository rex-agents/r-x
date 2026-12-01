package selfupdate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Method is how the running binaries were installed, which decides how they update.
type Method string

const (
	MethodHomebrew Method = "homebrew" // the rex-agents/tap/r-x cask: brew upgrades it
	MethodArchive  Method = "archive"  // a release archive unpacked by hand: rux update replaces the binaries
	MethodDev      Method = "dev"      // a development build (go build, go run, a snapshot): nothing to update to
)

// Cask is the Homebrew cask the release publishes (.goreleaser.yaml homebrew_casks, in
// rex-agents/homebrew-tap).
const Cask = "rex-agents/tap/r-x"

// BrewCommand is the command that updates a Homebrew install.
const BrewCommand = "brew upgrade --cask " + Cask

// UpdateCommand is the command that updates an install of this kind, or "" for none.
func UpdateCommand(m Method) string {
	switch m {
	case MethodHomebrew:
		return BrewCommand
	case MethodArchive:
		return "rux update"
	}
	return ""
}

// DefaultBrewPrefixes are where Homebrew lives when brew isn't on PATH to ask: Apple silicon,
// Intel macOS, and Linuxbrew (shared, then per-user).
var DefaultBrewPrefixes = []string{"/opt/homebrew", "/usr/local", "/home/linuxbrew/.linuxbrew"}

// DetectMethod says how a binary was installed, from paths alone. version is the build's
// version; exe is the binary's path as run (os.Executable) and resolved the same path with
// its symlinks resolved; prefixes are Homebrew prefixes (brew --prefix and the defaults).
//
// A binary is Homebrew's when it resolves into a prefix's Caskroom or Cellar (brew links
// casks' binaries from PREFIX/bin into PREFIX/Caskroom/r-x/VERSION/), or into a prefix that
// is Homebrew's alone, such as /opt/homebrew. /usr/local, Intel Homebrew's prefix, is shared
// with everything else, so a plain file in /usr/local/bin counts as an archive install.
func DetectMethod(version, exe, resolved string, prefixes []string) Method {
	if !Checkable(version) {
		return MethodDev
	}
	if resolved == "" {
		resolved = exe
	}
	resolved = filepath.Clean(resolved)
	for _, p := range prefixes {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if under(resolved, filepath.Join(p, "Caskroom")) || under(resolved, filepath.Join(p, "Cellar")) {
			return MethodHomebrew
		}
		if ownPrefix(p) && under(resolved, p) {
			return MethodHomebrew
		}
	}
	// A prefix we weren't told about: its layout still gives it away.
	if strings.Contains(resolved, "/Caskroom/") || strings.Contains(resolved, "/Cellar/") {
		return MethodHomebrew
	}
	return MethodArchive
}

// ownPrefix is a prefix only Homebrew writes to: one named for it, never /usr/local.
func ownPrefix(p string) bool {
	l := strings.ToLower(p)
	return strings.Contains(l, "homebrew") || strings.Contains(l, "linuxbrew")
}

// under reports whether path is dir or inside it.
func under(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// Install describes the running binary's install.
type Install struct {
	Method   Method
	Exe      string // the binary's real path, symlinks resolved
	Dir      string // its directory, where the other three binaries are expected
	Brew     string // the brew to run, for a Homebrew install
	Prefixes []string
}

// brewPrefix asks brew for its prefix, quickly. It returns "" when brew isn't installed.
func brewPrefix() (brew, prefix string) {
	brew, err := exec.LookPath("brew")
	if err != nil {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, brew, "--prefix").Output()
	if err != nil {
		return brew, ""
	}
	return brew, strings.TrimSpace(string(out))
}

// Detect looks at the running binary and works out its Install.
func Detect(version string) Install {
	exe, _ := os.Executable()
	resolved := exe
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		resolved = r
	}
	brew, prefix := brewPrefix()
	var prefixes []string
	if prefix != "" {
		prefixes = append(prefixes, prefix)
	}
	prefixes = append(prefixes, DefaultBrewPrefixes...)
	// Resolve the prefixes too, so a symlinked prefix (or macOS's /var → /private/var)
	// compares like the binary's resolved path.
	for _, p := range slicesClone(prefixes) {
		if r, err := filepath.EvalSymlinks(p); err == nil && r != p {
			prefixes = append(prefixes, r)
		}
	}
	in := Install{Method: DetectMethod(version, exe, resolved, prefixes), Exe: resolved, Dir: filepath.Dir(resolved), Prefixes: prefixes}
	if in.Method == MethodHomebrew {
		in.Brew = brew
		if in.Brew == "" { // not on PATH (a launchd daemon's PATH is short): the prefix's own
			for _, p := range prefixes {
				if b := filepath.Join(p, "bin", "brew"); under(resolved, p) && fileExists(b) {
					in.Brew = b
					break
				}
			}
		}
	}
	return in
}

func slicesClone(s []string) []string { return append([]string(nil), s...) }

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
