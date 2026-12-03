package rux

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/rex-agents/r-x/internal/selfupdate"
)

// Guests run the rux for their OS and architecture as the runner: Linux for containers and
// Linux VMs, macOS for macOS VMs. The server serves, in order: this binary when the guest
// matches the host, the --runner-bin override (Linux only), rux-OS-ARCH beside this binary
// (development builds), or rux from this version's release, downloaded once, checked
// against the release's checksums and cached in the data directory.

var runnerMu sync.Mutex

// guestArch maps uname -m or GOARCH to the release's architecture names.
func guestArch(s string) string {
	switch strings.TrimSpace(strings.ToLower(s)) {
	case "x86_64", "amd64":
		return "amd64"
	default:
		return "arm64"
	}
}

// guestOS maps uname -s or GOOS to the release's OS names.
func guestOS(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), "darwin") {
		return "darwin"
	}
	return "linux"
}

func (s *server) runnerCandidates(goos, arch string) []string {
	if goos == runtime.GOOS && arch == runtime.GOARCH {
		return []string{s.selfBin}
	}
	if s.runnerBin != "" && goos == "linux" {
		return []string{s.runnerBin}
	}
	name := "rux-" + goos + "-" + arch
	return []string{
		filepath.Join(filepath.Dir(s.selfBin), name),
		filepath.Join(s.dataDir, "runner", Version, name),
	}
}

// runnerFor is the runner binary for goos and arch, fetching it from the release when needed.
func (s *server) runnerFor(goos, arch string) (string, error) {
	if s.backend == "local" {
		return s.selfBin, nil
	}
	candidates := s.runnerCandidates(goos, arch)
	for _, p := range candidates {
		if isExecutable(p) {
			return p, nil
		}
	}
	if len(candidates) == 1 {
		return "", fmt.Errorf("the runner binary %s doesn't exist", candidates[0])
	}
	runnerMu.Lock()
	defer runnerMu.Unlock()
	cached := candidates[len(candidates)-1]
	if isExecutable(cached) {
		return cached, nil
	}
	if err := selfupdate.FetchBinary(Version, goos, arch, "rux", cached); err != nil {
		return "", fmt.Errorf("no rux for %s/%s guests (%v). For a development build, put one beside rux: "+
			"GOOS=%s GOARCH=%s CGO_ENABLED=0 go build -o %s ./cmd/rux", goos, arch, err, goos, arch, candidates[0])
	}
	return cached, nil
}

var (
	versionMu    sync.Mutex
	versionCache = map[string]string{}
)

// runnerVersions are the hashes of the runner binaries this server serves now. A runner
// reporting another one is upgraded.
func (s *server) runnerVersions() map[string]bool {
	out := map[string]bool{}
	if s.backend == "local" {
		out[fileVersion(s.selfBin)] = true
		return out
	}
	versionMu.Lock()
	defer versionMu.Unlock()
	for _, target := range [][2]string{{"linux", "arm64"}, {"linux", "amd64"}, {"darwin", "arm64"}, {"darwin", "amd64"}} {
		for _, p := range s.runnerCandidates(target[0], target[1]) {
			info, err := os.Stat(p)
			if err != nil {
				continue
			}
			key := fmt.Sprintf("%s@%d@%d", p, info.Size(), info.ModTime().UnixNano())
			if _, ok := versionCache[key]; !ok {
				versionCache[key] = fileVersion(p)
			}
			if v := versionCache[key]; v != "" {
				out[v] = true
			}
			break
		}
	}
	return out
}

var (
	sumMu    sync.Mutex
	sumCache = map[string]string{}
)

// fileSum is the SHA-256 of the file at path, in hex, cached by its size and modification
// time; "" when it can't be read.
func fileSum(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	key := fmt.Sprintf("%s@%d@%d", path, info.Size(), info.ModTime().UnixNano())
	sumMu.Lock()
	sum, ok := sumCache[key]
	sumMu.Unlock()
	if ok {
		return sum
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	sum = hex.EncodeToString(h.Sum(nil))
	sumMu.Lock()
	sumCache[key] = sum
	sumMu.Unlock()
	return sum
}

// runnerSums are the SHA-256s of the runner binaries a guest of runtime may download from
// /dl/rux-runner, keyed OS/ARCH (guestOS, guestArch). The runner's start command checks its
// download against them (runnerFetch), so a guest only runs the bytes this authority meant
// to serve. A macOS guest gets the darwin runner; any other, linux. This machine's
// architecture is fetched from the release if need be (the guest would ask for it anyway);
// the other only for remote runtimes, whose machines may differ, or when it's already here.
func (s *server) runnerSums(rt string) map[string]string {
	goos := "linux"
	if rt == "macos" {
		goos = "darwin"
	}
	// A runtime this doesn't know (not a rux runtime) may be either OS: the other one's
	// runners count too, when they're already here.
	other := ""
	if !runtimes[rt] && rt != "" && !strings.HasPrefix(rt, "container") {
		other = "darwin"
	}
	out := map[string]string{}
	add := func(goos, arch string, fetch bool) {
		var path string
		if fetch {
			path, _ = s.runnerFor(goos, arch)
		} else {
			for _, p := range s.runnerCandidates(goos, arch) {
				if isExecutable(p) {
					path = p
					break
				}
			}
		}
		if path == "" {
			return
		}
		if sum := fileSum(path); sum != "" {
			out[goos+"/"+arch] = sum
		}
	}
	for _, arch := range []string{runtime.GOARCH, otherArch(runtime.GOARCH)} {
		add(goos, arch, arch == runtime.GOARCH || remoteRuntime(rt))
		if other != "" {
			add(other, arch, false)
		}
	}
	return out
}

func otherArch(arch string) string {
	if arch == "amd64" {
		return "arm64"
	}
	return "amd64"
}

// runnerFetch is the shell that downloads the runner from the authority to "$bin.$$" and
// checks its SHA-256 against sums (runnerSums), removing it and failing when it doesn't
// match or there's nothing to match it against.
func runnerFetch(sums map[string]string) string {
	keys := make([]string, 0, len(sums))
	for k := range sums {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var cases strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&cases, "%s) want=%s;; ", k, sums[k])
	}
	return `curl -fsSL "http://$srv/dl/rux-runner?os=$(uname -s)&arch=$(uname -m)" -o "$bin.$$"; ` +
		`o=linux; [ "$(uname -s)" != Darwin ] || o=darwin; a=arm64; case "$(uname -m)" in x86_64|amd64) a=amd64;; esac; ` +
		`want=; case "$o/$a" in ` + cases.String() + `esac; ` +
		`got=$( (sha256sum "$bin.$$" 2>/dev/null || shasum -a 256 "$bin.$$") | cut -d' ' -f1); ` +
		`if [ -z "$want" ] || [ "$got" != "$want" ]; then rm -f "$bin.$$"; ` +
		`echo "rux: the runner downloaded for $o/$a doesn't match the SHA-256 the authority sent" >&2; exit 1; fi; `
}
