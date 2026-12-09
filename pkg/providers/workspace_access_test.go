package providers

import "testing"

func TestCodexResponseOnlyCallHasNoHostedTools(t *testing.T) {
	params := buildCodexParams(nil, nil, "gpt-5", nil)
	if len(params.Tools) != 0 {
		t.Fatal("response-only call exposed hosted tools", params.Tools)
	}
}
