package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestIntegrationPubMedUIKeyReachesRuntimeSubprocess(t *testing.T) {
	for _, name := range []string{"GOCACHE", "GOMODCACHE"} {
		value, err := exec.Command("go", "env", name).Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, strings.TrimSpace(string(value)))
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "PICOCLAW_") {
			t.Setenv(name, "")
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PICOCLAW_TOOLS_PUBMED_API_KEY", "")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "test", "./cmd/picoclaw/tui", "-run", "^TestRuntimeIntegrationUIFixture$", "-count=1")
	command.Dir = filepath.Join("..", "..")
	command.Env = append(os.Environ(), "SCICLAW_TEST_UI_FIXTURE=pubmed")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("TUI key/save fixture: %v\n%s", err, output)
	}
	path := filepath.Join(home, ".picoclaw", "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tools.PubMed.APIKey != "INTEGRATION_DUMMY_KEY" {
		t.Fatalf("runtime config key = %q", cfg.Tools.PubMed.APIKey)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]interface{}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved["synthetic_marker"] != "preserved" || saved["tools"].(map[string]interface{})["pubmed"].(map[string]interface{})["max_results"] != float64(7) {
		t.Fatal("save discarded unrelated settings")
	}
	if saved["integrations"].(map[string]interface{})["pubmed"].(map[string]interface{})["api_key"] != "INTEGRATION_DUMMY_KEY" {
		t.Fatal("legacy key was not synchronized")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pubmed-cli"), []byte("#!/bin/sh\n[ \"$NCBI_API_KEY\" = INTEGRATION_DUMMY_KEY ] || exit 47\nprintf 'saved-key-received'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("NCBI_API_KEY", "WRONG_INHERITED_DUMMY")
	workspace := t.TempDir()
	messageBus := bus.NewMessageBus()
	defer messageBus.Close()
	registry := createToolRegistry(workspace, true, cfg, messageBus, ToolProfileDefault)
	for _, test := range []struct {
		name string
		args map[string]interface{}
	}{
		{"pubmed_search", map[string]interface{}{"query": "synthetic"}},
		{"pubmed_fetch", map[string]interface{}{"pmids": []interface{}{"123"}}},
	} {
		result := registry.Execute(ctx, test.name, test.args)
		if result.IsError || result.ForLLM != "saved-key-received" {
			t.Fatalf("%s subprocess: %#v", test.name, result)
		}
	}
}
