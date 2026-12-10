package agent

import (
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/providers"
)

func TestBackportPreservesMixedGiteaPlaceholders(test *testing.T) {
	messages := []providers.Message{
		{Role: "assistant", ToolCalls: []providers.ToolCall{{ID: "mixed", Name: "gitea_mcp", Function: &providers.FunctionCall{Name: "exec", Arguments: "PRIVATE_ARGUMENT"}}, {ID: "shell", Name: "exec"}}},
		{Role: "tool", ToolCallID: "shell", ToolName: "gitea_mcp", Content: "PRIVATE_RESULT"},
	}
	formatted := formatMessagesForLog(messages)
	if !strings.Contains(formatted, "Arguments: [REDACTED]") || !strings.Contains(formatted, "Content: [REDACTED]") {
		test.Fatal("Gitea placeholders were not preserved")
	}
	if strings.Contains(formatted, "PRIVATE_ARGUMENT") || strings.Contains(formatted, "PRIVATE_RESULT") {
		test.Fatal("private tool content leaked")
	}
}
