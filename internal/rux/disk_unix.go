//go:build !windows

package rux

import "syscall"

// diskSpace is the size and free space of the volume holding path: for an authority, its home,
// where the guests' disk images and the data folder live. A full one stops guests starting
// and turns their disks read-only.
func diskSpace(path string) (total, free uint64) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0, 0
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize)
}
