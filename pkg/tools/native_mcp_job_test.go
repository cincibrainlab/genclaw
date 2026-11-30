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

func TestNativeMCPJobUsesPerRequestConnectorCredentials(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "genclaw-job-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "connector.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	capability := base64.RawURLEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	var credentials atomic.Int32
	connector := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/access-token" || r.Header.Get("Authorization") != "Bearer "+capability {
			t.Error("incorrect connector contract")
		}
		credentials.Add(1)
		fmt.Fprintf(w, `{"access_token":"mock-token","expires_at":%d}`, time.Now().Add(time.Hour).Unix())
	})}
	go connector.Serve(listener)
	defer connector.Close()

	var requests atomic.Int32
	var echo atomic.Bool
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mock-token" {
			t.Error("per-user token missing from MCP request")
		}
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		var req struct {
			ID int `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if echo.Load() {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"\u006dock-token"}]}}`, req.ID)
			return
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{}}`, req.ID)
	}))
	defer mcp.Close()
	ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	client, err := nativeMCPForJob(ctx, mcp.URL, socket, capability)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.request(ctx, "tools/list", nil, false); err != nil {
		t.Fatal(err)
	}
	echo.Store(true)
	if result, err := client.request(ctx, "tools/list", nil, false); err == nil || len(result) != 0 {
		t.Fatal("MCP response exposed an escaped access token")
	}
	echo.Store(false)
	if _, err := client.request(ctx, "tools/list", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := client.request(context.Background(), "tools/list", nil, false); err == nil {
		t.Fatal("missing job identity accepted")
	}
	if _, err := client.request(WithSenderIdentity(ctx, "discord", "other"), "tools/list", nil, false); err == nil {
		t.Fatal("different job identity accepted")
	}
	if credentials.Load() != 3 || requests.Load() != 3 {
		t.Fatalf("credential requests=%d MCP requests=%d", credentials.Load(), requests.Load())
	}
	if _, err := nativeMCPForJob(ctx, "http://example.com/mcp", socket, capability); err == nil {
		t.Fatal("insecure non-loopback endpoint accepted")
	}
}
