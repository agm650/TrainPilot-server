//go:build darwin || linux

package maintenance

import "golang.org/x/sys/unix"

func FreeSpace(path string) *uint64 {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return nil
	}
	free := uint64(stat.Bavail) * uint64(stat.Bsize)
	return &free
}
