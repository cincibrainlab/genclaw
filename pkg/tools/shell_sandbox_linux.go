package tools

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func verifyShellSandboxRuntime(root string) error {
	if os.Geteuid() == 0 {
		return errors.New("shell isolation requires a non-root Linux runtime")
	}
	if !filepath.IsAbs(root) {
		return errors.New("shell isolation requires an absolute workspace root")
	}
	for dir := filepath.Clean(root); ; dir = filepath.Dir(dir) {
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() || fi.Mode().Perm()&0022 != 0 {
			return errors.New("shell workspace root and ancestors must be deployment-managed")
		}
		if stat, ok := fi.Sys().(*syscall.Stat_t); !ok || stat.Uid != 0 {
			return errors.New("shell workspace root and ancestors must be owned by root")
		}
		if err := unix.Faccessat(unix.AT_FDCWD, dir, unix.W_OK, unix.AT_EACCESS); !errors.Is(err, unix.EACCES) && !errors.Is(err, unix.EROFS) {
			return errors.New("shell workspace root and ancestors must be unwritable by the gateway user")
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return nil
}
