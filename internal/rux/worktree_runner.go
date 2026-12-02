package rux

// The runner's side of a task's shared agents (#53 phase 3; worktree.go is the server's): the
// worktree it works in, and what keeps a read-only agent from writing.

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// addWorktree makes the agent's worktree, r.dir, of its task's checkout: on its own branch
// r.branch from r.worktreeBase, or detached at r.worktreeBase for a read-only agent. A branch
// that's already there (the agent's, from before) is checked out as it is.
func (r *runner) addWorktree() error {
	of := r.worktreeOf
	if st, err := os.Stat(filepath.Join(of, ".git")); err != nil || st == nil {
		return fmt.Errorf("the task's checkout %s isn't a git checkout", of)
	}
	// The worktrees live in the checkout's .rux/, which the task's git status shouldn't list.
	if out, err := exec.Command("git", "-C", of, "rev-parse", "--git-common-dir").Output(); err == nil {
		common := strings.TrimSpace(string(out))
		if !filepath.IsAbs(common) {
			common = filepath.Join(of, common)
		}
		excludeLine(filepath.Join(common, "info", "exclude"), "/.rux/")
	}
	if err := os.MkdirAll(filepath.Dir(r.dir), 0o755); err != nil {
		return err
	}
	r.git(of, "worktree", "prune") // a removed worktree's leftover registration would block its path
	base := cmpOr(r.worktreeBase, "HEAD")
	if r.readOnly || r.branch == "" {
		return r.git(of, "worktree", "add", "--detach", r.dir, base)
	}
	if exec.Command("git", "-C", of, "show-ref", "--verify", "--quiet", "refs/heads/"+r.branch).Run() == nil {
		return r.git(of, "worktree", "add", r.dir, r.branch)
	}
	return r.git(of, "worktree", "add", "-b", r.branch, r.dir, base)
}

// excludeLine adds line to a git exclude file unless it's there.
func excludeLine(file, line string) {
	b, _ := os.ReadFile(file)
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == line {
			return
		}
	}
	os.MkdirAll(filepath.Dir(file), 0o755)
	if len(b) > 0 && !bytes.HasSuffix(b, []byte("\n")) {
		b = append(b, '\n')
	}
	os.WriteFile(file, append(b, []byte(line+"\n")...), 0o644)
}

// lockReadOnly takes write permission off a read-only agent's worktree, its files and folders,
// so its tools can't change them. (The agent runs as the guest's user, so a determined agent
// could chmod them back; the editing tools and pushes are refused anyway.)
func (r *runner) lockReadOnly() {
	var dirs []string
	n := 0
	filepath.WalkDir(r.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != r.dir && d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil // a worktree's .git file, which git needs as it is
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		if info, err := d.Info(); err == nil {
			os.Chmod(p, info.Mode().Perm()&^0o222)
			n++
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- { // the deepest first, so the walk above wasn't blocked
		if info, err := os.Stat(dirs[i]); err == nil {
			os.Chmod(dirs[i], info.Mode().Perm()&^0o222)
		}
	}
	r.emit(ruxEv("rux_setup", "text", fmt.Sprintf("read-only: %s's %d files can't be written, and pushes are refused", r.dir, n)))
}

// noPushHooks is a hooks folder whose pre-push hook refuses every push, for a read-only agent.
func (r *runner) noPushHooks() string {
	dir := filepath.Join(r.stateDir, "read-only-hooks")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "pre-push"), []byte("#!/bin/sh\necho 'rux: this agent is read-only, so it can'\\''t push' >&2\nexit 1\n"), 0o755)
	return dir
}

// readOnlyTools drops Claude Code's editing tools from an allowed-tools list.
func readOnlyTools(tools string) string {
	var keep []string
	for _, t := range strings.Fields(tools) {
		switch t {
		case "Edit", "Write", "NotebookEdit", "MultiEdit":
		default:
			keep = append(keep, t)
		}
	}
	return strings.Join(keep, " ")
}
