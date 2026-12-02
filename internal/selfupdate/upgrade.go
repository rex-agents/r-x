package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Programs are the binaries every release ships together, in one archive.
var Programs = []string{"rux", "rox", "rix", "rox-rex"}

// Replaced is one binary an archive install wrote.
type Replaced struct {
	Program string
	Path    string
	Old     string // the previous binary, kept for rollback; "" when there wasn't one
}

// Skipped is a binary an archive install left alone, and why.
type Skipped struct {
	Program, Path, Why string
}

// ArchiveResult is what InstallArchive did.
type ArchiveResult struct {
	Replaced []Replaced
	Skipped  []Skipped
}

// PermissionError is a directory the update can't write to.
type PermissionError struct {
	Dir string
	Err error
}

func (e *PermissionError) Error() string {
	return fmt.Sprintf("can't write to %s (%v). Run the update as a user who can (sudo rux update), or move the binaries somewhere you own, such as ~/.local/bin", e.Dir, e.Err)
}

func (e *PermissionError) Unwrap() error { return e.Err }

// lookPath finds a program on PATH; tests replace it.
var lookPath = exec.LookPath

// InstallArchive downloads tag's archive for this OS and architecture, checks its SHA-256
// against the release's checksums.txt, and replaces each of programs in dir with its copy.
//
// Every binary is staged first (a temp file in dir, synced), so a failed download or a
// missing binary leaves the old set untouched. Then each is swapped in with rename(2), which
// is atomic: a running process keeps its old inode, and anything started later gets the new
// file. The previous binary stays beside it as NAME.old, to roll back by hand (mv rux.old
// rux); if a swap fails halfway, the ones already swapped are put back from there.
//
// A program that isn't in dir is installed there too, unless another copy is on PATH, which
// this install would shadow or be shadowed by: that one is reported in Skipped instead.
func InstallArchive(tag, dir string, programs []string, progress func(string)) (ArchiveResult, error) {
	var res ArchiveResult
	say := func(format string, a ...any) {
		if progress != nil {
			progress(fmt.Sprintf(format, a...))
		}
	}
	if !releasePattern.MatchString(tag) {
		return res, fmt.Errorf("%s isn't a release tag (vX.Y.Z)", tag)
	}
	// The temp files go in dir, so the renames stay on one filesystem; this is also the
	// permission check.
	archive, err := os.CreateTemp(dir, ".r-x-update-")
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return res, &PermissionError{Dir: dir, Err: err}
		}
		return res, err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	name := archiveName(tag)
	say("Downloading %s and checking it against checksums.txt", name)
	if err := fetchArchive(tag, name, archive); err != nil {
		return res, err
	}

	type staged struct{ program, tmp, dest string }
	var stage []staged
	cleanup := func() {
		for _, s := range stage {
			os.Remove(s.tmp)
		}
	}
	for _, p := range programs {
		dest := filepath.Join(dir, p)
		if _, err := os.Lstat(dest); errors.Is(err, fs.ErrNotExist) {
			if other, err := lookPath(p); err == nil {
				if r, err := filepath.EvalSymlinks(other); err == nil {
					other = r
				}
				if filepath.Dir(other) != dir {
					res.Skipped = append(res.Skipped, Skipped{p, other, "it isn't beside rux"})
					continue
				}
			}
		}
		if _, err := archive.Seek(0, 0); err != nil {
			cleanup()
			return res, err
		}
		tmp, err := os.CreateTemp(dir, "."+p+"-new-")
		if err != nil {
			cleanup()
			return res, err
		}
		tmp.Close()
		stage = append(stage, staged{p, tmp.Name(), dest})
		if err := extract(archive, p, tmp.Name()); err != nil {
			cleanup()
			return res, err
		}
		if err := syncFile(tmp.Name(), 0o755); err != nil {
			cleanup()
			return res, err
		}
		clearQuarantine(tmp.Name())
	}

	// Swap them in.
	var done []Replaced
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			if done[i].Old != "" {
				_ = os.Rename(done[i].Old, done[i].Path)
			}
		}
	}
	for _, s := range stage {
		r := Replaced{Program: s.program, Path: s.dest}
		if _, err := os.Lstat(s.dest); err == nil {
			r.Old = s.dest + ".old"
			os.Remove(r.Old)
			// A hard link keeps dest in place until the rename replaces it, so there's no
			// moment without the binary.
			if err := os.Link(s.dest, r.Old); err != nil {
				if err := copyFile(s.dest, r.Old); err != nil {
					cleanup()
					rollback()
					return res, fmt.Errorf("keeping the old %s: %v", s.program, err)
				}
			}
		}
		if err := os.Rename(s.tmp, s.dest); err != nil {
			cleanup()
			rollback()
			if errors.Is(err, fs.ErrPermission) {
				return res, &PermissionError{Dir: dir, Err: err}
			}
			return res, err
		}
		done = append(done, r)
	}
	syncDir(dir)
	res.Replaced = done
	return res, nil
}

func syncFile(path string, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// clearQuarantine drops macOS's quarantine attribute, which Gatekeeper refuses unnotarized
// binaries for, as the cask's postflight does. Go's HTTP client doesn't set the attribute
// (only apps that opt into LSQuarantine do), so this is belt and braces.
func clearQuarantine(path string) {
	if runtime.GOOS != "darwin" {
		return
	}
	_ = exec.Command("/usr/bin/xattr", "-d", "com.apple.quarantine", path).Run()
}

// BrewUpgrade updates a Homebrew install: brew update, so the tap knows the new release, then
// brew upgrade --cask rex-agents/tap/r-x, with their output streamed to out.
func BrewUpgrade(ctx context.Context, brew string, out io.Writer) error {
	if brew == "" {
		brew = "brew"
	}
	run := func(args ...string) error {
		fmt.Fprintf(out, "$ brew %s\n", strings.Join(args, " "))
		cmd := exec.CommandContext(ctx, brew, args...)
		cmd.Stdout, cmd.Stderr = out, out
		// brew upgrade would update first again; brew update has just done it.
		cmd.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1")
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("brew %s: %v", strings.Join(args, " "), err)
		}
		return nil
	}
	if err := run("update"); err != nil {
		return err
	}
	return run("upgrade", "--cask", Cask)
}
