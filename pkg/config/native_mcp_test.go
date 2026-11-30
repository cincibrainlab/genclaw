package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeMCPConfigExplicitOptInAndEnvironment(t *testing.T) {
	if DefaultConfig().Tools.NativeMCP.Enabled {
		t.Fatal("native prototype enabled by default")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PICOCLAW_TOOLS_NATIVE_MCP_ENABLED", "true")
	t.Setenv("PICOCLAW_TOOLS_NATIVE_MCP_ENDPOINT", "http://127.0.0.1:13102/mcp")
	t.Setenv("PICOCLAW_TOOLS_NATIVE_MCP_CONNECTOR_SOCKET", "/private/socket")
	t.Setenv("PICOCLAW_TOOLS_NATIVE_MCP_CONTROL_KEY_FILE", "/private/control")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	n := cfg.Tools.NativeMCP
	if !n.Enabled || n.Endpoint != "http://127.0.0.1:13102/mcp" || n.ConnectorSocket != "/private/socket" || n.ControlKeyFile != "/private/control" {
		t.Fatal("native prototype environment configuration not loaded")
	}
}
