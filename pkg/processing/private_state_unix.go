//go:build unix

package processing

import (
	"os"
	"path/filepath"
	"syscall"
)

func privateStateRoot(path string) (string, bool) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	info, err := os.Lstat(canonical)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return canonical, ok && stat.Uid == uint32(os.Geteuid())
}
