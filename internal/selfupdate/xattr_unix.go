//go:build darwin || linux

package selfupdate

import (
	"bytes"
	"errors"

	"golang.org/x/sys/unix"
)

// clearXattrs removes every extended attribute from path, as xattr -c does. It tries them
// all and returns what failed.
func clearXattrs(path string) error {
	size, err := unix.Listxattr(path, nil)
	if err != nil || size == 0 {
		return err
	}
	buf := make([]byte, size)
	if size, err = unix.Listxattr(path, buf); err != nil {
		return err
	}
	var errs error
	for _, name := range bytes.Split(buf[:size], []byte{0}) {
		if len(name) == 0 {
			continue
		}
		if err := unix.Removexattr(path, string(name)); err != nil {
			errs = errors.Join(errs, err)
		}
	}
	return errs
}
