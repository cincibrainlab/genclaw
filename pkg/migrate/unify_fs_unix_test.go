//go:build darwin || linux

package migrate

import (
	"os"
	"path/filepath"
	"testing"
)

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
