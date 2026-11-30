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
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestNativePrototypeToolDiscoversAndCallsWithoutIdentityArguments(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "genclaw-tool-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	control := base64.RawURLEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	capability := base64.RawURLEncoding.EncodeToString([]byte("abcdefghijabcdefghijabcdefghijab"))
	keyPath := filepath.Join(dir, "control")
	if err := os.WriteFile(keyPath, []byte(control), 0600); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "s")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	var admissions atomic.Int32
	connector := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/jobs":
			admissions.Add(1)
			if r.Header.Get("Authorization") != "Bearer "+control {
				t.Error("wrong control key")
			}
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]string{"capability": capability})
		case "/v1/access-token":
			if r.Header.Get("Authorization") != "Bearer "+capability {
				t.Error("wrong capability")
			}
			fmt.Fprintf(w, `{"access_token":"mock-token","expires_at":%d}`, time.Now().Add(time.Hour).Unix())
		case "/v1/jobs/cancel":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected connector request")
		}
	})}
	go connector.Serve(l)
	defer connector.Close()
	var calls atomic.Int32
	var authenticated atomic.Int32
	var oversized atomic.Bool
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer mock-token" {
			t.Error("missing user token")
		}
		authenticated.Add(1)
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26"}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			if oversized.Load() {
				json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": map[string]interface{}{"tools": []interface{}{map[string]interface{}{"name": strings.Repeat("x", 5000)}}}})
				return
			}
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"example"}]}}`, req.ID)
		case "tools/call":
			calls.Add(1)
			if oversized.Load() {
				json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": map[string]interface{}{"content": []interface{}{map[string]interface{}{"type": "text", "text": strings.Repeat("x", 5000)}}}})
				return
			}
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"ok"}]}}`, req.ID)
		default:
			t.Error("unexpected MCP request")
		}
	}))
	defer mcp.Close()
	tool := newNativePrototypeTool(mcp.URL, socket, keyPath)
	ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	if result := tool.Execute(context.Background(), map[string]interface{}{}); !result.IsError {
		t.Fatal("missing identity allowed")
	}
	if admissions.Load() != 0 || authenticated.Load() != 0 {
		t.Fatal("missing identity reached connector or authenticated MCP")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "unknown", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("undiscovered tool allowed")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "example", "sender": "other", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("model-selected sender allowed")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "project_read", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("unguarded project pagination allowed")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{"text": "secret"}}); !result.IsError || strings.Contains(result.ForLLM, "secret") || calls.Load() != 0 {
		t.Fatal("unverified advertised operation reached MCP or exposed arguments")
	}
	for _, name := range []string{"issue_write", "get_me", "future_read"} {
		result := tool.Execute(ctx, map[string]interface{}{"tool": name, "arguments": map[string]interface{}{}})
		if !result.IsError || calls.Load() != 0 {
			t.Errorf("operation %q was not blocked", name)
		}
	}
	if result := tool.Execute(ctx, map[string]interface{}{}); result.IsError || !strings.Contains(result.ForLLM, "example") {
		t.Fatalf("discovery failed: %s", result.ForLLM)
	}
	if calls.Load() != 0 {
		t.Fatalf("calls = %d", calls.Load())
	}
	oversized.Store(true)
	if result := tool.Execute(ctx, map[string]interface{}{}); !result.IsError || strings.Contains(result.ForLLM, strings.Repeat("x", 50)) {
		t.Fatal("oversized result was not rejected without partial data")
	}
	oversized.Store(false)
	if err := os.Chmod(keyPath, 0644); err != nil {
		t.Fatal(err)
	}
	beforeAdmissions, beforeAuthenticated := admissions.Load(), authenticated.Load()
	if result := tool.Execute(ctx, map[string]interface{}{}); !result.IsError {
		t.Fatal("non-private control key accepted")
	}
	if admissions.Load() != beforeAdmissions || authenticated.Load() != beforeAuthenticated {
		t.Fatal("insecure control key reached connector or authenticated MCP")
	}
	if err := os.Chmod(keyPath, 0600); err != nil {
		t.Fatal(err)
	}
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer open.Close()
	before := admissions.Load()
	if result := newNativePrototypeTool(open.URL, socket, keyPath).Execute(ctx, map[string]interface{}{}); !result.IsError {
		t.Fatal("server accepting anonymous MCP requests was allowed")
	}
	if admissions.Load() != before {
		t.Fatal("connector was called for an anonymously accessible MCP endpoint")
	}
}
