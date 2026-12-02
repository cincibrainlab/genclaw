//go:build unix

package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// This exercises the real local connector process with synthetic OAuth and MCP.
func TestDirectConnectorProcessReadOnly(t *testing.T) {
	binary := os.Getenv("GENCLAW_TEST_CONNECTOR_BINARY")
	if binary == "" {
		t.Skip("set GENCLAW_TEST_CONNECTOR_BINARY to run isolated connector integration")
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/flux-token":
			json.NewEncoder(w).Encode(map[string]any{"access_token": "fake-flux"})
		case "/flux-user":
			json.NewEncoder(w).Encode(map[string]any{"sub": "user"})
		case "/atomic-token":
			json.NewEncoder(w).Encode(map[string]any{"access_token": "fake-atomic", "expires_in": 3600})
		case "/atomic-user":
			json.NewEncoder(w).Encode(map[string]any{"id": 42})
		case "/introspect":
			json.NewEncoder(w).Encode(map[string]any{"active": true, "scope": "read:user", "sub": "42"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fake-atomic" {
			t.Error("incorrect user credential")
		}
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid MCP request")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26"}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"get_repository_tree"}]}}`, req.ID)
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"README.md\"}]}}\n\n", req.ID)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			t.Error("unexpected MCP method")
		}
	}))
	defer mcp.Close()
	dir, err := os.MkdirTemp("/tmp", "direct-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	control := base64.RawURLEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	controlFile := filepath.Join(dir, "control")
	if err := os.WriteFile(controlFile, []byte(control), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(controlFile+".mcp-endpoint", []byte(mcp.URL), 0600); err != nil {
		t.Fatal(err)
	}
	port, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + port.Addr().String()
	port.Close()
	socket := filepath.Join(dir, "s")
	cmd := exec.Command(binary)
	cmd.Env = []string{
		"CONNECTOR_URL=" + base, "CONNECTOR_STORE_PATH=" + filepath.Join(dir, "store"),
		"CONNECTOR_STORE_KEY=" + strings.Repeat("01", 32),
		"FLUXER_AUTHORIZE_URL=" + provider.URL + "/flux-auth", "FLUXER_TOKEN_URL=" + provider.URL + "/flux-token",
		"FLUXER_USERINFO_URL=" + provider.URL + "/flux-user", "FLUXER_CLIENT_ID=flux", "FLUXER_CLIENT_SECRET=secret",
		"ATOMIC_AUTHORIZE_URL=" + provider.URL + "/atomic-auth", "ATOMIC_TOKEN_URL=" + provider.URL + "/atomic-token",
		"ATOMIC_USER_URL=" + provider.URL + "/atomic-user", "ATOMIC_CLIENT_ID=atomic", "ATOMIC_SCOPES=read:user",
		"ATOMIC_INTROSPECTION_URL=" + provider.URL + "/introspect", "ATOMIC_INTROSPECTION_SECRET=secret",
		"CONNECTOR_JOB_SOCKET=" + socket, "CONNECTOR_CONTROL_KEY=" + control, "CONNECTOR_JOB_BINDINGS=",
		"LOCAL_FLUXER_USER_ID=", "LOCAL_ATOMIC_USER_ID="}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	client := &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var start *http.Response
	for i := 0; i < 100; i++ {
		start, err = client.Get(base + "/connect")
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal("isolated connector did not start")
	}
	start.Body.Close()
	if start.StatusCode != http.StatusFound || len(start.Cookies()) != 1 {
		t.Fatal("connect failed")
	}
	cookie := start.Cookies()[0]
	first, _ := url.Parse(start.Header.Get("Location"))
	callback := func(path, state string) *http.Response {
		r, _ := http.NewRequestWithContext(context.Background(), "GET", base+path+"?code=fake&state="+url.QueryEscape(state), nil)
		r.AddCookie(cookie)
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	flux := callback("/callback/fluxer", first.Query().Get("state"))
	if flux.StatusCode != http.StatusFound {
		t.Fatal("Fluxer callback failed")
	}
	second, _ := url.Parse(flux.Header.Get("Location"))
	if callback("/callback/atomic", second.Query().Get("state")).StatusCode != http.StatusOK {
		t.Fatal("Atomic callback failed")
	}
	ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	nativeTools, err := NewNativePrototypeTools(mcp.URL, socket, controlFile, true)
	if err != nil {
		t.Fatal(err)
	}
	var tool Tool
	for _, candidate := range nativeTools {
		if candidate.Name() == "atomicqms_get_repository_tree" {
			tool = candidate
		}
	}
	if tool == nil {
		t.Fatal("tree adapter missing")
	}
	result := tool.Execute(ctx, map[string]interface{}{"owner": "test", "repo": "test", "tree_sha": "main"})
	if result.IsError || !strings.Contains(result.ForLLM, "README.md") {
		t.Fatal("read-only end-to-end call failed")
	}
}
