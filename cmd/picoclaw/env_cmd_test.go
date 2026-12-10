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
	args, err := dockerGatewayArgs("image", paths.UserHome(), paths.StateHome(), paths.DefaultWorkspace())
	if err != nil {
		t.Fatal(err)
	}
	for _, mount := range []string{legacy + ":/root/.picoclaw", visible + ":/root/genclaw"} {
		if !slices.Contains(args, mount) {
			t.Errorf("missing mount %s: %v", mount, args)
		}
	}
	for _, override := range []string{"SCICLAW_HOME=/root/genclaw", "SCICLAW_STATE_HOME=/root/.picoclaw"} {
		if !slices.Contains(args, override) {
			t.Errorf("missing container root override %s: %v", override, args)
		}
	}
}

func TestDockerGatewayMountsConfiguredExternalWorkspace(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "external")
	shared := filepath.Join(home, "shared")
	args, err := dockerGatewayArgs("image", filepath.Join(home, "visible"), filepath.Join(home, "state"), workspace, shared)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{workspace, shared} {
		if !slices.Contains(args, path+":"+path) {
			t.Fatalf("external workspace %s not mounted: %v", path, args)
		}
	}
}

func TestDockerGatewayCommandMapsHomeRelativeWorkspaces(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SCICLAW_HOME", filepath.Join(home, "visible"))
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
	for _, name := range []string{"default-research", "shared-research", "routed-research", "bin", "state"} {
		if err := os.MkdirAll(filepath.Join(home, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(home, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(home, "bin", "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	raw := `{"agents":{"defaults":{"workspace":"~/default-research","shared_workspace":"~/shared-research"}},"routing":{"mappings":[{"channel":"discord","chat_id":"one","workspace":"~/routed-research","allowed_senders":["user"]}]}}`
	if err := os.WriteFile(filepath.Join(home, "state", "config.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runUnifyCommand(t, home, "docker", "gateway", "image")
	if err != nil {
		t.Fatalf("docker command: %v %s", err, out)
	}
	for _, name := range []string{"default-research", "shared-research", "routed-research"} {
		want := filepath.Join(home, name) + ":/root/" + name
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestDockerGatewayCommandRejectsConflictingRootMount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SCICLAW_HOME", filepath.Join(home, "visible"))
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
	for _, name := range []string{"genclaw", "bin", "state"} {
		if err := os.MkdirAll(filepath.Join(home, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(home, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	marker := filepath.Join(home, "docker-ran")
	if err := os.WriteFile(filepath.Join(home, "bin", "docker"), []byte("#!/bin/sh\ntouch \"$HOME/docker-ran\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	raw := `{"agents":{"defaults":{"workspace":"~/genclaw"}}}`
	if err := os.WriteFile(filepath.Join(home, "state", "config.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runUnifyCommand(t, home, "docker", "gateway", "image")
	if err == nil || !strings.Contains(out, "/root/genclaw") {
		t.Fatalf("expected actionable conflict error: %v %s", err, out)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("docker was invoked: %v", err)
	}
}

func TestDockerGatewayMountTargetCollisions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	visible := filepath.Join(home, "visible")
	state := filepath.Join(home, "state")
	for _, tc := range []struct {
		name       string
		visible    string
		state      string
		workspaces []string
		conflict   bool
	}{
		{"visible root same source", filepath.Join(home, "genclaw"), state, []string{"~/genclaw"}, false},
		{"visible root different source", visible, state, []string{"~/genclaw"}, true},
		{"state root same source", visible, filepath.Join(home, ".genclaw"), []string{"~/.genclaw"}, false},
		{"state root different source", visible, state, []string{"~/.genclaw"}, true},
		{"workspace same source", visible, state, []string{"~/research", "~/research/."}, false},
		{"workspace different source", visible, state, []string{"~/research", "/root/research"}, true},
		{"nested same source", visible, state, []string{"~/research", "~/research/sub"}, false},
		{"nested different source", visible, state, []string{"~/research", "/root/research/sub"}, true},
		{"nested different source reverse", visible, state, []string{"/root/research/sub", "~/research"}, true},
		{"nested root same source", filepath.Join(home, "genclaw"), state, []string{"~/genclaw/sub"}, false},
		{"nested root different source", visible, state, []string{"~/genclaw/sub"}, true},
		{"prefix is not nesting", visible, state, []string{"~/sciclaw2"}, false},
		{"root target shadows fixed mounts", visible, state, []string{"~/.."}, true},
		{"relative workspace cannot be mounted", visible, state, []string{"relative/research"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, err := dockerGatewayArgs("image", tc.visible, tc.state, tc.workspaces...)
			if tc.conflict {
				if err == nil || !strings.Contains(err.Error(), "choose separate") {
					t.Fatalf("expected actionable conflict: %v %#v", err, args)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			targets := map[string]bool{}
			for i := 0; i+1 < len(args); i++ {
				if args[i] != "-v" {
					continue
				}
				_, target, ok := strings.Cut(args[i+1], ":")
				if !ok || targets[target] {
					t.Fatalf("duplicate or invalid target %q: %#v", target, args)
				}
				targets[target] = true
			}
		})
	}
}

func TestDockerGatewayMountSymlinkSources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	store := filepath.Join(home, "store")
	if err := os.MkdirAll(filepath.Join(store, "research"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(store, filepath.Join(home, "genclaw")); err != nil {
		t.Skip(err)
	}
	state := filepath.Join(home, "state")
	for _, workspace := range []string{"~/genclaw", "~/genclaw/research", "~/genclaw/not-created/child"} {
		if _, err := dockerGatewayArgs("image", store, state, workspace); err != nil {
			t.Errorf("equivalent source %s rejected: %v", workspace, err)
		}
	}
	other := filepath.Join(home, "other")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := dockerGatewayArgs("image", other, state, "~/genclaw/research"); err == nil {
		t.Fatal("different physical roots accepted")
	}
	if _, err := dockerGatewayArgs("image", other, state, "~/genclaw/not-created/child"); err == nil {
		t.Fatal("different missing descendants accepted")
	}
	if err := os.Symlink(filepath.Join(home, "missing-target"), filepath.Join(home, "dangling")); err != nil {
		t.Fatal(err)
	}
	if _, err := dockerGatewayArgs("image", store, state, "~/dangling", "/root/dangling"); err == nil {
		t.Fatal("dangling conflicting source accepted")
	}
}

func TestDockerGatewayCommandAcceptsSymlinkWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SCICLAW_HOME", filepath.Join(home, "visible"))
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
	for _, name := range []string{"visible/research", "bin", "state"} {
		if err := os.MkdirAll(filepath.Join(home, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, "visible"), filepath.Join(home, "sciclaw")); err != nil {
		t.Skip(err)
	}
	t.Setenv("PATH", filepath.Join(home, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(home, "bin", "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "state", "config.json"), []byte(`{"agents":{"defaults":{"workspace":"~/sciclaw/research"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runUnifyCommand(t, home, "docker", "gateway", "image")
	want := filepath.Join(home, "sciclaw", "research") + ":/root/sciclaw/research"
	if err != nil || !strings.Contains(out, want) {
		t.Fatalf("expected symlink workspace mount %q: %v %s", want, err, out)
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
	for _, path := range []string{filepath.Join(external, "sessions"), filepath.Join(home, "shared"), filepath.Join(home, "routed")} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(visible, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"agents":  map[string]any{"defaults": map[string]any{"workspace": "~/external", "shared_workspace": "~/shared"}},
		"routing": map[string]any{"mappings": []any{map[string]any{"channel": "discord", "chat_id": "one", "workspace": "~/routed", "allowed_senders": []string{"user"}}}},
	})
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
	generated, err := dockerGatewayArgs("alpine:latest", visible, legacy, cfg.Agents.Defaults.Workspace, cfg.Agents.Defaults.SharedWorkspace, cfg.Routing.Mappings[0].Workspace)
	if err != nil {
		t.Fatal(err)
	}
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
	args, err := dockerGatewayArgs("example/sciclaw:test", "/host/sciclaw", "/host/.sciclaw", "/host/sciclaw/workspaces/default")
	if err != nil {
		t.Fatal(err)
	}
	for _, mount := range []string{
		"/host/sciclaw:/root/genclaw",
		"/host/sciclaw:/host/sciclaw",
		"/host/.sciclaw:/root/.genclaw",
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
