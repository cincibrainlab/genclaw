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
	connector := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/jobs":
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
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mock-token" {
			t.Error("missing user token")
		}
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
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"example"}]}}`, req.ID)
		case "tools/call":
			calls.Add(1)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"ok"}]}}`, req.ID)
		default:
			t.Error("unexpected MCP request")
		}
	}))
	defer mcp.Close()
	tool := newNativePrototypeTool(mcp.URL, socket, keyPath)
	ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	if result := tool.Execute(context.Background(), map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("missing identity allowed")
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
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{"text": "hello"}}); result.IsError {
		t.Fatalf("call failed: %s", result.ForLLM)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
	if err := os.Chmod(keyPath, 0644); err != nil {
		t.Fatal(err)
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("non-private control key accepted")
	}
	if calls.Load() != 1 {
		t.Fatal("insecure control key reached MCP")
	}
}
