//go:build linux

package service

import "syscall"

func systemDiskAvailable(path string) (uint64, bool) {
	var stats syscall.Statfs_t
	if err := syscall.Statfs(path, &stats); err != nil {
		return 0, false
	}
	return uint64(stats.Bavail) * uint64(stats.Bsize), true
}
