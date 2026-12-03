package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExecSandboxLinuxRuntime(t *testing.T) {
	parent := os.Getenv("GENCLAW_TEST_SANDBOX_WORKSPACES")
	if parent == "" {
		t.Skip("requires a disposable non-root Linux sandbox fixture")
	}
	workspace := filepath.Join(parent, "permitted")
	socket := os.Getenv("GENCLAW_TEST_SANDBOX_SOCKET")
	if socket == "" {
		if err := os.Chmod(workspace, 0500); err != nil {
			t.Fatal(err)
		}
		ownershipErr := verifyShellSandboxRuntime(workspace)
		if err := os.Chmod(workspace, 0700); err != nil {
			t.Fatal(err)
		}
		if ownershipErr == nil || !strings.Contains(ownershipErr.Error(), "must be owned by root") {
			t.Fatalf("expected a rejection based on parent ownership, got %v", ownershipErr)
		}
		t.Setenv(execSandboxEnv, "bubblewrap")
		t.Setenv(execSandboxRootEnv, parent)
	} else {
		t.Setenv(execSandboxEnv, "runner")
		t.Setenv(execRunnerSocketEnv, socket)
	}
	script := `set -eu
test -z "${GENCLAW_FIXTURE_GATEWAY_VALUE:-}"
test -z "${GENCLAW_FIXTURE_EXTRA_VALUE:-}"
test ! -e ../denied/marker
test ! -S /var/run/docker.sock
test "$(awk -F: 'NR > 2 { gsub(/ /,"",$1); print $1 }' /proc/net/dev)" = lo
python3 -c 'from pathlib import Path; Path("local-result.txt").write_text("local-isolation-ok")'
printf '# Synthetic document\n' | pandoc --from markdown --to plain > local-document.txt
grep -q 'Synthetic document' local-document.txt
quarto --version >/dev/null
cat local-result.txt
`
	if err := os.WriteFile(filepath.Join(workspace, "verify.sh"), []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GENCLAW_FIXTURE_GATEWAY_VALUE", "fixture")
	tool := NewExecTool(workspace, true)
	tool.SetExtraEnv(map[string]string{"GENCLAW_FIXTURE_EXTRA_VALUE": "fixture"})
	result := tool.Execute(context.Background(), map[string]any{"command": "sh verify.sh"})
	if result.IsError || !strings.Contains(result.ForLLM, "local-isolation-ok") {
		t.Fatalf("local isolation fixture failed: %s", result.ForLLM)
	}
	data, err := os.ReadFile(filepath.Join(workspace, "local-result.txt"))
	if err != nil || string(data) != "local-isolation-ok" {
		t.Fatalf("gateway could not read the job output: %q, %v", data, err)
	}
	if socket != "" {
		tool.SetTimeout(500 * time.Millisecond)
		result := tool.Execute(context.Background(), map[string]any{
			"command": "printf started > started.txt; sleep 1; printf finished > finished.txt",
		})
		if !result.IsError {
			t.Fatal("timed out runner job returned success")
		}
		if _, err := os.Stat(filepath.Join(workspace, "started.txt")); err != nil {
			t.Fatalf("cancellation fixture did not start: %v", err)
		}
		time.Sleep(time.Second)
		if _, err := os.Stat(filepath.Join(workspace, "finished.txt")); !os.IsNotExist(err) {
			t.Fatalf("job continued after disconnect: %v", err)
		}
	}

}
