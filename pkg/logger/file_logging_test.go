package logger

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestFileLoggingRotatesAndKeepsRecentDiagnostics(t *testing.T) {
	output := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(output) })
	path := filepath.Join(t.TempDir(), "gateway.log")
	if err := EnableFileLogging(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(DisableFileLogging)
	payload := strings.Repeat("x", 1024*1024)
	for index := 0; index < 35; index++ {
		InfoF("diagnostic", map[string]interface{}{"padding": payload})
	}
	ErrorCF("tool.exec", "Exec command failed", map[string]interface{}{"exit_code": 7, "duration_ms": 12})
	DisableFileLogging()
	for _, name := range []string{path, path + ".1", path + ".2"} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() > 10_000_000 {
			t.Errorf("file exceeds 10 MB: %d", info.Size())
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("permissions = %o", info.Mode().Perm())
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
			if !json.Valid(line) {
				t.Fatal("invalid JSON record")
			}
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("unexpected fourth generation: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`"exit_code":7`)) || !bytes.Contains(data, []byte(`"duration_ms":12`)) {
		t.Fatal("recent operational metadata missing")
	}
}

func TestFileLoggingOversizedRecordAndErrorsKeepConsoleDiagnostics(t *testing.T) {
	var console bytes.Buffer
	output := log.Writer()
	log.SetOutput(&console)
	t.Cleanup(func() { log.SetOutput(output) })
	path := filepath.Join(t.TempDir(), "gateway.log")
	if err := EnableFileLogging(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(DisableFileLogging)
	Info(strings.Repeat("x", 10_000_000))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 10_000_000 {
		t.Fatalf("oversized record persisted: %d", info.Size())
	}
	if !strings.Contains(console.String(), "File logging failed") {
		t.Fatal("missing file failure diagnostic")
	}
	console.Reset()
	mu.Lock()
	logger.file.Close()
	mu.Unlock()
	ErrorC("test", "recent diagnostic")
	if !strings.Contains(console.String(), "File logging failed") || !strings.Contains(console.String(), "recent diagnostic") {
		t.Fatal("write failure suppressed console diagnostics")
	}
}

func TestFileLoggingConcurrentLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.log")
	t.Cleanup(DisableFileLogging)
	var workers sync.WaitGroup
	for index := 0; index < 4; index++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for iteration := 0; iteration < 50; iteration++ {
				SetLevel(INFO)
				Info("concurrent diagnostic")
				if err := EnableFileLogging(path); err != nil {
					t.Error(err)
				}
				DisableFileLogging()
			}
		}()
	}
	workers.Wait()
}

func TestFileLoggingFailedEnablePreservesCurrentFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.log")
	if err := EnableFileLogging(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(DisableFileLogging)
	if err := EnableFileLogging(filepath.Join(path, "missing")); err == nil {
		t.Fatal("expected open failure")
	}
	Info("still enabled")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("still enabled")) {
		t.Fatal("failed enable discarded active file")
	}
}

func TestFileLoggingRotationFailurePreservesRecentConsoleDiagnostic(t *testing.T) {
	var console bytes.Buffer
	output := log.Writer()
	log.SetOutput(&console)
	t.Cleanup(func() { log.SetOutput(output) })
	path := filepath.Join(t.TempDir(), "gateway.log")
	if err := EnableFileLogging(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(DisableFileLogging)
	if err := os.Truncate(path, 10_000_000); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".2", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path+".2", "obstruction"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	ErrorC("test", "rotation failed diagnostic")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 10_000_000 {
		t.Fatal("failed rotation grew file")
	}
	if !strings.Contains(console.String(), "File logging failed") || !strings.Contains(console.String(), "rotation failed diagnostic") {
		t.Fatal("rotation failure suppressed console diagnostics")
	}
}
