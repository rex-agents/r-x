package rux

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The runner's start command carries the SHA-256 of the binary the authority serves, and
// checks the download against it.
func TestRunnerCommandChecksDownload(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "rux")
	if err := os.WriteFile(self, []byte("runner bytes"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("runner bytes"))
	want := hex.EncodeToString(sum[:])
	s := autoServer(t, false, true)
	s.selfBin, s.dataDir, s.backend = self, dir, "rox"

	host := runtime.GOOS + "/" + runtime.GOARCH
	if runtime.GOOS == "linux" {
		if got := s.runnerSums("container"); got[host] != want {
			t.Fatalf("runnerSums = %v, want %s for %s", got, want, host)
		}
		// A runtime name it doesn't know counts a darwin runner that's already here too.
		mac := "darwin/" + runtime.GOARCH
		if err := os.WriteFile(filepath.Join(dir, "rux-darwin-"+runtime.GOARCH), []byte("mac runner"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := s.runnerSums("container"); got[mac] != "" {
			t.Errorf("a container got a darwin runner's sum: %v", got)
		}
		if got := s.runnerSums("some-backend"); got[mac] == "" || got[host] != want {
			t.Errorf("runnerSums(some-backend) = %v, want both %s and %s", got, host, mac)
		}
	}
	cmd := s.runnerCommand(&threadMeta{ID: "t1", Token: "tok"}, "container")
	for _, w := range []string{`curl -fsSL "http://$srv/dl/rux-runner`, "sha256sum", `if [ -z "$want" ] || [ "$got" != "$want" ]`} {
		if !strings.Contains(cmd, w) {
			t.Errorf("the runner command lacks %q:\n%s", w, cmd)
		}
	}
	if fetch, chmod := strings.Index(cmd, "sha256sum"), strings.Index(cmd, `chmod +x "$bin.$$"`); fetch < 0 || chmod < fetch {
		t.Errorf("the check should come before the runner is made executable:\n%s", cmd)
	}
}

// runnerFetch's shell accepts a download that matches and refuses one that doesn't, or one
// it has no SHA-256 for.
func TestRunnerFetchShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	bin := t.TempDir()
	// A fake curl that writes $BODY to the file after -o.
	curl := "#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -o ]; then printf '%s' \"$BODY\" >\"$2\"; fi; shift; done\n"
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(curl), 0o755); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("uname", "-s").Output()
	goos := guestOS(string(out))
	out, _ = exec.Command("uname", "-m").Output()
	key := goos + "/" + guestArch(string(out))
	sum := sha256.Sum256([]byte("good"))
	sums := map[string]string{key: hex.EncodeToString(sum[:])}

	run := func(body string, sums map[string]string) error {
		work := t.TempDir()
		script := `set -e; srv=x; bin="` + work + `/rux-runner"; ` + runnerFetch(sums) + `mv -f "$bin.$$" "$bin"`
		c := exec.Command("sh", "-c", script)
		c.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "BODY="+body)
		out, err := c.CombinedOutput()
		if err == nil {
			if got, _ := os.ReadFile(filepath.Join(work, "rux-runner")); string(got) != body {
				t.Errorf("installed %q, want %q", got, body)
			}
		} else if entries, _ := os.ReadDir(work); len(entries) != 0 {
			t.Errorf("a refused download was left behind: %v (%s)", entries, out)
		}
		return err
	}
	if err := run("good", sums); err != nil {
		t.Errorf("a matching download was refused: %v", err)
	}
	if err := run("other", sums); err == nil {
		t.Error("a download that doesn't match was accepted")
	}
	if err := run("good", map[string]string{}); err == nil {
		t.Error("a download with no SHA-256 to check was accepted")
	}
}
