package tools

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIsolatedShellMountsOnlyMappedWorkspace(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(root, "workspace-a")
	nested := filepath.Join(workspace, "results")
	sibling := filepath.Join(root, "workspace-b")
	for _, dir := range []string{nested, sibling} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}

	args, err := isolatedShellArgs(root, workspace, nested, "printf fixture")
	if err != nil {
		t.Fatal(err)
	}
	bind := slices.Index(args, "--bind")
	if bind < 0 || !slices.Equal(args[bind:bind+3], []string{"--bind", workspace, workspace}) {
		t.Fatalf("unexpected workspace mount: %v", args)
	}
	for _, option := range []string{"--clearenv", "--unshare-net", "--disable-userns", "--remount-ro", nested} {
		if !slices.Contains(args, option) {
			t.Errorf("required isolation setting is missing: %q", option)
		}
	}
	if slices.Contains(args, sibling) {
		t.Fatal("unexpected sibling workspace mount")
	}
	if _, err := isolatedShellArgs(root, workspace, sibling, "printf fixture"); err == nil {
		t.Fatal("sibling working directory was accepted")
	}
	if _, err := isolatedShellArgs(root, nested, nested, "printf fixture"); err == nil {
		t.Fatal("nested path was accepted as a workspace identity")
	}
}

func TestIsolatedShellRejectsUnmappedGatewayWorkspace(t *testing.T) {
	root := t.TempDir()
	defaultWorkspace := t.TempDir()
	if _, err := isolatedShellArgs(root, defaultWorkspace, defaultWorkspace, "printf fixture"); err == nil {
		t.Fatal("unmapped default workspace was accepted")
	}
}

func TestIsolatedShellRejectsUnstableWorkspaceBinding(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(root, "workspace")
	target := filepath.Join(root, "other-workspace")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, workspace); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if _, err := isolatedShellArgs(root, workspace, workspace, "printf fixture"); err == nil {
		t.Fatal("workspace alias was accepted")
	}
}

func TestExecSandboxInvalidModeFailsClosed(t *testing.T) {
	t.Setenv(execSandboxEnv, "incorrect")
	tool := NewExecTool(t.TempDir(), true)
	result := tool.Execute(context.Background(), map[string]any{"command": "printf sandbox-command-ran"})
	if !result.IsError || !strings.Contains(result.ForLLM, "invalid shell isolation mode") ||
		strings.Contains(result.ForLLM, "sandbox-command-ran") {
		t.Fatalf("invalid sandbox unexpectedly ran the command: %+v", result)
	}
}
