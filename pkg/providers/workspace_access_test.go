package providers

import "testing"

func TestCodexWorkspaceReadHasNoHostedTools(t *testing.T) {
	tools := []ToolDefinition{{Type: "function", Function: ToolFunctionDefinition{Name: "read_workspace_file"}}}
	params := buildCodexParams(nil, tools, "gpt-5", map[string]any{OptionDisableHostedTools: true})
	if len(params.Tools) != 1 || params.Tools[0].OfFunction == nil || params.Tools[0].OfFunction.Name != "read_workspace_file" {
		t.Fatalf("workspace read got unexpected provider tools: %+v", params.Tools)
	}
}

func TestCodexResponseOnlyCallHasNoHostedTools(t *testing.T) {
	params := buildCodexParams(nil, nil, "gpt-5", nil)
	if len(params.Tools) != 0 {
		t.Fatal("response-only call exposed hosted tools", params.Tools)
	}
}
