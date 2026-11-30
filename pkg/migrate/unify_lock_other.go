//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly && !windows

package migrate

import (
	"errors"
	"os"
)

func unifyLock(*os.File) error {
	return errors.New("migration locking is unsupported on this platform")
}

func unifyUnlock(*os.File) error { return nil }
