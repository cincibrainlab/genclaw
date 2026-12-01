package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
)

func TestSessionSecurityWarningStatesUnverifiedRisks(t *testing.T) {
	var output bytes.Buffer
	warnSessionStorageSecurity(&output)
	for _, word := range []string{"ancestors", "ACL"} {
		if !strings.Contains(output.String(), word) {
			t.Fatalf("missing %s warning: %s", word, output.String())
		}
	}
}

func TestGatewayWaitPropagatesAgentFailure(t *testing.T) {
	signals := make(chan os.Signal)
	failures := make(chan error, 1)
	want := errors.New("session initialization failed")
	failures <- want
	if err := waitGatewayExit(signals, failures); !errors.Is(err, want) {
		t.Fatalf("gateway ignored failure: %v", err)
	}
}

func TestDockerGatewayLegacyMountsActualWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	visible := filepath.Join(home, "visible")
	t.Setenv("SCICLAW_HOME", visible)
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
	paths.SetLegacyRuntime(true)
	t.Cleanup(func() { paths.SetLegacyRuntime(false) })
	legacy := filepath.Join(home, ".picoclaw")
	args := dockerGatewayArgs("image", paths.UserHome(), paths.StateHome(), paths.DefaultWorkspace())
	for _, mount := range []string{legacy + ":/root/.picoclaw", visible + ":/root/sciclaw"} {
		if !slices.Contains(args, mount) {
			t.Errorf("missing mount %s: %v", mount, args)
		}
	}
}

func TestDockerGatewayMountsConfiguredExternalWorkspace(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "external")
	shared := filepath.Join(home, "shared")
	args := dockerGatewayArgs("image", filepath.Join(home, "visible"), filepath.Join(home, "state"), workspace, shared)
	for _, path := range []string{workspace, shared} {
		if !slices.Contains(args, path+":"+path) {
			t.Fatalf("external workspace %s not mounted: %v", path, args)
		}
	}
}

func TestDockerGatewayGeneratedLegacyCommandContainer(t *testing.T) {
	if os.Getenv("SCICLAW_DOCKER_INTEGRATION") != "1" {
		t.Skip("set SCICLAW_DOCKER_INTEGRATION=1")
	}
	host, err := exec.Command("docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_HOST", strings.TrimSpace(string(host)))
	home := t.TempDir()
	t.Setenv("HOME", home)
	visible := filepath.Join(home, "visible")
	t.Setenv("SCICLAW_HOME", visible)
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "override"))
	paths.SetLegacyRuntime(true)
	t.Cleanup(func() { paths.SetLegacyRuntime(false) })
	legacy := filepath.Join(home, ".picoclaw")
	external := filepath.Join(home, "external")
	if err := os.MkdirAll(filepath.Join(external, "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(visible, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"agents": map[string]any{"defaults": map[string]any{"workspace": external}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(external, "sessions", "chat.json"), []byte(`{"key":"discord:chat","messages":[{"role":"user","content":"legacy"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "sciclaw")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	cfg, err := config.LoadConfig(paths.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	generated := dockerGatewayArgs("alpine:latest", visible, legacy, cfg.WorkspacePath())
	args := []string{}
	for i := 0; i < len(generated); i++ {
		switch generated[i] {
		case "-it":
		case "-p":
			i++
		case "alpine:latest":
			args = append(args, "--pull=never", "--network=none", "-e", "SCICLAW_HOME=/root/sciclaw", "-e", "SCICLAW_STATE_HOME=/root/.sciclaw", "-v", bin+":/test/sciclaw:ro", "--entrypoint", "/test/sciclaw", generated[i])
		case "gateway":
			args = append(args, "archive", "discord", "list")
		default:
			args = append(args, generated[i])
		}
	}
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "discord:chat | messages=1") || !strings.Contains(string(out), "migrate --unify") {
		t.Fatalf("generated Docker command: %v %s", err, out)
	}
}

func TestTuiCmdRunsLocalAppTUI(t *testing.T) {
	orig := runAppTUI
	t.Cleanup(func() { runAppTUI = orig })

	called := false
	runAppTUI = func() { called = true }
	tuiCmd()
	if !called {
		t.Fatal("expected tuiCmd to invoke local app launcher")
	}
}

func TestDockerGatewayArgsMountSeparateRoots(t *testing.T) {
	args := dockerGatewayArgs("example/sciclaw:test", "/host/sciclaw", "/host/.sciclaw", "/host/sciclaw/workspaces/default")
	for _, mount := range []string{
		"/host/sciclaw:/root/sciclaw",
		"/host/sciclaw:/host/sciclaw",
		"/host/.sciclaw:/root/.sciclaw",
	} {
		if !slices.Contains(args, mount) {
			t.Fatalf("missing mount %q in %#v", mount, args)
		}
	}
	for _, arg := range args {
		if arg == "/host/.picoclaw:/root/.picoclaw" {
			t.Fatalf("unexpected PicoClaw mount in %#v", args)
		}
	}
}

func TestPackagedVMHelperRootsUseSciClawShareOnly(t *testing.T) {
	roots := packagedVMHelperRoots("/opt/homebrew/bin/sciclaw")
	if len(roots) != 1 || roots[0] != "/opt/homebrew/share/sciclaw/deploy" {
		t.Fatalf("unexpected packaged helper roots: %#v", roots)
	}
}
