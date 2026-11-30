//go:build darwin || linux

package migrate

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type unifyRoot struct{ dir *os.File }

func unifyOpenRoot(path string, create bool) (*unifyRoot, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	parent, err := unifyPhysicalPath(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	path = filepath.Join(parent, filepath.Base(path))
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	root := &unifyRoot{os.NewFile(uintptr(fd), "/")}
	if create {
		err = root.MkdirAll(strings.TrimPrefix(path, "/"), 0700)
		if err != nil {
			root.Close()
			return nil, err
		}
	}
	f, err := root.openDir(strings.TrimPrefix(path, "/"))
	root.Close()
	if err != nil {
		return nil, err
	}
	return &unifyRoot{f}, nil
}

func (r *unifyRoot) Close() error { return r.dir.Close() }

func (r *unifyRoot) Subdir(path string) (*unifyRoot, error) {
	f, err := r.openDir(path)
	if err != nil {
		return nil, err
	}
	return &unifyRoot{f}, nil
}

func (r *unifyRoot) SyncDir(path string) error {
	dir, err := r.openDir(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (r *unifyRoot) openDir(path string) (*os.File, error) {
	fd, err := unix.Openat(int(r.dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if path == "" || path == "." {
		return os.NewFile(uintptr(fd), "."), nil
	}
	if !fs.ValidPath(filepath.ToSlash(path)) {
		unix.Close(fd)
		return nil, fs.ErrInvalid
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		unix.Close(fd)
		if err != nil {
			return nil, err
		}
		fd = next
	}
	return os.NewFile(uintptr(fd), path), nil
}

func (r *unifyRoot) OpenFile(name string, flags int, perm os.FileMode) (*os.File, error) {
	parent, err := r.openDir(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	base := filepath.Base(name)
	if base == "." || base == ".." || !fs.ValidPath(filepath.ToSlash(name)) {
		return nil, fs.ErrInvalid
	}
	fd, err := unix.Openat(int(parent.Fd()), base, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, uint32(perm.Perm()))
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		if err == nil {
			err = errors.New("not a regular file")
		}
		return nil, err
	}
	return file, nil
}

func (r *unifyRoot) MkdirAll(path string, perm os.FileMode) error {
	return r.mkdirAll(path, perm, unix.Fsync)
}

func (r *unifyRoot) mkdirAll(path string, perm os.FileMode, syncDir func(int) error) error {
	if path == "" || path == "." {
		return nil
	}
	if !fs.ValidPath(filepath.ToSlash(path)) {
		return fs.ErrInvalid
	}
	fd, err := unix.Dup(int(r.dir.Fd()))
	if err != nil {
		return err
	}
	defer func() { unix.Close(fd) }()
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		err = unix.Mkdirat(fd, part, uint32(perm.Perm()))
		if err != nil && !errors.Is(err, unix.EEXIST) {
			return err
		}
		// Sync even existing entries: a previous attempt may have failed here.
		if err := syncDir(fd); err != nil {
			return err
		}
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			var info unix.Stat_t
			if errors.Is(err, unix.ENOTDIR) && unix.Fstatat(fd, part, &info, unix.AT_SYMLINK_NOFOLLOW) == nil && info.Mode&unix.S_IFMT == unix.S_IFREG {
				return errUnifyDirectoryConflict
			}
			return err
		}
		unix.Close(fd)
		fd = next
	}
	return nil
}

func (r *unifyRoot) ReadFile(name string) ([]byte, error) {
	f, err := r.OpenFile(name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func (r *unifyRoot) fileOp(name string, fn func(int, string) error) error {
	parent, err := r.openDir(filepath.Dir(name))
	if err != nil {
		return err
	}
	defer parent.Close()
	base := filepath.Base(name)
	if base == "." || base == ".." || !fs.ValidPath(filepath.ToSlash(name)) {
		return fs.ErrInvalid
	}
	return fn(int(parent.Fd()), base)
}

func (r *unifyRoot) Remove(name string) error {
	return r.fileOp(name, func(fd int, base string) error { return unix.Unlinkat(fd, base, 0) })
}

func (r *unifyRoot) Chtimes(name string, t time.Time) error {
	return r.fileOp(name, func(fd int, base string) error {
		ts := unix.NsecToTimespec(t.UnixNano())
		return unix.UtimesNanoAt(fd, base, []unix.Timespec{ts, ts}, unix.AT_SYMLINK_NOFOLLOW)
	})
}

func (r *unifyRoot) Link(old, new string) error {
	f, err := r.OpenFile(old, os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	f.Close()
	if filepath.Dir(old) == filepath.Dir(new) {
		return r.fileOp(old, func(fd int, oldBase string) error {
			return unix.Linkat(fd, oldBase, fd, filepath.Base(new), 0)
		})
	}
	return r.fileOp(old, func(oldFD int, oldBase string) error {
		return r.fileOp(new, func(newFD int, newBase string) error {
			return unix.Linkat(oldFD, oldBase, newFD, newBase, 0)
		})
	})
}

func (r *unifyRoot) Rename(old, new string) error {
	if filepath.Dir(old) == filepath.Dir(new) {
		return r.fileOp(old, func(fd int, oldBase string) error {
			return unix.Renameat(fd, oldBase, fd, filepath.Base(new))
		})
	}
	return r.fileOp(old, func(oldFD int, oldBase string) error {
		return r.fileOp(new, func(newFD int, newBase string) error {
			return unix.Renameat(oldFD, oldBase, newFD, newBase)
		})
	})
}

func (r *unifyRoot) walk(path string, fn func(string, fs.DirEntry) error) error {
	dir, err := r.openDir(path)
	if err != nil {
		return err
	}
	entries, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if path != "." {
			name = filepath.Join(path, name)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("unsafe source symlink")
		}
		if entry.IsDir() {
			if err := r.walk(name, fn); err != nil {
				return err
			}
		} else if err := fn(filepath.ToSlash(name), entry); err != nil {
			return err
		}
	}
	return nil
}
