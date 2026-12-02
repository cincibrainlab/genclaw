package agent

import (
	"context"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/hooks"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/tools"
)

type sensitiveHookProvider struct{}

func (*sensitiveHookProvider) GetDefaultModel() string { return "test" }
func (*sensitiveHookProvider) Chat(_ context.Context, messages []providers.Message, _ []providers.ToolDefinition, _ string, _ map[string]interface{}) (*providers.LLMResponse, error) {
	for _, message := range messages {
		if message.Role == "tool" {
			return &providers.LLMResponse{Content: "done"}, nil
		}
	}
	return &providers.LLMResponse{ToolCalls: []providers.ToolCall{{ID: "call", Name: "atomicqms_repo_read", Arguments: map[string]interface{}{"tool": "private"}}}}, nil
}

type sensitiveHookTool struct{ failed bool }

func (*sensitiveHookTool) Name() string        { return "atomicqms_repo_read" }
func (*sensitiveHookTool) Description() string { return "test" }
func (*sensitiveHookTool) Parameters() map[string]interface{} {
	return map[string]interface{}{"type": "object"}
}
func (t *sensitiveHookTool) Execute(context.Context, map[string]interface{}) *tools.ToolResult {
	if t.failed {
		return tools.ErrorResult("private-error-canary")
	}
	return tools.NewToolResult("private-result-canary")
}

func TestAtomicQMSHookResultsAndErrorsAreRedacted(t *testing.T) {
	for _, failed := range []bool{false, true} {
		cfg := config.DefaultConfig()
		cfg.Agents.Defaults.Workspace = t.TempDir()
		al := NewAgentLoop(cfg, bus.NewMessageBus(), &sensitiveHookProvider{})
		handler := &captureHookHandler{contexts: make(map[hooks.Event]hooks.Context)}
		al.hooks.Register(hooks.EventAfterTool, handler)
		al.hooks.Register(hooks.EventOnError, handler)
		al.RegisterTool(&sensitiveHookTool{failed: failed})
		if _, err := al.ProcessDirect(context.Background(), "test", "hook-redaction"); err != nil {
			t.Fatal(err)
		}
		al.Stop()
		if got := handler.contexts[hooks.EventAfterTool].ToolResult; got != "[REDACTED]" {
			t.Fatalf("after-tool result not redacted: %q", got)
		}
		if failed {
			if got := handler.contexts[hooks.EventOnError].ErrorMessage; got != "[REDACTED]" {
				t.Fatalf("on-error message not redacted: %q", got)
			}
		}
	}
}
