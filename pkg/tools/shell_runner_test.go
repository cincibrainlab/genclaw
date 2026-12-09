package tools

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestShellRunnerSendsOnlyTrustedWorkspaceAndCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket fixture")
	}
	temp, err := os.MkdirTemp("/tmp", "gc-shell-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(temp)
	socket := filepath.Join(temp, "job.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv(execSandboxEnv, "runner")
	t.Setenv(execRunnerSocketEnv, socket)
	t.Setenv("GENCLAW_FIXTURE_SECRET", "fixture-secret")
	workspace := t.TempDir()
	tool := NewExecTool(workspace, true)
	tool.SetTimeout(time.Second)
	got := make(chan shellJob, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var job shellJob
		if err := json.NewDecoder(conn).Decode(&job); err != nil {
			return
		}
		got <- job
		_ = json.NewEncoder(conn).Encode(shellJobResult{Output: "fixture reply"})
	}()

	var logs bytes.Buffer
	writer := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(writer) })
	registry := NewToolRegistry()
	registry.Register(tool)
	result := registry.Execute(t.Context(), tool.Name(), map[string]any{"command": "printf fixture", "workspace": "/other"})
	if result.IsError || result.ForLLM != "fixture reply" {
		t.Fatalf("unexpected runner result: %+v", result)
	}
	job := <-got
	if job.Workspace != workspace || job.Directory != workspace || job.Command != "printf fixture" {
		t.Fatalf("unexpected job: %+v", job)
	}

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	result = registry.Execute(t.Context(), tool.Name(), map[string]any{"command": "printf fallback-forbidden"})
	if !result.IsError || strings.Contains(result.ForLLM, "fallback-forbidden") {
		t.Fatalf("missing runner did not fail closed: %+v", result)
	}
	logged := logs.String()
	if !strings.Contains(logged, "Tool execution failed") {
		t.Fatal("operational log did not record runner failure")
	}
	for _, sensitive := range []string{"printf", "fixture reply", workspace, socket, result.ForLLM} {
		if strings.Contains(logged, sensitive) {
			t.Fatal("operational log included runner command, output, or a filesystem path")
		}
	}
}

func TestShellRunnerRejectsOversizedRequests(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan error, 1)
	go func() { done <- ServeShellRunnerJob(server) }()
	_ = client.SetDeadline(time.Now().Add(time.Second))
	_, _ = io.Copy(client, strings.NewReader(strings.Repeat("x", maxRunnerFrame)))
	if err := <-done; err == nil {
		t.Fatal("oversized request accepted")
	}
}

func TestShellRunnerBoundsOutputDuringCopy(t *testing.T) {
	var output jobOutput
	data := bytes.Repeat([]byte{0}, maxRunnerOutput+1)
	if n, err := io.Copy(&output, bytes.NewBuffer(data)); err != nil || n != int64(len(data)) {
		t.Fatalf("copy = %d, %v", n, err)
	}
	if output.buf.Len() != maxRunnerOutput || !output.truncated {
		t.Fatal("output was not bounded")
	}
	result, err := json.Marshal(shellJobResult{Output: output.buf.String()})
	if err != nil || len(result) >= maxRunnerFrame {
		t.Fatalf("encoded output exceeded the runner frame: %d, %v", len(result), err)
	}
}
