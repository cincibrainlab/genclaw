package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
)

func TestPrivateProcessingProfileAndContext(test *testing.T) {
	public := test.TempDir()
	for _, directory := range []string{"skills/public", ".picoclaw/workspace/skills/public", "sciclaw/skills/public"} {
		path := filepath.Join(public, directory)
		if err := os.MkdirAll(path, 0700); err != nil {
			test.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte("PUBLIC_HISTORY_SENTINEL"), 0600); err != nil {
			test.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(public, "AGENTS.md"), []byte("PUBLIC_HISTORY_SENTINEL"), 0600); err != nil {
		test.Fatal(err)
	}
	test.Setenv("HOME", public)
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = test.TempDir()
	cfg.Agents.Defaults.SharedWorkspace = public
	privateBus := bus.NewMessageBus()
	defer privateBus.Close()
	loop := NewAgentLoopWithOptions(cfg, privateBus, &mockProvider{}, LoopOptions{ToolProfile: ToolProfilePrivateProcessing})
	defer loop.Stop()
	if loop.tools.Count() != 2 {
		test.Fatal("private processing tool surface expanded")
	}
	for _, name := range []string{"read_file", "word_count"} {
		if _, exists := loop.tools.Get(name); !exists {
			test.Fatal("existing private tool missing")
		}
	}
	if strings.Contains(loop.contextBuilder.BuildSystemPrompt(), "PUBLIC_HISTORY_SENTINEL") || len(loop.contextBuilder.skillsLoader.ListSkills()) != 0 {
		test.Fatal("private context inherited public skills or bootstrap")
	}
	if context, _ := loop.maybeBuildLocalPrefetchContext(test.Context(), "search pubmed for synthetic", "cli", "private"); context != "" {
		test.Fatal("private loop executed external prefetch")
	}
}

func TestPrivateCompletionGuardPreservesGenericReasoning(test *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = test.TempDir()
	messageBus := bus.NewMessageBus()
	defer messageBus.Close()
	provider := &diagnosticMockProvider{response: "generic reasoning fallback", diagnostics: &providers.ResponseDiagnostics{ContentSource: "thinking"}}
	loop := NewAgentLoopWithOptions(cfg, messageBus, provider, LoopOptions{ToolProfile: ToolProfileSideLane})
	defer loop.Stop()
	response, err := loop.RunJob(test.Context(), bus.InboundMessage{Channel: "cli", ChatID: "synthetic", SessionKey: "synthetic", Content: "describe this synthetic example"}, nil)
	if err != nil || response != provider.response {
		test.Fatal("private completion guard changed generic fallback")
	}
}
