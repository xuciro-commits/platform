//go:build !windows

package monitoring

import "syscall"

func diskBytes(path string) (uint64, uint64, bool) {
	var stat syscall.Statfs_t
	if syscall.Statfs(path, &stat) != nil || stat.Blocks == 0 {
		return 0, 0, false
	}
	bsize := uint64(stat.Bsize)
	return stat.Bavail * bsize, stat.Blocks * bsize, true
}
