package rux

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
)

// Durable writes. A full or read-only disk makes writes fail; rux checks every write to a
// thread's files (meta.json, events.jsonl, outbox.jsonl, usage.json, and the runner's inbox
// and event log) and reports the failure instead of carrying on as if it had worked.
//
// writeDurable replaces a file whole: a temporary file beside it, fsynced, renamed into
// place, and the directory synced, so a crash or a full disk leaves the old file or the new
// one, never a torn one. appendLine adds one line to a log and checks the write: a short
// write is cut back off, so the log never ends in half a line that the next line runs into.

// diskFault, when set (tests), is asked before each durable write with the file's path; an
// error fails the write as the disk would (ENOSPC, EROFS).
var diskFault atomic.Pointer[func(path string) error]

func faultFor(path string) error {
	if f := diskFault.Load(); f != nil {
		return (*f)(path)
	}
	return nil
}

// writeDurable writes data to path through a synced temporary file and a rename.
func writeDurable(path string, data []byte, perm os.FileMode) error {
	if err := faultFor(path); err != nil {
		return &os.PathError{Op: "write", Path: path, Err: err}
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	syncDir(filepath.Dir(path))
	return nil
}

// appendLine appends line and a newline to f, an O_APPEND log, and syncs it when sync is set.
// On a failed or short write it truncates f back to where it was, so a later line starts
// clean; the caller keeps the line and writes it again later.
func appendLine(f *os.File, line []byte, sync bool) error {
	if f == nil {
		return os.ErrInvalid
	}
	if err := faultFor(f.Name()); err != nil {
		return &os.PathError{Op: "write", Path: f.Name(), Err: err}
	}
	var start int64 = -1
	if st, err := f.Stat(); err == nil {
		start = st.Size()
	}
	buf := make([]byte, 0, len(line)+1)
	buf = append(append(buf, line...), '\n')
	n, err := f.Write(buf)
	if err == nil && n < len(buf) {
		err = io.ErrShortWrite
	}
	if err == nil && sync {
		err = f.Sync()
	}
	if err != nil && n > 0 && start >= 0 {
		f.Truncate(start) // best effort: the partial line goes
	}
	return err
}

// readLogLines reads a JSON-lines log for loading. A last line with no newline is half a write
// cut short (a crash, a full disk): it's dropped, and cut off the file when it's writable, so
// the next append starts on a line of its own. Lines come back without their newlines.
func readLogLines(f *os.File) ([][]byte, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if i := bytes.LastIndexByte(b, '\n'); i < len(b)-1 {
		f.Truncate(int64(i + 1)) // fails harmlessly on a read-only disk
		b = b[:i+1]
	}
	var lines [][]byte
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			break
		}
		lines = append(lines, b[:i:i])
		b = b[i+1:]
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		return lines, err
	}
	return lines, nil
}

// diskErrText says what a failed write means, for banners: a full disk and a read-only one
// are the usual causes.
func diskErrText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, syscall.ENOSPC):
		return "the disk is full (" + err.Error() + ")"
	case errors.Is(err, syscall.EROFS):
		return "the disk is read-only (" + err.Error() + ")"
	}
	return err.Error()
}
