package migrate

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestUnifyWindowsCreatesPrivateFile(t *testing.T) {
	dir := t.TempDir()
	root, err := unifyOpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f, err := root.OpenFile("credential", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	sd, err := windows.GetNamedSecurityInfo(filepath.Join(dir, "credential"), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 1 {
		t.Fatalf("credential DACL: %v, %v", acl, err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatalf("credential DACL not protected: %v, %v", control, err)
	}
}

func TestUnifyWindowsNativeReplacementKeepsBackupPrivate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := unifyOpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := unifyReplace(root, "auth.json", []byte("new"), &Result{}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"auth.json": "new", "auth.json.bak": "old"} {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q: %v", name, data, err)
		}
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		acl, _, err := sd.DACL()
		if err != nil || acl == nil || acl.AceCount != 1 {
			t.Fatalf("%s DACL: %v, %v", name, acl, err)
		}
		control, _, err := sd.Control()
		if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
			t.Fatalf("%s DACL not protected: %v, %v", name, control, err)
		}
	}
}
