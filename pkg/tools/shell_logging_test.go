//go:build !windows

package tools

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"

	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/logger"
)

func TestExecToolFailureLogsOnlyOperationalMetadata(t *testing.T) {
	var logs bytes.Buffer
	writer := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(writer) })

	path := filepath.Join(t.TempDir(), "gateway.log")
	if err := logger.EnableFileLogging(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logger.DisableFileLogging)

	tool := NewExecTool(t.TempDir(), true)
	registry := NewToolRegistry()
	registry.Register(tool)
	args := map[string]any{"command": "printf '%s' 'synthetic-stderr-marker synthetic-credential-marker' >&2; exit 7"}
	log.Print(ToolCallLogMessage(tool.Name(), args))
	result := registry.Execute(context.Background(), tool.Name(), args)
	if !result.IsError || !strings.Contains(result.ForLLM, "synthetic-stderr-marker") {
		t.Fatalf("caller did not receive the expected command failure: %+v", result)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`"exit_code":7`)) || !bytes.Contains(data, []byte(`"total_ms":`)) || !bytes.Contains(data, []byte("Exec command failed")) {
		t.Fatal("file log lost operational status/duration")
	}
	got := logs.String() + string(data)
	if !strings.Contains(got, "Exec command failed") || !strings.Contains(got, "exit_code=7") {
		t.Fatalf("operational log is missing the failure status: %s", got)
	}
	for _, sensitive := range []string{"synthetic-stderr-marker", "synthetic-credential-marker", "printf", tool.workingDir} {
		if strings.Contains(got, sensitive) {
			t.Fatalf("operational log included command, process output, or workspace path")
		}
	}
}
