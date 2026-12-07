package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestRoutingAddCmd_RejectsMissingValues(t *testing.T) {
	if os.Getenv("SCICLAW_TEST_ROUTING_PROCESS") == "1" {
		for index, arg := range os.Args {
			if arg == "--" {
				os.Args = append([]string{"sciclaw"}, os.Args[index+1:]...)
				routingCmd()
				os.Exit(0)
			}
		}
		t.Fatal("missing subprocess arguments")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--workspace", "--allow", "--label", "--mode", "--local-backend", "--local-model", "--local-preset", "--channel", "--chat-id"} {
		for _, nextOption := range []bool{false, true} {
			for _, markerExists := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/next-option=%t/marker=%t", flag, nextOption, markerExists), func(t *testing.T) {
					home := t.TempDir()
					t.Setenv("HOME", home)
					cfg := config.DefaultConfig()
					cfg.Routing.Mappings = []config.RoutingMapping{{
						Channel: "discord", ChatID: "123", Workspace: t.TempDir(),
						AllowedSenders: config.FlexibleStringSlice{"111"}, Label: "original",
					}}
					path := getConfigPath()
					if err := config.SaveConfig(path, cfg); err != nil {
						t.Fatal(err)
					}
					before, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					marker := routingReloadTriggerPath()
					stamp := time.Unix(1234567890, 0)
					if markerExists {
						if err := os.WriteFile(marker, []byte("unchanged"), 0600); err != nil {
							t.Fatal(err)
						}
						if err := os.Chtimes(marker, stamp, stamp); err != nil {
							t.Fatal(err)
						}
					}
					args := []string{"-test.run=^TestRoutingAddCmd_RejectsMissingValues$", "--", "routing", "add", "--channel", "discord", "--chat-id", "123", "--no-mention", flag}
					if nextOption {
						args = append(args, "--require-mention")
					}
					command := exec.Command(executable, args...)
					command.Env = append(os.Environ(), "SCICLAW_TEST_ROUTING_PROCESS=1")
					output, err := command.CombinedOutput()
					if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
						t.Errorf("exit = %v, want status 1; output: %s", err, output)
					}
					if !strings.Contains(string(output), "Error: "+flag+" requires a value") {
						t.Errorf("missing value diagnostic absent: %s", output)
					}
					after, err := os.ReadFile(path)
					if err != nil || !bytes.Equal(before, after) {
						t.Errorf("config changed or unreadable: %v", err)
					}
					if markerExists {
						contents, err := os.ReadFile(marker)
						if err != nil || string(contents) != "unchanged" {
							t.Errorf("reload marker changed: %q, %v", contents, err)
						}
						info, err := os.Stat(marker)
						if err != nil || !info.ModTime().Equal(stamp) {
							t.Errorf("reload marker timestamp changed: %v", err)
						}
					} else if _, err := os.Stat(marker); !os.IsNotExist(err) {
						t.Errorf("reload marker created: %v", err)
					}
				})
			}
		}
	}
}

func TestRoutingAddCmd_PreservesUnspecifiedFields(t *testing.T) {
	home := t.TempDir()
	workspaceA := t.TempDir()
	workspaceB := t.TempDir()
	t.Setenv("HOME", home)
	noMention := false
	cfg := config.DefaultConfig()
	cfg.Routing.Enabled = true
	cfg.Routing.Mappings = []config.RoutingMapping{{
		Channel:        "discord",
		ChatID:         "123",
		Workspace:      workspaceA,
		AllowedSenders: config.FlexibleStringSlice{"111"},
		Label:          "project-a",
		RequireMention: &noMention,
		Mode:           "phi",
		LocalBackend:   "ollama",
		LocalModel:     "m1",
		LocalPreset:    "fast",
	}}
	path := filepath.Join(home, ".picoclaw", "config.json")
	if err := config.SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}

	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	os.Args = []string{"sciclaw", "routing", "add", "--channel", "discord", "--chat-id", "123", "--workspace", workspaceB}
	if ok := captureRoutingAdd(t); !ok {
		t.Fatal("routing add reported failure")
	}

	got, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Routing.Mappings) != 1 {
		t.Fatalf("mappings = %d, want 1", len(got.Routing.Mappings))
	}
	m := got.Routing.Mappings[0]
	if m.Workspace != workspaceB {
		t.Fatalf("workspace = %q, want %q", m.Workspace, workspaceB)
	}
	if m.RequireMention == nil || *m.RequireMention {
		t.Fatalf("workspace update reset require_mention: %#v", m.RequireMention)
	}
	if m.Label != "project-a" || m.Mode != "phi" || m.LocalBackend != "ollama" || m.LocalModel != "m1" || m.LocalPreset != "fast" {
		t.Fatalf("workspace update changed unrelated fields: %#v", m)
	}
	if len(m.AllowedSenders) != 1 || m.AllowedSenders[0] != "111" {
		t.Fatalf("workspace update changed allowed_senders: %#v", m.AllowedSenders)
	}

	os.Args = []string{"sciclaw", "routing", "add", "--channel", "discord", "--chat-id", "123", "--label", ""}
	if !captureRoutingAdd(t) {
		t.Fatal("explicit empty label rejected")
	}
	cleared, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	m.Label = ""
	if !reflect.DeepEqual(cleared.Routing.Mappings, []config.RoutingMapping{m}) {
		t.Fatalf("empty label update changed unrelated fields: %#v", cleared.Routing.Mappings)
	}
}

func captureRoutingAdd(t *testing.T) (ok bool) {
	t.Helper()
	_ = captureStdout(t, func() { ok = routingAddCmd() })
	return ok
}

func TestRoutingAddCmd_ReturnsFalseWhenCLIErrors(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("HOME", home)
	cfg := config.DefaultConfig()
	cfg.Routing.Enabled = true
	cfg.Routing.Mappings = []config.RoutingMapping{{
		Channel:        "discord",
		ChatID:         "123",
		Workspace:      workspace,
		AllowedSenders: config.FlexibleStringSlice{"111"},
	}}
	if err := config.SaveConfig(filepath.Join(home, ".picoclaw", "config.json"), cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(workspace); err != nil {
		t.Fatal(err)
	}

	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	os.Args = []string{"sciclaw", "routing", "add", "--channel", "discord", "--chat-id", "123", "--require-mention"}
	if captureRoutingAdd(t) {
		t.Fatal("routing add reported success when the CLI printed an error")
	}
}

func TestRoutingListCmd_ShowsMentionPolicy(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("HOME", home)
	noMention := false
	cfg := config.DefaultConfig()
	cfg.Routing.Mappings = []config.RoutingMapping{{
		Channel:        "discord",
		ChatID:         "123",
		Workspace:      workspace,
		AllowedSenders: config.FlexibleStringSlice{"111"},
		RequireMention: &noMention,
	}}
	path := filepath.Join(home, ".picoclaw", "config.json")
	if err := config.SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, routingListCmd)
	if !strings.Contains(out, "require_mention: false") {
		t.Fatalf("routing list missing mention policy:\n%s", out)
	}
}

func TestApplyRoutingMappingUpdate_MentionOnlyPreservesAllFields(t *testing.T) {
	noMention := false
	existing := config.RoutingMapping{
		Channel:        "discord",
		ChatID:         "123",
		Workspace:      "/tmp/project-a",
		AllowedSenders: config.FlexibleStringSlice{"111", "222"},
		Label:          "project-a",
		RequireMention: &noMention,
		Mode:           "phi",
		LocalBackend:   "ollama",
		LocalModel:     "qwen3.5:4b",
		LocalPreset:    "balanced",
	}

	required := true
	got := applyRoutingMappingUpdate(existing, routingMappingUpdate{RequireMention: &required})

	if got.RequireMention == nil || !*got.RequireMention {
		t.Fatalf("require_mention = %#v, want true", got.RequireMention)
	}
	if got.Workspace != existing.Workspace || got.Label != existing.Label || got.Mode != existing.Mode ||
		got.LocalBackend != existing.LocalBackend || got.LocalModel != existing.LocalModel || got.LocalPreset != existing.LocalPreset {
		t.Fatalf("mention update changed unrelated fields: %#v", got)
	}
	if len(got.AllowedSenders) != 2 || got.AllowedSenders[0] != "111" || got.AllowedSenders[1] != "222" {
		t.Fatalf("mention update changed allowed_senders: %#v", got.AllowedSenders)
	}
}

func TestApplyRoutingMappingUpdate_WorkspacePreservesMentionPolicy(t *testing.T) {
	noMention := false
	existing := config.RoutingMapping{
		Channel:        "discord",
		ChatID:         "123",
		Workspace:      "/tmp/old",
		AllowedSenders: config.FlexibleStringSlice{"111"},
		Label:          "project-a",
		RequireMention: &noMention,
	}

	workspace := "/tmp/new"
	got := applyRoutingMappingUpdate(existing, routingMappingUpdate{Workspace: &workspace})

	if got.Workspace != "/tmp/new" {
		t.Fatalf("workspace = %q, want /tmp/new", got.Workspace)
	}
	if got.RequireMention == nil || *got.RequireMention {
		t.Fatalf("workspace update reset require_mention: %#v", got.RequireMention)
	}
	if got.Label != "project-a" || len(got.AllowedSenders) != 1 || got.AllowedSenders[0] != "111" {
		t.Fatalf("workspace update changed unrelated fields: %#v", got)
	}
}

func TestApplyRoutingMappingUpdate_ExplicitValuesOverride(t *testing.T) {
	required := true
	existing := config.RoutingMapping{
		Channel:        "discord",
		ChatID:         "123",
		Workspace:      "/tmp/old",
		AllowedSenders: config.FlexibleStringSlice{"111"},
		Label:          "old",
		RequireMention: &required,
		Mode:           "phi",
		LocalBackend:   "ollama",
	}

	noMention := false
	empty := ""
	cloud := "cloud"
	got := applyRoutingMappingUpdate(existing, routingMappingUpdate{
		Label:          &empty,
		RequireMention: &noMention,
		Mode:           &cloud,
		LocalBackend:   &empty,
	})

	if got.Label != "" || got.RequireMention == nil || *got.RequireMention || got.Mode != "cloud" || got.LocalBackend != "" {
		t.Fatalf("explicit update not applied: %#v", got)
	}
	if got.LocalModel != "" || got.LocalPreset != "" || len(got.AllowedSenders) != 1 {
		t.Fatalf("unset fields should be preserved: %#v", got)
	}
}

func TestApplyRoutingMappingUpdate_NewMappingDefaultsToMentionRequired(t *testing.T) {
	workspace := "/tmp/project-a"
	got := applyRoutingMappingUpdate(config.RoutingMapping{}, routingMappingUpdate{
		Channel:        "discord",
		ChatID:         "123",
		Workspace:      &workspace,
		AllowedSenders: config.FlexibleStringSlice{"111"},
	})

	if got.RequireMention != nil {
		t.Fatalf("new mapping require_mention = %#v, want nil (required by default)", got.RequireMention)
	}
	if !got.MentionRequired() {
		t.Fatal("new mapping should require mention by default")
	}
}
