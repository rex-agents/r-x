//go:build windows

package rux

import "golang.org/x/sys/windows"

// diskSpace is the size and free space of the volume holding path, as disk_unix.go's is.
func diskSpace(path string) (total, free uint64) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0
	}
	var avail, size, all uint64
	if windows.GetDiskFreeSpaceEx(p, &avail, &size, &all) != nil {
		return 0, 0
	}
	return size, avail
}
