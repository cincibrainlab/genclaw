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

func TestNativeTreeMissingRefExplainsRequiredArgument(t *testing.T) {
	tool := newNativeLocalPrototypeTool("http://127.0.0.1:13102/mcp", "/unused", "/unused")
	for _, ref := range []interface{}{nil, "", "  ", 42} {
		args := map[string]interface{}{"owner": "get_me", "repo": "demo"}
		if ref != nil {
			args["tree_sha"] = ref
		}
		result := tool.Execute(context.Background(), map[string]interface{}{"tool": "get_repository_tree", "arguments": args})
		if !result.IsError || !strings.Contains(result.ForLLM, "tree_sha") || !strings.Contains(result.ForLLM, "branch") {
			t.Fatalf("missing helpful tree reference error: %q", result.ForLLM)
		}
	}
}

func TestNativeMCPStaticCallWithoutDiscovery(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "genclaw-tool-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	control := base64.RawURLEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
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
	var revoked atomic.Bool
	var allowSecondUser atomic.Bool
	connector := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/access-token":
			admissions.Add(1)
			var body struct {
				FluxUser   string `json:"flux_user"`
				PersonalDM bool   `json:"personal_dm"`
			}
			if r.Header.Get("Authorization") != "Bearer "+control || json.NewDecoder(r.Body).Decode(&body) != nil || (body.FluxUser != "user" && !(allowSecondUser.Load() && body.FluxUser == "second")) || !body.PersonalDM {
				t.Error("wrong authenticated sender")
			}
			if body.FluxUser == "user" && revoked.Load() {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			token := "mock-token"
			if body.FluxUser == "second" {
				token = "second-token"
			}
			fmt.Fprintf(w, `{"access_token":%q,"expires_at":%d}`, token, time.Now().Add(time.Hour).Unix())
		default:
			t.Error("unexpected connector request")
		}
	})}
	go connector.Serve(l)
	defer connector.Close()
	var requests atomic.Int32
	var calls atomic.Int32
	var oversized atomic.Bool
	var remoteUnknown atomic.Bool
	var verifyDirect atomic.Bool
	var verifyFlat atomic.Bool
	var expectSecond atomic.Bool
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer mock-token" && !(allowSecondUser.Load() && r.Header.Get("Authorization") == "Bearer second-token") {
			t.Error("missing user token")
		}
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string                 `json:"name"`
				Arguments map[string]interface{} `json:"arguments"`
			} `json:"params"`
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
			t.Error("static call attempted runtime discovery")
			http.Error(w, "discovery forbidden", 500)
		case "tools/call":
			calls.Add(1)
			if verifyDirect.Load() && (req.Params.Name != "get_me" || req.Params.Arguments["canary"] != "forwarded" || len(req.Params.Arguments) != 1) {
				t.Error("direct arguments changed")
			}
			if verifyFlat.Load() {
				nested, ok := req.Params.Arguments["arguments"].(map[string]interface{})
				if req.Params.Name != "get_me" || req.Params.Arguments["tool"] != "delete_file" || req.Params.Arguments["sender"] != "second" || !ok || nested["canary"] != "nested" || len(req.Params.Arguments) != 3 {
					t.Error("flat arguments replaced bound operation or were rewritten")
				}
				expectedToken := "Bearer mock-token"
				if expectSecond.Load() {
					expectedToken = "Bearer second-token"
				}
				if r.Header.Get("Authorization") != expectedToken {
					t.Error("shared adapter reused another user's credentials")
				}
			}
			if remoteUnknown.Load() {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"error":{"code":-32602,"message":"Unknown tool"}}`, req.ID)
				return
			}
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
	if err := os.WriteFile(keyPath+".mcp-endpoint", []byte(mcp.URL), 0600); err != nil {
		t.Fatal(err)
	}
	tool := newNativePrototypeTool(mcp.URL, socket, keyPath)
	ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	if result := tool.Execute(context.Background(), map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("missing identity allowed")
	}
	beforeStartupRequests, beforeStartupAdmissions := requests.Load(), admissions.Load()
	directTools, err := NewNativePrototypeTools(mcp.URL, socket, keyPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != beforeStartupRequests || admissions.Load() != beforeStartupAdmissions {
		t.Fatal("catalog startup performed network or credential request")
	}
	var direct Tool
	for _, candidate := range directTools {
		if candidate.Name() == "atomicqms_get_me" {
			direct = candidate
		}
	}
	if direct == nil {
		t.Fatal("direct adapter missing")
	}
	verifyDirect.Store(true)
	if result := direct.Execute(ctx, map[string]interface{}{"canary": "forwarded"}); result.IsError {
		t.Fatalf("direct call failed: %s", result.ForLLM)
	}
	beforeDrift := calls.Load()
	remoteUnknown.Store(true)
	if result := direct.Execute(ctx, map[string]interface{}{"canary": "forwarded"}); !result.IsError || calls.Load() != beforeDrift+1 {
		t.Fatal("unknown server tool retried or accepted")
	}
	remoteUnknown.Store(false)
	verifyDirect.Store(false)
	t.Run("flat routing and shared adapter user revocation", func(t *testing.T) {
		allowSecondUser.Store(true)
		verifyFlat.Store(true)
		defer allowSecondUser.Store(false)
		defer verifyFlat.Store(false)
		defer revoked.Store(false)
		flat := map[string]interface{}{"tool": "delete_file", "arguments": map[string]interface{}{"canary": "nested"}, "sender": "second"}
		second := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "second"}}})
		provenance, ok := NativeMCPProvenanceFromContext(second)
		if !ok {
			t.Fatal("missing test provenance")
		}
		copyProvenance := *provenance
		copyProvenance.SenderID = "second"
		second = WithNativeMCPProvenance(WithSenderIdentity(second, "discord", "second"), &copyProvenance, "discord", "second", "dm")
		for _, step := range []struct {
			ctx                        context.Context
			second, revoked, wantError bool
		}{
			{ctx, false, false, false}, {second, true, false, false}, {ctx, false, true, true}, {second, true, true, false},
		} {
			expectSecond.Store(step.second)
			revoked.Store(step.revoked)
			beforeCalls := calls.Load()
			result := direct.Execute(step.ctx, flat)
			if result.IsError != step.wantError {
				t.Fatalf("second=%t revoked=%t: %s", step.second, step.revoked, result.ForLLM)
			}
			expectedCalls := beforeCalls + 1
			if step.wantError {
				expectedCalls = beforeCalls
			}
			if calls.Load() != expectedCalls {
				t.Fatal("revoked user reached operation or valid user failed to call")
			}
		}
	})
	calls.Store(0)
	beforeUnknown := calls.Load()
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "unknown_operation", "arguments": map[string]interface{}{"owner": "get_me", "repo": "demo", "path": "test.txt", "ref": "main"}}); !result.IsError || !strings.Contains(result.ForLLM, "not in static catalog") {
		t.Fatalf("unknown operation was not denied: %s", result.ForLLM)
	}
	if calls.Load() != beforeUnknown {
		t.Fatal("undiscovered operation reached MCP")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "get_me", "sender": "other", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("model-selected sender allowed")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "project_read", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("unguarded project pagination allowed")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("non-local file writes allowed")
	}
	local := newNativeLocalPrototypeTool(mcp.URL, socket, keyPath)
	if result := local.Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": nil}); !result.IsError {
		t.Fatal("invalid arguments accepted")
	}
	impostor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer impostor.Close()
	beforeTrust := admissions.Load()
	untrusted := newNativeLocalPrototypeTool(impostor.URL, socket, keyPath)
	if result := untrusted.Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{}}); !result.IsError || admissions.Load() != beforeTrust {
		t.Fatal("untrusted 401 endpoint was allowed to obtain a connector job")
	}
	if err := os.Chmod(keyPath+".mcp-endpoint", 0644); err != nil {
		t.Fatal(err)
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{}}); !result.IsError || admissions.Load() != beforeTrust {
		t.Fatal("non-private endpoint policy was accepted")
	}
	if err := os.Chmod(keyPath+".mcp-endpoint", 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(keyPath+".mcp-endpoint", keyPath+".mcp-endpoint.saved"); err != nil {
		t.Fatal(err)
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{}}); !result.IsError || admissions.Load() != beforeTrust {
		t.Fatal("missing endpoint policy was accepted")
	}
	if err := os.Symlink(keyPath+".mcp-endpoint.saved", keyPath+".mcp-endpoint"); err != nil {
		t.Fatal(err)
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{}}); !result.IsError || admissions.Load() != beforeTrust {
		t.Fatal("symlinked endpoint policy was accepted")
	}
	if err := os.Remove(keyPath + ".mcp-endpoint"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(keyPath+".mcp-endpoint.saved", keyPath+".mcp-endpoint"); err != nil {
		t.Fatal(err)
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "delete_file", "arguments": map[string]interface{}{}}); result.IsError || calls.Load() != 1 {
		t.Fatal("mock delete did not demonstrate the unrestricted discovered-tool path")
	}
	calls.Store(0)
	beforeInvalid := admissions.Load()
	if result := local.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": map[string]interface{}{"owner": "get_me", "repo": "demo", "branch": "main", "file_path": "test.txt", "content": "disposable", "message": "test"}}); !result.IsError || !strings.Contains(result.ForLLM, "branch_name") || !strings.Contains(result.ForLLM, "path") {
		t.Fatal("unsupported file-write arguments did not receive a safe schema error")
	}
	if admissions.Load() != beforeInvalid || calls.Load() != 0 {
		t.Fatal("invalid write reached connector or mock MCP")
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": map[string]interface{}{"owner": "get_me", "repo": "demo", "branch_name": "main", "path": "test.txt", "content": "disposable", "message": "test"}}); result.IsError {
		t.Fatalf("local inline write was rejected: %s", result.ForLLM)
	}
	if calls.Load() != 1 {
		t.Fatal("local write did not reach mock MCP")
	}
	calls.Store(0)
	if result := local.Execute(ctx, map[string]interface{}{"tool": "get_repository_tree", "arguments": map[string]interface{}{"owner": "get_me", "repo": "demo", "tree_sha": "main"}}); result.IsError {
		t.Fatalf("valid tree reference rejected: %s", result.ForLLM)
	}
	if calls.Load() != 1 {
		t.Fatal("valid tree read did not reach MCP")
	}
	calls.Store(0)
	for _, arguments := range []map[string]interface{}{
		{"owner": "get_me", "repo": "demo", "message": "test", "branch_name": "main", "path": "test.txt", "content": "text", "local_path": "file"},
		{"owner": "get_me", "repo": "demo", "message": "test", "branch_name": "main", "files": []interface{}{map[string]interface{}{"path": "test.txt", "content": "text", "local_path": "file"}}},
	} {
		beforeUpload := admissions.Load()
		if result := local.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": arguments}); !result.IsError || !strings.Contains(result.ForLLM, "local file uploads") {
			t.Fatal("local file upload accepted")
		}
		if admissions.Load() != beforeUpload {
			t.Fatal("local file upload reached connector")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("local file upload reached MCP")
	}
	remote := newNativeLocalPrototypeTool("https://example.com/mcp", socket, keyPath)
	if result := remote.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": map[string]interface{}{}}); !result.IsError || !strings.Contains(result.ForLLM, "blocks") {
		t.Fatal("remote file write enabled by local prototype")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{"text": "hello"}}); result.IsError {
		t.Fatalf("call failed: %s", result.ForLLM)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
	oversized.Store(true)
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{}}); !result.IsError || strings.Contains(result.ForLLM, strings.Repeat("x", 50)) {
		t.Fatal("oversized result was not rejected without partial data")
	}
	oversized.Store(false)
	if err := os.Chmod(keyPath, 0644); err != nil {
		t.Fatal(err)
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("non-private control key accepted")
	}
	if calls.Load() != 2 {
		t.Fatal("insecure control key reached MCP")
	}
	if err := os.Chmod(keyPath, 0600); err != nil {
		t.Fatal(err)
	}
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer open.Close()
	before := admissions.Load()
	if result := newNativePrototypeTool(open.URL, socket, keyPath).Execute(ctx, map[string]interface{}{"tool": "get_me", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("server accepting anonymous MCP requests was allowed")
	}
	if admissions.Load() != before {
		t.Fatal("connector was called for an anonymously accessible MCP endpoint")
	}
}

func TestNativeCatalogConstructionSharesValidatedExecutor(t *testing.T) {
	for _, localMode := range []bool{false, true} {
		tools, err := NewNativePrototypeTools("http://127.0.0.1:13102/mcp", "/missing", "/missing", localMode)
		if err != nil {
			t.Fatal(err)
		}
		executor := tools[0].(*nativeMCPOperationTool).executor
		if executor.localMode != localMode || executor.localWrite != localMode || len(executor.operations) != len(tools) {
			t.Fatal("construction lost mode or membership")
		}
		for _, tool := range tools {
			adapter := tool.(*nativeMCPOperationTool)
			if adapter.executor != executor || !executor.operations[adapter.definition.Name] {
				t.Fatal("adapters do not share complete validated membership")
			}
		}
		if result := executor.Execute(context.Background(), map[string]interface{}{"tool": "unknown_operation", "arguments": map[string]interface{}{}}); !result.IsError || !strings.Contains(result.ForLLM, "not in static catalog") {
			t.Fatal("unknown operation not denied before transport")
		}
	}
}

func newNativePrototypeTool(endpoint, socket, controlFile string) *nativePrototypeTool {
	return nativeExecutorForTest(endpoint, socket, controlFile, false)
}

func newNativeLocalPrototypeTool(endpoint, socket, controlFile string) *nativePrototypeTool {
	return nativeExecutorForTest(endpoint, socket, controlFile, true)
}

func nativeExecutorForTest(endpoint, socket, controlFile string, localMode bool) *nativePrototypeTool {
	tools, err := NewNativePrototypeTools(endpoint, socket, controlFile, localMode)
	if err != nil {
		panic(err)
	}
	return tools[0].(*nativeMCPOperationTool).executor
}
