//go:build windows

package sys

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

// Windows counterparts of proc_unix.go. Windows has no signals to send another process and no
// process groups to signal, so ending a process is TerminateProcess, and a group is the process
// tree taskkill /T walks. Unverified on Windows itself: see docs/research/windows-guests.md.

// DetachAttr starts a process with no console and in its own group, so closing the starting
// console doesn't end it. A process started from an SSH session still ends with the session's
// job object, so the rux runner in a Windows guest starts from a scheduled task instead.
func DetachAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
}

// GroupAttr starts a process as the root of its own group, which KillGroup ends as a tree.
func GroupAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// KillGroup ends pid and every process it started. Windows can't ask politely, so hard is moot.
func KillGroup(pid int, hard bool) error {
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}

// Signal ends pid for any signal but 0, which only checks the process exists.
func Signal(pid int, sig syscall.Signal) error {
	if sig == 0 {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			return err
		}
		defer windows.CloseHandle(h)
		var code uint32
		if err := windows.GetExitCodeProcess(h, &code); err != nil {
			return err
		}
		if code != 259 { // STILL_ACTIVE
			return errors.New("process exited")
		}
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

// ExecReplace runs path in this process's place: Windows can't replace a running process, so it
// runs path with this process's standard streams, waits, and exits with its status.
func ExecReplace(path string, argv, env []string) error {
	cmd := exec.Command(path, argv[1:]...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	if err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

// FileOwner has no uid to report on Windows, where files have ACLs.
func FileOwner(os.FileInfo) (int, bool) { return 0, false }

// Flock takes an exclusive lock on all of f, failing at once with ErrBusy unless wait is set.
func Flock(f *os.File, wait bool) error {
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, new(windows.Overlapped))
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrBusy
	}
	return err
}

// Funlock releases Flock's lock.
func Funlock(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}

// Writable reports whether this user may create files in dir, by making one: Windows' access
// checks are ACLs, which access(2) has no counterpart for.
func Writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".rux-write-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	_ = os.Remove(name)
	return true
}
