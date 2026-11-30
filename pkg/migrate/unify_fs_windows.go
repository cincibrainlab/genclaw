package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Static link checks assume no concurrent tampering by local processes.
type unifyRoot struct {
	root *os.Root
	path string
}

var unifyReplaceFileW = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")

func unifyOpenRoot(path string, create bool) (*unifyRoot, error) {
	info, err := os.Lstat(path)
	if err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
		return nil, errors.New("unsafe migration root")
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	return &unifyRoot{root: root, path: path}, nil
}

func (r *unifyRoot) Close() error { return r.root.Close() }

// Windows does not support portable directory fsync via os.File.Sync.
func (r *unifyRoot) SyncDir(string) error { return nil }

func (r *unifyRoot) check(name string) error {
	if name == "." || name == "" {
		return nil
	}
	if !fs.ValidPath(filepath.ToSlash(name)) {
		return fs.ErrInvalid
	}
	current := ""
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		current = filepath.Join(current, part)
		info, err := r.root.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe migration link: %s", current)
		}
	}
	return nil
}

func (r *unifyRoot) Subdir(name string) (*unifyRoot, error) {
	if err := r.check(name); err != nil {
		return nil, err
	}
	root, err := r.root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	return &unifyRoot{root: root, path: filepath.Join(r.path, name)}, nil
}

func (r *unifyRoot) OpenFile(name string, flags int, mode os.FileMode) (*os.File, error) {
	if err := r.check(name); err != nil {
		return nil, err
	}
	f, err := r.root.OpenFile(name, flags, mode)
	if err != nil {
		return nil, err
	}
	if flags&os.O_CREATE != 0 && flags&os.O_EXCL != 0 {
		if err := unifyPrivateWindowsFile(filepath.Join(r.path, name)); err != nil {
			f.Close()
			_ = r.root.Remove(name)
			return nil, err
		}
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		if err == nil {
			err = errors.New("not a regular file")
		}
		return nil, err
	}
	return f, nil
}

func unifyPrivateWindowsFile(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
}

func (r *unifyRoot) ReadFile(name string) ([]byte, error) {
	if err := r.check(name); err != nil {
		return nil, err
	}
	return r.root.ReadFile(name)
}

func (r *unifyRoot) MkdirAll(name string, mode os.FileMode) error {
	if name == "." || name == "" {
		return nil
	}
	if !fs.ValidPath(filepath.ToSlash(name)) {
		return fs.ErrInvalid
	}
	current := ""
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		current = filepath.Join(current, part)
		if err := r.check(current); err != nil {
			return err
		}
		if err := r.root.MkdirAll(current, mode); err != nil {
			if errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTDIR) {
				f, openErr := r.OpenFile(current, os.O_RDONLY, 0)
				if openErr == nil {
					f.Close()
					return errUnifyDirectoryConflict
				}
			}
			return err
		}
	}
	return nil
}

func (r *unifyRoot) Remove(name string) error {
	if err := r.check(name); err != nil {
		return err
	}
	return r.root.Remove(name)
}

func (r *unifyRoot) Chtimes(name string, t time.Time) error {
	if err := r.check(name); err != nil {
		return err
	}
	return os.Chtimes(filepath.Join(r.path, name), t, t)
}

func (r *unifyRoot) Link(old, new string) error {
	if err := r.check(old); err != nil {
		return err
	}
	if err := r.check(new); err != nil {
		return err
	}
	return r.root.Link(old, new)
}

func (r *unifyRoot) Rename(old, new string) error {
	if err := r.check(old); err != nil {
		return err
	}
	if err := r.check(new); err != nil {
		return err
	}
	replaced := filepath.Join(r.path, new)
	replacement := filepath.Join(r.path, old)
	// ReplaceFileW carries the replaced file's DACL forward. Restrict it
	// before the swap so replacement credentials are never made less private.
	if err := unifyPrivateWindowsFile(replaced); err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(replaced)
	if err != nil {
		return err
	}
	staged, err := windows.UTF16PtrFromString(replacement)
	if err != nil {
		return err
	}
	ok, _, callErr := unifyReplaceFileW.Call(uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(staged)), 0, 0, 0, 0)
	if ok == 0 {
		return fmt.Errorf("replace migration file: %w", callErr)
	}
	return nil
}

func (r *unifyRoot) walk(path string, fn func(string, fs.DirEntry) error) error {
	return fs.WalkDir(r.root.FS(), path, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe source link: %s", name)
		}
		if entry.IsDir() {
			return nil
		}
		return fn(name, entry)
	})
}
