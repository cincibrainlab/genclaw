//go:build darwin || linux

package migrate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestUnifyCopyPropagatesSyncFailureBeforeLaterConflict(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "a"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "a", "conflict"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := unifyOpenRoot(base, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// Even a sync error resembling a directory conflict is not a conflict.
	syncFailure := unix.ENOTDIR
	result := &Result{}
	mkdir := func(path string, mode os.FileMode) error {
		return root.mkdirAll(path, mode, func(int) error { return syncFailure })
	}
	err = unifyCopyWithMkdir(root, "a/conflict/item", strings.NewReader("data"), result, 0600, time.Time{}, true, mkdir)
	if !errors.Is(err, syncFailure) || result.FilesSkipped != 0 {
		t.Fatalf("sync error suppressed: err=%v result=%+v", err, result)
	}
	err = unifyCopyMode(root, "a/conflict/item", strings.NewReader("data"), result, 0600, time.Time{}, true)
	if err != nil || result.FilesSkipped != 1 {
		t.Fatalf("retry did not report conflict: err=%v result=%+v", err, result)
	}
}

func TestUnifyMkdirAllSyncsParentsAndRetriesFailure(t *testing.T) {
	root, err := unifyOpenRoot(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	syncFailure := errors.New("sync failed")
	calls := 0
	err = root.mkdirAll("a/b", 0700, func(fd int) error {
		calls++
		if calls == 2 {
			return syncFailure
		}
		return unix.Fsync(fd)
	})
	if !errors.Is(err, syncFailure) || calls != 2 {
		t.Fatalf("sync failure not propagated: calls=%d err=%v", calls, err)
	}
	calls = 0
	err = root.mkdirAll("a/b", 0700, func(fd int) error {
		calls++
		return unix.Fsync(fd)
	})
	if err != nil || calls != 2 {
		t.Fatalf("retry did not sync existing parent entries: calls=%d err=%v", calls, err)
	}
}

func TestUnifyDescriptorDoesNotFollowSwappedDirectory(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "inside"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	root, err := unifyOpenRoot(base, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	dir, err := root.openDir("inside")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := os.Rename(filepath.Join(base, "inside"), filepath.Join(base, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "inside")); err != nil {
		t.Fatal(err)
	}
	held := &unifyRoot{dir: dir}
	f, err := held.OpenFile("file", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := os.Stat(filepath.Join(outside, "file")); !os.IsNotExist(err) {
		t.Fatalf("wrote outside held directory: %v", err)
	}
	if f, err := root.OpenFile("inside/file", os.O_RDONLY, 0); err == nil {
		f.Close()
		t.Fatal("followed replacement symlink")
	}
}

func TestUnifyLinkRejectsStaticSymlinkSource(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "target"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(base, "staged")); err != nil {
		t.Fatal(err)
	}
	root, err := unifyOpenRoot(base, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Link("staged", "published"); err == nil {
		t.Fatal("published a substituted symlink")
	}
}
