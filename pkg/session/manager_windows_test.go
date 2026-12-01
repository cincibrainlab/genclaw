package session

import (
	"os"
	"syscall"
	"testing"
)

func TestSaveWindowsUnsupportedHardLinkErrors(t *testing.T) {
	for _, code := range []syscall.Errno{50, 120} { // ERROR_NOT_SUPPORTED, ERROR_CALL_NOT_IMPLEMENTED
		t.Run(code.Error(), func(t *testing.T) {
			old := linkSessionFile
			linkSessionFile = func(oldpath, newpath string) error {
				return &os.LinkError{Op: "link", Old: oldpath, New: newpath, Err: code}
			}
			defer func() { linkSessionFile = old }()
			dir := t.TempDir()
			sm := NewSessionManager(dir)
			sm.AddMessage("chat", "user", "saved")
			if err := sm.Save("chat"); err != nil {
				t.Fatal(err)
			}
			history := NewSessionManager(dir).GetHistory("chat")
			if len(history) != 1 || history[0].Content != "saved" {
				t.Fatalf("history: %+v", history)
			}
		})
	}
}
