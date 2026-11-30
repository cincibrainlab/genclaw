//go:build !darwin && !linux && !windows

package migrate

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

var errUnifyUnsupported = errors.New("safe migration filesystem operations are unsupported on this platform")

type unifyRoot struct{}

func unifyOpenRoot(string, bool) (*unifyRoot, error) { return nil, errUnifyUnsupported }
func (*unifyRoot) Close() error                      { return nil }
func (*unifyRoot) Subdir(string) (*unifyRoot, error) { return nil, errUnifyUnsupported }
func (*unifyRoot) SyncDir(string) error              { return errUnifyUnsupported }
func (*unifyRoot) OpenFile(string, int, os.FileMode) (*os.File, error) {
	return nil, errUnifyUnsupported
}
func (*unifyRoot) ReadFile(string) ([]byte, error)                    { return nil, errUnifyUnsupported }
func (*unifyRoot) MkdirAll(string, os.FileMode) error                 { return errUnifyUnsupported }
func (*unifyRoot) Remove(string) error                                { return errUnifyUnsupported }
func (*unifyRoot) Chtimes(string, time.Time) error                    { return errUnifyUnsupported }
func (*unifyRoot) Link(string, string) error                          { return errUnifyUnsupported }
func (*unifyRoot) Rename(string, string) error                        { return errUnifyUnsupported }
func (*unifyRoot) walk(string, func(string, fs.DirEntry) error) error { return errUnifyUnsupported }
