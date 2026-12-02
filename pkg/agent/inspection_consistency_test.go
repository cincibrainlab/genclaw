package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/session"
)

func inspectionTestConfig(t *testing.T) (*config.Config, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SCICLAW_HOME", filepath.Join(home, "user"))
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = filepath.Join(home, "workspace")
	cfg.Agents.Defaults.SharedWorkspace = filepath.Join(home, "shared")
	return cfg, home
}

func writeInspectionFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeInspectionSession(t *testing.T, path, content string) string {
	t.Helper()
	data, err := json.Marshal(session.Session{Key: "chat", Messages: []providers.Message{{Role: "user", Content: content}}})
	if err != nil {
		t.Fatal(err)
	}
	writeInspectionFixture(t, path, string(data))
	return string(data)
}

func TestBootstrapInspectionMatchesLivePrecedence(t *testing.T) {
	for _, mode := range []string{"workspace", "empty workspace", "profile", "shared", "whitespace shared", "empty shared default", "blank shared default", "unreadable workspace"} {
		t.Run(mode, func(t *testing.T) {
			cfg, _ := inspectionTestConfig(t)
			workspace, shared := cfg.WorkspacePath(), cfg.SharedWorkspacePath()
			if mode == "empty shared default" || mode == "blank shared default" {
				shared = paths.DefaultWorkspace()
				cfg.Agents.Defaults.SharedWorkspace = ""
				if mode == "blank shared default" {
					cfg.Agents.Defaults.SharedWorkspace = " \t "
				}
			}
			writeInspectionSession(t, filepath.Join(paths.WorkspaceStateDir(workspace), "sessions", "chat.json"), "question")
			writeInspectionFixture(t, filepath.Join(shared, "TOOLS.md"), "shared instructions")
			wantSource, wantContent := shared, "shared instructions"
			if mode == "whitespace shared" {
				cfg.Agents.Defaults.SharedWorkspace = "  " + shared + "  "
			}
			if mode != "shared" && mode != "whitespace shared" && mode != "empty shared default" && mode != "blank shared default" {
				writeInspectionFixture(t, filepath.Join(paths.ProfileDir(), "TOOLS.md"), "profile instructions")
				wantSource, wantContent = paths.ProfileDir(), "profile instructions"
			}
			if mode == "workspace" || mode == "empty workspace" {
				wantSource, wantContent = workspace, "workspace instructions"
				if mode == "empty workspace" {
					wantContent = ""
				}
				writeInspectionFixture(t, filepath.Join(workspace, "TOOLS.md"), wantContent)
			}
			if mode == "unreadable workspace" {
				if err := os.MkdirAll(filepath.Join(workspace, "TOOLS.md"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			want := "## TOOLS.md\n\n" + wantContent + "\n\n"
			live := NewContextBuilder(workspace, cfg.Agents.Defaults.SharedWorkspace).LoadBootstrapFiles()
			if live != want {
				t.Fatalf("live selection changed: %q, want %q", live, want)
			}
			files, content, total := inspectBootstrapFiles(workspace, cfg.Agents.Defaults.SharedWorkspace)
			if content != want || total != len(want) {
				t.Errorf("inspection content %q (%d), want %q (%d)", content, total, want, len(want))
			}
			if len(files) != 1 || files[0].Path != filepath.Join(wantSource, "TOOLS.md") || files[0].SourceWorkspace != wantSource || files[0].Chars != len(want) {
				t.Errorf("wrong metadata: %+v", files)
			}
			report, err := InspectPrompt(cfg, PromptInspectOptions{Workspace: workspace, SessionKey: "chat"})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.SystemPrompt.Bootstrap) != 1 || report.SystemPrompt.Bootstrap[0].Path != filepath.Join(wantSource, "TOOLS.md") {
				t.Errorf("wrong report metadata: %+v", report.SystemPrompt.Bootstrap)
			}
			envelope, err := BuildPromptEnvelope(cfg, PromptInspectOptions{Workspace: workspace, SessionKey: "chat"})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(envelope.SystemPrompt, want) {
				t.Errorf("envelope omitted live content %q", want)
			}
			for _, rejected := range []string{"workspace instructions", "profile instructions", "shared instructions"} {
				if rejected != wantContent && strings.Contains(envelope.SystemPrompt, rejected) {
					t.Errorf("envelope included shadowed content %q", rejected)
				}
			}
		})
	}
}

func TestInspectionSessionFallbackConsistency(t *testing.T) {
	for _, mode := range []string{"legacy only", "managed duplicate", "invalid workspace", "picoclaw symlink", "load error", "legacy runtime"} {
		t.Run(mode, func(t *testing.T) {
			cfg, home := inspectionTestConfig(t)
			workspace := cfg.WorkspacePath()
			if mode == "invalid workspace" {
				workspace = filepath.Join(paths.StateHome(), "unsafe")
			}
			if mode == "legacy runtime" {
				paths.SetLegacyRuntime(true)
				t.Cleanup(func() { paths.SetLegacyRuntime(false) })
				workspace = filepath.Join(home, ".picoclaw", "workspace")
			}
			cfg.Agents.Defaults.Workspace = workspace
			legacy := filepath.Join(workspace, "sessions", "chat.json")
			if mode == "picoclaw symlink" {
				target := filepath.Join(home, ".picoclaw", "sessions")
				if err := os.MkdirAll(target, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(workspace, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Dir(legacy)); err != nil {
					t.Fatal(err)
				}
			}
			before := writeInspectionSession(t, legacy, "legacy question")
			managed := filepath.Join(paths.WorkspaceStateDir(workspace), "sessions", "chat.json")
			wantPath, wantUser := legacy, "legacy question"
			managedBefore := ""
			if mode == "managed duplicate" {
				managedBefore = writeInspectionSession(t, managed, "managed question")
				wantPath, wantUser = managed, "managed question"
			}
			if mode == "load error" {
				before = "{invalid JSON"
				writeInspectionFixture(t, legacy, before)
			}
			opts := PromptInspectOptions{Workspace: workspace, SessionKey: "chat"}
			report, reportErr := InspectPrompt(cfg, opts)
			envelope, envelopeErr := BuildPromptEnvelope(cfg, opts)
			denied := mode == "invalid workspace" || mode == "picoclaw symlink"
			if denied || mode == "load error" {
				for _, err := range []error{reportErr, envelopeErr} {
					if err == nil {
						t.Error("unsafe or corrupt fallback unexpectedly loaded")
						continue
					}
					if denied && !strings.Contains(err.Error(), "not found") {
						t.Errorf("denied fallback error: %v", err)
					}
					if mode == "load error" && !strings.Contains(err.Error(), "could not be loaded from disk") {
						t.Errorf("load error not reported: %v", err)
					}
				}
			} else {
				if reportErr != nil {
					t.Errorf("InspectPrompt: %v", reportErr)
				} else if report.CurrentUser != wantUser || report.SessionPath != wantPath {
					t.Errorf("wrong inspected session: %q %q", report.CurrentUser, report.SessionPath)
				}
				if envelopeErr != nil {
					t.Errorf("BuildPromptEnvelope: %v", envelopeErr)
				} else if len(envelope.Messages) != 1 || envelope.Messages[0].Content != wantUser {
					t.Errorf("wrong envelope session: %+v", envelope.Messages)
				}
			}
			if data, err := os.ReadFile(legacy); err != nil || string(data) != before {
				t.Errorf("legacy history mutated: %q %v", data, err)
			}
			if managedBefore != "" {
				if data, err := os.ReadFile(managed); err != nil || string(data) != managedBefore {
					t.Errorf("managed history mutated: %q %v", data, err)
				}
			}
			if denied {
				if _, err := os.Stat(paths.WorkspaceStateDir(workspace)); !os.IsNotExist(err) {
					t.Errorf("denied lookup created state: %v", err)
				}
			}
		})
	}
}
