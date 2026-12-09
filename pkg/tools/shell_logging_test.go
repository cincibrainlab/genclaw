//go:build !windows

package tools

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
)

func TestExecToolFailureLogsOnlyOperationalMetadata(t *testing.T) {
	var logs bytes.Buffer
	writer := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(writer) })

	tool := NewExecTool(t.TempDir(), true)
	registry := NewToolRegistry()
	registry.Register(tool)
	args := map[string]any{"command": "printf '%s' 'synthetic-stderr-marker' >&2; exit 7"}
	log.Print(ToolCallLogMessage(tool.Name(), args))
	result := registry.Execute(context.Background(), tool.Name(), args)
	if !result.IsError || !strings.Contains(result.ForLLM, "synthetic-stderr-marker") {
		t.Fatalf("caller did not receive the expected command failure: %+v", result)
	}

	got := logs.String()
	if !strings.Contains(got, "Exec command failed") || !strings.Contains(got, "exit_code=7") {
		t.Fatalf("operational log is missing the failure status: %s", got)
	}
	for _, sensitive := range []string{"synthetic-stderr-marker", "printf", tool.workingDir} {
		if strings.Contains(got, sensitive) {
			t.Fatalf("operational log included command, process output, or workspace path")
		}
	}
}
