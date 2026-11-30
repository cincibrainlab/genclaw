//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package migrate

import (
	"os"

	"golang.org/x/sys/unix"
)

func unifyLock(f *os.File) error {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX)
		if err != unix.EINTR {
			return err
		}
	}
}

func unifyUnlock(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_UN)
}
