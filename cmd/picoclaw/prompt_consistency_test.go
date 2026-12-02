package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
)

func TestPromptCLISessionLookupConsistency(t *testing.T) {
	for _, resolution := range []string{"explicit", "routed"} {
		for _, mode := range []string{"legacy only", "managed duplicate", "picoclaw", "picoclaw symlink"} {
			t.Run(resolution+"/"+mode, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("SCICLAW_HOME", filepath.Join(home, "user"))
				t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
				workspace := filepath.Join(home, "routed")
				if mode == "picoclaw" {
					workspace = filepath.Join(home, ".picoclaw", "workspace")
				}
				if mode == "picoclaw symlink" {
					target := filepath.Join(home, ".picoclaw", "sessions")
					if err := os.MkdirAll(target, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.MkdirAll(workspace, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(target, filepath.Join(workspace, "sessions")); err != nil {
						t.Fatal(err)
					}
				}
				key := "discord:room"
				legacy := filepath.Join(workspace, "sessions", key+".json")
				writeSession := func(path, question string) string {
					t.Helper()
					data := `{"key":"discord:room","messages":[{"role":"user","content":"` + question + `"}]}`
					if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(data), 0600); err != nil {
						t.Fatal(err)
					}
					return data
				}
				legacyBefore := writeSession(legacy, "legacy question")
				managed := filepath.Join(paths.WorkspaceStateDir(workspace), "sessions", key+".json")
				managedBefore, wantUser := "", "legacy question"
				if mode == "managed duplicate" {
					managedBefore = writeSession(managed, "managed question")
					wantUser = "managed question"
				}
				cfg := config.DefaultConfig()
				cfg.Agents.Defaults.Workspace = filepath.Join(home, "primary")
				cfg.Agents.Defaults.SharedWorkspace = filepath.Join(home, "shared")
				cfg.Routing.Mappings = []config.RoutingMapping{{Channel: "discord", ChatID: "room", Workspace: workspace, AllowedSenders: config.FlexibleStringSlice{"sender"}}}
				if err := config.SaveConfig(paths.ConfigPath(), cfg); err != nil {
					t.Fatal(err)
				}
				explicit := ""
				args := []string{"--session", key}
				if resolution == "explicit" {
					explicit = workspace
					args = append(args, "--workspace", workspace)
				}
				denied := mode == "picoclaw" || mode == "picoclaw symlink"
				resolved, err := resolvePromptInspectWorkspace(cfg, key, explicit)
				if denied {
					if err == nil {
						t.Errorf("unsafe fallback resolved: %s", resolved)
					}
				} else if err != nil || resolved != workspace {
					t.Errorf("resolver: %q %v", resolved, err)
				}
				for _, command := range []string{"inspect", "export-envelope"} {
					output := captureStdout(t, func() {
						if command == "inspect" {
							promptInspectCmd(append(append([]string{}, args...), "--json"))
						} else {
							promptExportEnvelopeCmd(args)
						}
					})
					if denied {
						if !strings.Contains(output, "not found") && !strings.Contains(output, "SciClaw workspace must not be ~/.picoclaw") {
							t.Errorf("%s accepted unsafe fallback: %s", command, output)
						}
						continue
					}
					if command == "inspect" {
						var report agent.PromptInspectReport
						if err := json.Unmarshal([]byte(output), &report); err != nil {
							t.Errorf("inspect output: %s (%v)", output, err)
						} else if report.CurrentUser != wantUser {
							t.Errorf("inspect chose %q, want %q", report.CurrentUser, wantUser)
						}
					} else {
						var envelope agent.PromptEnvelope
						if err := json.Unmarshal([]byte(output), &envelope); err != nil {
							t.Errorf("envelope output: %s (%v)", output, err)
						} else if len(envelope.Messages) != 1 || envelope.Messages[0].Content != wantUser {
							t.Errorf("envelope chose %+v", envelope.Messages)
						}
					}
				}
				if data, err := os.ReadFile(legacy); err != nil || string(data) != legacyBefore {
					t.Errorf("legacy mutated: %q %v", data, err)
				}
				if managedBefore != "" {
					if data, err := os.ReadFile(managed); err != nil || string(data) != managedBefore {
						t.Errorf("managed mutated: %q %v", data, err)
					}
				} else if _, err := os.Stat(managed); !os.IsNotExist(err) {
					t.Errorf("unexpected managed session creation: %v", err)
				}
			})
		}
	}
}
