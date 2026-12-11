//go:build linux || darwin

package tools

import (
	"golang.org/x/sys/unix"
	"os"
)

func datasetAvailableBytes(directory *os.File) (uint64, error) {
	var status unix.Statfs_t
	if err := unix.Fstatfs(int(directory.Fd()), &status); err != nil {
		return 0, err
	}
	if status.Bsize <= 0 || uint64(status.Bavail) > ^uint64(0)/uint64(status.Bsize) {
		return 0, ErrDatasetDenied
	}
	return uint64(status.Bavail) * uint64(status.Bsize), nil
}
