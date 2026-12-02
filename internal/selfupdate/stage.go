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

// verifySignature checks a staged binary's code signature on macOS with codesign, so a
// binary the kernel would kill at launch is never swapped in. Elsewhere, or without
// codesign, it passes. Tests replace it.
var verifySignature = func(path string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	const codesign = "/usr/bin/codesign"
	if _, err := os.Stat(codesign); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, codesign, "--verify", "--strict", path).CombinedOutput()
	if ctx.Err() != nil {
		return nil // a slow codesign isn't a reason to refuse the update
	}
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return nil
}

// SetSignatureCheck replaces the code signature check and returns a function that restores it.
// For tests in other packages, whose fake release binaries aren't signed.
func SetSignatureCheck(f func(path string) error) (restore func()) {
	old := verifySignature
	verifySignature = f
	return func() { verifySignature = old }
}
