package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/auth"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
	"github.com/sipeed/picoclaw/pkg/session"
)

func TestGatewayReportsSessionInitializationInEveryMode(t *testing.T) {
	for _, mode := range []string{"default", "jobs", "routed"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("SCICLAW_HOME", filepath.Join(home, "visible"))
			t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
			cfg := config.DefaultConfig()
			cfg.Agents.Defaults.Model = "gpt-4o"
			cfg.Providers.OpenAI.APIKey = "test-key"
			cfg.Jobs.Enabled = mode == "jobs"
			cfg.Jobs.DiscordAsyncDefault = mode == "jobs"
			cfg.Routing.Enabled = mode == "routed"
			if err := config.SaveConfig(paths.ConfigPath(), cfg); err != nil {
				t.Fatal(err)
			}
			dir := paths.WorkspaceStateDir(cfg.WorkspacePath())
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "sessions"), []byte("not a directory"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUnifyCommandHelper$")
			cmd.Env = append(os.Environ(), "TEST_UNIFY_COMMAND=1", "TEST_UNIFY_STATE="+filepath.Join(home, "state"), `TEST_UNIFY_ARGS=["gateway"]`)
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil || err == nil || !strings.Contains(string(out), "Gateway initialization failed") {
				t.Fatalf("gateway %s did not fail promptly: %v %s", mode, err, out)
			}
		})
	}
}

func TestLegacyRuntimeSelectionHelper(t *testing.T) {
	if os.Getenv("TEST_LEGACY_SELECTION") != "1" {
		return
	}
	os.Args = []string{"sciclaw", "version"}
	main()
	cred, err := auth.GetCredential("openai")
	if err != nil || cred == nil || cred.AccessToken != "old" {
		t.Fatalf("legacy auth: %#v %v", cred, err)
	}
	cred.AccessToken = "new"
	if err := auth.SetCredential("openai", cred); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(paths.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	sm := session.NewSessionManager(filepath.Join(paths.WorkspaceStateDir(cfg.WorkspacePath()), "sessions"))
	if got := sm.GetOrCreate("chat").Messages; len(got) != 1 || got[0].Content != "old" {
		t.Fatalf("legacy session: %#v", got)
	}
	sm.AddMessage("chat", "user", "new")
	if err := sm.Save("chat"); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyRuntimeSelectionUpdatesLegacyAuthAndSession(t *testing.T) {
	home := t.TempDir()
	for name, data := range map[string]string{
		".picoclaw/config.json":                  "{}",
		".picoclaw/auth.json":                    `{"credentials":{"openai":{"access_token":"old"}}}`,
		".picoclaw/workspace/sessions/chat.json": `{"key":"chat","messages":[{"role":"user","content":"old"}]}`,
	} {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLegacyRuntimeSelectionHelper$")
	cmd.Env = append(os.Environ(), "TEST_LEGACY_SELECTION=1", "HOME="+home, "SCICLAW_HOME="+filepath.Join(home, "visible"), "SCICLAW_STATE_HOME="+filepath.Join(home, "state"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("legacy runtime: %v %s", err, out)
	}
	for _, name := range []string{".picoclaw/auth.json", ".picoclaw/workspace/sessions/chat.json"} {
		data, err := os.ReadFile(filepath.Join(home, name))
		if err != nil || !strings.Contains(string(data), `"new"`) {
			t.Fatalf("%s not updated: %s %v", name, data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "state")); !os.IsNotExist(err) {
		t.Fatalf("override unexpectedly written: %v", err)
	}
}

func TestUnifyCommandHelper(t *testing.T) {
	if os.Getenv("TEST_UNIFY_COMMAND") != "1" {
		return
	}
	os.Setenv("SCICLAW_STATE_HOME", os.Getenv("TEST_UNIFY_STATE"))
	os.Args = []string{"sciclaw", "migrate", "--unify", "--dry-run"}
	if raw := os.Getenv("TEST_UNIFY_ARGS"); raw != "" {
		var args []string
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			t.Fatal(err)
		}
		os.Args = append([]string{"sciclaw"}, args...)
	}
	main()
}

func TestConcurrentAutomaticAndManualUnify(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".picoclaw")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, args := range [][]string{{"version"}, {"migrate", "--unify"}, {"version"}, {"migrate", "--unify"}} {
		wg.Add(1)
		go func(args []string) {
			defer wg.Done()
			if out, err := runUnifyCommand(t, home, args...); err != nil {
				t.Errorf("%v: %v %s", args, err, out)
			}
		}(args)
	}
	wg.Wait()
}

func TestFreshLaunchDoesNotMigrate(t *testing.T) {
	home := t.TempDir()
	if out, err := runUnifyCommand(t, home, "version"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, "state")); !os.IsNotExist(err) {
		t.Fatalf("fresh launch created state: %v", err)
	}
}

func TestStartupConfigOnlyWithUnusableVisibleRoot(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".picoclaw"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".picoclaw", "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "visible"), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runUnifyCommand(t, home, "status")
	if err != nil || !strings.Contains(out, "Config:") || strings.Contains(out, "Migration failed") {
		t.Fatalf("startup blocked: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, "state", "config.json")); !os.IsNotExist(err) {
		t.Fatalf("startup migrated config: %v", err)
	}
}

func TestEmptyLegacyDirectoryAllowsOnboarding(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".picoclaw"), 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := runUnifyCommand(t, home, "onboard", "--yes"); err != nil || strings.Contains(out, "Migration failed") {
		t.Fatalf("onboarding blocked: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, "state", "config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyDataWithoutConfigAllowsOnboarding(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".picoclaw")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "auth.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runUnifyCommand(t, home, "onboard", "--yes"); err != nil {
		t.Fatalf("fresh onboarding failed: %v %s", err, out)
	}
}

func TestOpenClawDryRunRemainsSeparate(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".picoclaw", ".openclaw"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".picoclaw", "config.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runUnifyCommand(t, home, "migrate", "--dry-run"); err != nil || !strings.Contains(out, "OpenClaw") {
		t.Fatalf("OpenClaw dry-run failed: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, "state")); !os.IsNotExist(err) {
		t.Fatalf("OpenClaw dry-run created state: %v", err)
	}
}

func TestUnifyKeepsAgentJSONStdoutClean(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".picoclaw", "state"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{".picoclaw/config.json": "{}", ".picoclaw/item": "old", "state/item": "new"} {
		if err := os.WriteFile(filepath.Join(home, path), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestUnifyCommandHelper$")
	cmd.Env = append(os.Environ(), "TEST_UNIFY_COMMAND=1", "HOME="+home, "SCICLAW_HOME="+filepath.Join(home, "visible"), "TEST_UNIFY_STATE="+filepath.Join(home, "state"), `TEST_UNIFY_ARGS=["agent","--json","-m","hello"]`)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run()
	if !json.Valid(bytes.TrimSpace(stdout.Bytes())) {
		t.Fatalf("stdout is not JSON: %q; stderr: %s", stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "migrate --unify") {
		t.Fatalf("missing legacy notice on stderr: %s", stderr.String())
	}
}

func TestAgentHelpLikeMessageStillLoadsConfig(t *testing.T) {
	for _, message := range []string{"--help", "-h"} {
		t.Run(message, func(t *testing.T) {
			home := t.TempDir()
			if err := os.MkdirAll(filepath.Join(home, ".picoclaw"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, ".picoclaw", "config.json"), []byte("invalid"), 0600); err != nil {
				t.Fatal(err)
			}
			out, err := runUnifyCommand(t, home, "agent", "-m", message)
			if err == nil || !strings.Contains(out, "migrate --unify") {
				t.Fatalf("invalid config was not reported: %v %s", err, out)
			}
		})
	}
}

func TestAgentJSONMigrationFailure(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".picoclaw"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".picoclaw", "config.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestUnifyCommandHelper$")
	cmd.Env = append(os.Environ(), "TEST_UNIFY_COMMAND=1", "HOME="+home, "SCICLAW_HOME="+filepath.Join(home, "visible"), "TEST_UNIFY_STATE="+filepath.Join(home, "state"), `TEST_UNIFY_ARGS=["agent","--json","-m","hello"]`)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err == nil {
		t.Fatal("migration failure exited successfully")
	}
	var result agentDirectResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result.Response == "" {
		t.Fatalf("missing structured failure: %q (%v)", stdout.String(), err)
	}
	if !strings.Contains(stderr.String(), "migrate --unify") {
		t.Fatalf("missing diagnostic: %s", stderr.String())
	}
}

func TestActualHelpRemainsAvailableDuringMigrationFailure(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".picoclaw"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".picoclaw", "config.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runUnifyCommand(t, home, "web", "--help")
	if err != nil || !strings.Contains(out, "Usage:") {
		t.Fatalf("help unavailable: %v %s", err, out)
	}
}

func runUnifyCommand(t *testing.T, home string, args ...string) (string, error) {
	t.Helper()
	encoded, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestUnifyCommandHelper$")
	cmd.Env = append(os.Environ(), "TEST_UNIFY_COMMAND=1", "HOME="+home, "SCICLAW_HOME="+filepath.Join(home, "visible"), "TEST_UNIFY_STATE="+filepath.Join(home, "state"), "TEST_UNIFY_ARGS="+string(encoded))
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func TestStartupDoesNotUnifyAndManualUnifyWorks(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".picoclaw")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(legacy, "config.json")
	if err := os.WriteFile(config, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runUnifyCommand(t, home, "version")
	if err != nil || !strings.Contains(out, "migrate --unify") {
		t.Fatalf("version should not migrate: %v %s", err, out)
	}
	if _, err := runUnifyCommand(t, home, "migrate", "--help"); err != nil {
		t.Fatalf("help blocked: %v", err)
	}
	if err := os.WriteFile(config, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err = runUnifyCommand(t, home, "status"); err != nil || !strings.Contains(out, "Config:") || strings.Contains(out, "Error loading config") {
		t.Fatalf("retry failed: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, "state", "config.json")); !os.IsNotExist(err) {
		t.Fatalf("startup migrated config: %v", err)
	}
	if out, err = runUnifyCommand(t, home, "migrate", "--unify"); err != nil {
		t.Fatalf("manual migration failed: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(legacy, "later"), []byte("later"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err = runUnifyCommand(t, home, "version"); err != nil {
		t.Fatalf("second launch failed: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, "state", "later")); !os.IsNotExist(err) {
		t.Fatalf("migration repeated: %v", err)
	}
}

func TestStartupUsesPicoClawWithoutMigrating(t *testing.T) {
	home := t.TempDir()
	for path, content := range map[string]string{
		".picoclaw/config.json":   "{}",
		".sciclaw/config.json":    "{}",
		"sciclaw/profile/SOUL.md": "split profile",
	} {
		name := filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := runUnifyCommand(t, home, "version"); err != nil || !strings.Contains(out, "migrate --unify") {
		t.Fatalf("startup notice: %v %s", err, out)
	}
	for _, path := range []string{"state", "visible"} {
		if _, err := os.Stat(filepath.Join(home, path)); !os.IsNotExist(err) {
			t.Errorf("startup created %s: %v", path, err)
		}
	}
}

func TestLegacyStatusAndGenClawPrecedence(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".picoclaw")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func() string {
		cmd := exec.Command(os.Args[0], "-test.run=^TestUnifyCommandHelper$")
		cmd.Env = append(os.Environ(), "TEST_UNIFY_COMMAND=1", "HOME="+home, "SCICLAW_HOME=", "TEST_UNIFY_STATE=", `TEST_UNIFY_ARGS=["status"]`)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("status: %v %s", err, out)
		}
		return string(out)
	}
	if out := run(); !strings.Contains(out, filepath.Join(legacy, "config.json")) || !strings.Contains(out, "migrate --unify") {
		t.Fatalf("legacy config not selected: %s", out)
	}
	gen := filepath.Join(home, ".genclaw")
	if err := os.MkdirAll(gen, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gen, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if out := run(); !strings.Contains(out, filepath.Join(gen, "config.json")) || strings.Contains(out, "migrate --unify") {
		t.Fatalf("GenClaw config not preferred: %s", out)
	}
}

func TestManualUnifyReportsConflicts(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".picoclaw", "state"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{".picoclaw/config.json": "{}", ".picoclaw/item": "old", "state/item": "new"} {
		if err := os.WriteFile(filepath.Join(home, path), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := runUnifyCommand(t, home, "migrate", "--unify")
	if err != nil || !strings.Contains(out, "skipped existing file") {
		t.Fatalf("missing conflict warning: %v %s", err, out)
	}
}

func TestUnifyDryRunDoesNotMigrate(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".picoclaw")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(home, "state")
	cmd := exec.Command(os.Args[0], "-test.run=^TestUnifyCommandHelper$")
	cmd.Env = append(os.Environ(), "TEST_UNIFY_COMMAND=1", "HOME="+home, "SCICLAW_HOME="+filepath.Join(home, "visible"), "TEST_UNIFY_STATE="+state)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("dry run failed: %v: %s", err, out)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("dry run created state: %v", err)
	}
}
