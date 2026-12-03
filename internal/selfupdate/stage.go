package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// stageBinary writes program from archive to a new file in dir, ready to rename over the
// installed one, and returns its path. The caller removes it if it isn't renamed.
//
// On macOS, a binary must be a new file, not an old one rewritten: the kernel caches a code
// signature per vnode, so rewriting a signed binary in place gets the next run killed, or
// held at launch. So this always creates a fresh file (O_EXCL), writes the archive's bytes
// untouched, so the release's signature stays valid, then drops the extended attributes a
// download can leave (com.apple.quarantine, com.apple.provenance), which have kept macOS
// from starting a binary at all, and checks the signature before it can be swapped in.
func stageBinary(archive io.ReadSeeker, dir, program string) (string, error) {
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "."+program+"-new-")
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return "", &PermissionError{Dir: dir, Err: err}
		}
		return "", err
	}
	path := tmp.Name()
	tmp.Close()
	fail := func(err error) (string, error) {
		os.Remove(path)
		return "", err
	}
	if err := extract(archive, program, path); err != nil {
		return fail(err)
	}
	if err := syncFile(path, 0o755); err != nil {
		return fail(err)
	}
	clearAttrs(path)
	if err := verifySignature(path); err != nil {
		return fail(fmt.Errorf("the new %s isn't validly signed, so it stays as it was: %v", program, err))
	}
	return path, nil
}

// clearAttrs drops a staged binary's extended attributes on macOS; tests replace it.
var clearAttrs = func(path string) {
	if runtime.GOOS == "darwin" {
		_ = clearXattrs(path)
	}
}

// verifySignature checks a staged binary's code signature on macOS (checkCodeSignature), so
// a binary the kernel would kill at launch, or one not signed by TeamID, is never swapped in.
// Elsewhere it passes. Tests replace it.
var verifySignature = func(path string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return checkCodeSignature(path, "/usr/bin/codesign", TeamID, 30*time.Second)
}

// checkCodeSignature runs codesign --verify --strict on path, with a designated requirement
// on teamID when it's set. It fails closed: no codesign, a codesign that doesn't finish in
// time, or any failure refuses the binary.
func checkCodeSignature(path, codesign, teamID string, timeout time.Duration) error {
	if _, err := os.Stat(codesign); err != nil {
		return fmt.Errorf("can't check its signature: %v", err)
	}
	args := []string{"--verify", "--strict"}
	if req := teamRequirement(teamID); req != "" {
		args = append(args, "-R="+req)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, codesign, append(args, path)...).CombinedOutput()
	if ctx.Err() != nil {
		return fmt.Errorf("codesign didn't finish checking it in %s", timeout)
	}
	if err != nil {
		return fmt.Errorf("%s", cmpOr(strings.TrimSpace(string(out)), err.Error()))
	}
	return nil
}

// teamRequirement is the designated requirement for a Developer ID signature from teamID, or
// "" when teamID is empty (development builds).
func teamRequirement(teamID string) string {
	if teamID == "" {
		return ""
	}
	return `anchor apple generic and certificate leaf[subject.OU] = "` + teamID + `"`
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// SetSignatureCheck replaces the code signature check and returns a function that restores it.
// For tests in other packages, whose fake release binaries aren't signed.
func SetSignatureCheck(f func(path string) error) (restore func()) {
	old := verifySignature
	verifySignature = f
	return func() { verifySignature = old }
}
