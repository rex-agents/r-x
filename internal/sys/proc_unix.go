//go:build !windows

package sys

import (
	"errors"
	"os"
	"syscall"
)

// The process, lock and file-owner calls that differ between Unix and Windows. This file holds
// the Unix ones rox and rux always used; proc_windows.go has their Windows counterparts, for the
// rux runner in a Windows guest.

// DetachAttr starts a process in its own session, so it outlives the terminal that started it.
func DetachAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

// GroupAttr starts a process in its own process group, which KillGroup signals as one.
func GroupAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// KillGroup ends the process group led by pid: SIGTERM, or SIGKILL when hard.
func KillGroup(pid int, hard bool) error {
	if hard {
		return syscall.Kill(-pid, syscall.SIGKILL)
	}
	return syscall.Kill(-pid, syscall.SIGTERM)
}

// Signal sends sig to pid; signal 0 only checks the process exists.
func Signal(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }

// ExecReplace replaces this process with path, as execve does.
func ExecReplace(path string, argv, env []string) error { return syscall.Exec(path, argv, env) }

// FileOwner is the uid that owns the file info describes.
func FileOwner(info os.FileInfo) (int, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0, false
	}
	return int(st.Uid), true
}

// Flock takes an exclusive lock on f, failing at once with ErrBusy unless wait is set.
func Flock(f *os.File, wait bool) error {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	err := syscall.Flock(int(f.Fd()), how)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrBusy
	}
	return err
}

// Funlock releases Flock's lock.
func Funlock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }

// Writable reports whether this user may create files in dir.
func Writable(dir string) bool { return syscall.Access(dir, 2) == nil }
