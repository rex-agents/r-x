//go:build unix

package rox

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/rex-agents/r-x/internal/assets"
)

// withUmask runs the rest of the test under mask, as a launcher with that umask would.
func withUmask(t *testing.T, mask int) {
	t.Helper()
	old := syscall.Umask(mask)
	t.Cleanup(func() { syscall.Umask(old) })
}

func wantMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s is %#o, want %#o", path, got, want)
	}
}

// Image builds copy files in with the modes they have on the launcher, and the guest user reads
// them. Under umask 077 bootstrap.sh used to arrive 0600 and root-owned, so .rox.sh couldn't run.
func TestImageContextsIgnoreTheUmask(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git missing")
	}
	isolate(t)
	defer allowFileGit()()
	origin := filepath.Join(t.TempDir(), "origin")
	os.MkdirAll(filepath.Join(origin, "dir"), 0o755)
	fixtureGit(t, origin, "init", "--quiet", "-b", "main")
	os.WriteFile(filepath.Join(origin, ".rox.sh"), []byte("./run.sh\n"), 0o644)
	os.WriteFile(filepath.Join(origin, "run.sh"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(origin, "dir", "notes.txt"), []byte("x\n"), 0o644)
	os.Symlink("dir/notes.txt", filepath.Join(origin, "link"))
	fixtureGit(t, origin, "add", ".")
	fixtureGit(t, origin, "update-index", "--chmod=+x", "run.sh")
	fixtureGit(t, origin, "commit", "--quiet", "-m", "one")
	src := &Source{Name: "p", URL: "file://" + origin, Branch: "main"}

	withUmask(t, 0o077)
	b, err := ReadBranch(src, &Lease{})
	if err != nil || b == nil {
		t.Fatalf("ReadBranch = %v, %v", b, err)
	}

	project := t.TempDir()
	if _, err := writeProjectContext(project, &PrebuildRequest{Base: "img", URL: src.URL, Branch: "main", Branch_: b}, "/home/workspace/p", "rox:p"); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{
		"bootstrap.sh": 0o644, "Containerfile": 0o644,
		"project": 0o755, "project/.rox.sh": 0o644, "project/run.sh": 0o755,
		"project/dir": 0o755, "project/dir/notes.txt": 0o644, "project/.git": 0o755, "project/.git/HEAD": 0o644,
	} {
		wantMode(t, filepath.Join(project, name), mode)
	}
	if target, err := os.Readlink(filepath.Join(project, "project", "link")); err != nil || target != "dir/notes.txt" {
		t.Errorf("link = %q, %v", target, err)
	}

	agents := t.TempDir()
	if err := writeAgentContext(agents, "rox:p", `["true"]`); err != nil {
		t.Fatal(err)
	}
	wantMode(t, filepath.Join(agents, "bootstrap.sh"), 0o644)
	wantMode(t, filepath.Join(agents, "Containerfile"), 0o644)

	base := t.TempDir()
	if err := assets.BuildContext(base); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{"Containerfile": 0o644, "guest": 0o755, "guest/bootstrap.sh": 0o644, "guest/container-entrypoint.sh": 0o644} {
		wantMode(t, filepath.Join(base, name), mode)
	}
}
