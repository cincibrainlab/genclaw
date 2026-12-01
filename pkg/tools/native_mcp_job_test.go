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
	var eventStream atomic.Bool
	var openStream atomic.Bool
	var duplicate atomic.Bool
	var bom atomic.Bool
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
		if duplicate.Load() {
			if eventStream.Load() {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{\"text\":\"\\u006dock-token\",\"text\":\"safe\"}}\n\n", req.ID)
			} else {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"text":"\u006dock-token","text":"safe"}}`, req.ID)
			}
			return
		}
		if openStream.Load() {
			w.Header().Set("Content-Type", "text/event-stream")
			if bom.Load() {
				fmt.Fprint(w, "\xef\xbb\xbf")
			}
			if echo.Load() {
				fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{\"text\":\"\\u006dock-token\"}}\n\n", req.ID)
			} else {
				fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{\"ok\":true}}\n\n", req.ID)
			}
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		if echo.Load() {
			if eventStream.Load() {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{\"text\":\"\\u006dock-token\"}}\n\n", req.ID)
				return
			}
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
	eventStream.Store(true)
	if result, err := client.request(ctx, "tools/list", nil, false); err == nil || len(result) != 0 {
		t.Fatal("SSE response exposed an escaped access token")
	}
	eventStream.Store(false)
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
	if credentials.Load() != 4 || requests.Load() != 4 {
		t.Fatalf("credential requests=%d MCP requests=%d", credentials.Load(), requests.Load())
	}
	openStream.Store(true)
	deadline, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if result, err := client.request(deadline, "tools/call", nil, false); err != nil || !strings.Contains(string(result), `"ok":true`) {
		t.Fatalf("open SSE did not return completed response: %v", err)
	}
	echo.Store(true)
	if result, err := client.request(deadline, "tools/call", nil, false); err == nil || len(result) != 0 {
		t.Fatal("open SSE exposed an escaped access token")
	}
	openStream.Store(false)
	echo.Store(false)
	duplicate.Store(true)
	for _, sse := range []bool{false, true} {
		eventStream.Store(sse)
		if result, err := client.request(ctx, "tools/call", nil, false); err == nil || len(result) != 0 {
			t.Errorf("duplicate-key token exposed; SSE=%v", sse)
		}
	}
	duplicate.Store(false)
	openStream.Store(true)
	bom.Store(true)
	bomCtx, bomCancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer bomCancel()
	if result, err := client.request(bomCtx, "tools/call", nil, false); err != nil || !strings.Contains(string(result), `"ok":true`) {
		t.Errorf("BOM open SSE failed: %v", err)
	}
	if _, err := nativeMCPForJob(ctx, "http://example.com/mcp", socket, capability); err == nil {
		t.Fatal("insecure non-loopback endpoint accepted")
	}
}

func TestNativeMCPSessionStopsOnCredentialRotation(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(fmt.Sprintf("sse-%t", sse), func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "native-rotation-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			socket := filepath.Join(dir, "s")
			listener, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			if err := os.Chmod(socket, 0600); err != nil {
				t.Fatal(err)
			}
			control := base64.RawURLEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
			var rotated atomic.Bool
			connector := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				token := "old-token"
				if rotated.Load() {
					token = "new-token"
				}
				fmt.Fprintf(w, `{"access_token":%q,"expires_at":%d}`, token, time.Now().Add(time.Hour).Unix())
			})}
			go connector.Serve(listener)
			defer connector.Close()
			var requests atomic.Int32
			mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				var req struct {
					ID int `json:"id"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				result := `{"ok":true}`
				if r.Header.Get("Authorization") == "Bearer new-token" {
					result = `{"text":"\u006fld-token"}`
				}
				if sse {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":%s}\n\n", req.ID, result)
				} else {
					fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, result)
				}
			}))
			defer mcp.Close()
			ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
			client, err := nativeMCPForJob(ctx, mcp.URL, socket, control)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.request(ctx, "tools/list", nil, false); err != nil {
				t.Fatal("initial request failed")
			}
			rotated.Store(true)
			if result, err := client.request(ctx, "tools/call", nil, false); err == nil || len(result) != 0 {
				t.Error("rotated credential allowed old token in output")
			}
			rotated.Store(false)
			if result, err := client.request(ctx, "tools/list", nil, false); err == nil || len(result) != 0 {
				t.Error("invalidated session was reactivated by old credential")
			}
			if requests.Load() != 1 {
				t.Error("request reached MCP after credential rotation")
			}
		})
	}
}
