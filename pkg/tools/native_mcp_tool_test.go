//go:build unix

package tools

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestNativeTreeMissingRefExplainsRequiredArgument(t *testing.T) {
	tool := NewNativeLocalPrototypeTool("http://127.0.0.1:13102/mcp", "/unused", "/unused")
	for _, ref := range []interface{}{nil, "", "  ", 42} {
		args := map[string]interface{}{"owner": "example", "repo": "demo"}
		if ref != nil {
			args["tree_sha"] = ref
		}
		result := tool.Execute(context.Background(), map[string]interface{}{"tool": "get_repository_tree", "arguments": args})
		if !result.IsError || !strings.Contains(result.ForLLM, "tree_sha") || !strings.Contains(result.ForLLM, "branch") {
			t.Fatalf("missing helpful tree reference error: %q", result.ForLLM)
		}
	}
}

func TestNativePrototypeToolDiscoversAndCallsWithoutIdentityArguments(t *testing.T) {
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
	connector := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/access-token":
			admissions.Add(1)
			var body struct {
				FluxUser   string `json:"flux_user"`
				PersonalDM bool   `json:"personal_dm"`
			}
			if r.Header.Get("Authorization") != "Bearer "+control || json.NewDecoder(r.Body).Decode(&body) != nil || body.FluxUser != "user" || !body.PersonalDM {
				t.Error("wrong authenticated sender")
			}
			fmt.Fprintf(w, `{"access_token":"mock-token","expires_at":%d}`, time.Now().Add(time.Hour).Unix())
		default:
			t.Error("unexpected connector request")
		}
	})}
	go connector.Serve(l)
	defer connector.Close()
	var calls atomic.Int32
	var oversized atomic.Bool
	var largeMode atomic.Int32
	var requests atomic.Int32
	const repoDefinition = `{"name":"repo_read","description":"Read repository metadata and details","inputSchema":{"type":"object","properties":{"owner":{"type":"string"},"repo":{"type":"string"},"method":{"type":"string","enum":["get","list","search"],"description":"schema_only_marker"},"page":{"type":"integer"},"perPage":{"type":"integer"}},"required":["method"]},"annotations":{"readOnlyHint":true}}`
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer mock-token" {
			t.Error("missing user token")
		}
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Cursor string `json:"cursor"`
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
			if largeMode.Load() == 1 {
				json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": map[string]interface{}{"tools": []interface{}{map[string]interface{}{"name": "large", "description": strings.Repeat("界", 2000), "inputSchema": map[string]interface{}{"type": "object"}}}}})
				return
			}
			if largeMode.Load() == 2 {
				tools := make([]interface{}, 500)
				for i := range tools {
					tools[i] = map[string]interface{}{"name": fmt.Sprintf("operation_%04d", i)}
				}
				json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": map[string]interface{}{"tools": tools}})
				return
			}
			if req.Params.Cursor == "later" {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[%s]}}`, req.ID, repoDefinition)
				return
			}
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"nextCursor":"later","tools":[{"name":"example","description":"Read example","inputSchema":{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}},{"name":"project_read","description":"project schema","inputSchema":{"type":"object"}},{"name":"create_or_update_file"},{"name":"get_repository_tree"},{"name":"delete_file"}]}}`, req.ID)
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
	if err := os.WriteFile(keyPath+".mcp-endpoint", []byte(mcp.URL), 0600); err != nil {
		t.Fatal(err)
	}
	tool := newNativePrototypeTool(mcp.URL, socket, keyPath)
	ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	if result := tool.Execute(context.Background(), map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("missing identity allowed")
	}
	t.Run("metadata query", func(t *testing.T) {
		for _, tc := range []struct {
			query string
			want  []string
		}{
			{"  RePo_ReAd  ", []string{"repo_read"}},
			{"METADATA AND DETAILS", []string{"repo_read"}},
			{"read", []string{"example", "project_read", "repo_read"}},
			{"delete_file", []string{"delete_file"}},
			{"schema_only_marker", []string{}},
			{"no_such_operation", []string{}},
		} {
			t.Run(tc.query, func(t *testing.T) {
				before := calls.Load()
				result := tool.Execute(ctx, map[string]interface{}{"query": tc.query})
				var metadata struct {
					Tools   []json.RawMessage `json:"tools"`
					Message string            `json:"message"`
				}
				if result.IsError || len(result.ForLLM) > 4000 || json.Unmarshal([]byte(result.ForLLM), &metadata) != nil || metadata.Tools == nil || len(metadata.Tools) != len(tc.want) {
					t.Fatalf("query did not return bounded matching definitions: %s", result.ForLLM)
				}
				for index, raw := range metadata.Tools {
					var definition struct {
						Name string `json:"name"`
					}
					if json.Unmarshal(raw, &definition) != nil || definition.Name != tc.want[index] {
						t.Fatalf("unexpected query definition: %s", raw)
					}
					if definition.Name == "repo_read" && string(raw) != repoDefinition {
						t.Fatalf("full advertised schema and annotations not preserved: %s", raw)
					}
				}
				if len(tc.want) == 0 && !strings.Contains(metadata.Message, "No matching") {
					t.Fatalf("no-match response needs guidance: %s", result.ForLLM)
				}
				if calls.Load() != before {
					t.Fatal("metadata query invoked an operation")
				}
			})
		}
	})
	for _, invalid := range []map[string]interface{}{
		{"query": nil}, {"query": 42}, {"query": true}, {"query": []interface{}{}}, {"query": map[string]interface{}{}},
		{"query": ""}, {"query": " \t"},
		{"query": "repository", "tool": "repo_read"}, {"query": "repository", "tool": nil},
		{"query": "repository", "arguments": nil}, {"query": "repository", "arguments": map[string]interface{}{}},
	} {
		beforeAdmission, beforeRequest := admissions.Load(), requests.Load()
		result := tool.Execute(ctx, invalid)
		if !result.IsError || !strings.Contains(result.ForLLM, "query") || admissions.Load() != beforeAdmission || requests.Load() != beforeRequest {
			t.Fatalf("invalid query reached side effects or lacked useful error: %v: %s", invalid, result.ForLLM)
		}
	}
	if result := tool.Execute(context.Background(), map[string]interface{}{"query": "repository"}); !result.IsError || !strings.Contains(result.ForLLM, "DM") {
		t.Fatal("query bypassed personal DM gate")
	}
	if result := newNativePrototypeTool(mcp.URL, socket, filepath.Join(dir, "missing")).Execute(ctx, map[string]interface{}{"query": "repository"}); !result.IsError || !strings.Contains(result.ForLLM, "credential") {
		t.Fatal("query bypassed connector credential gate")
	}
	beforeUnknown := calls.Load()
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "get_file", "arguments": map[string]interface{}{"owner": "example", "repo": "demo", "path": "test.txt", "ref": "main"}}); !result.IsError || !strings.Contains(result.ForLLM, "not advertised") || !strings.Contains(result.ForLLM, "omit") {
		t.Fatalf("undiscovered tool did not explain how to discover valid operations: %s", result.ForLLM)
	}
	if calls.Load() != beforeUnknown {
		t.Fatal("undiscovered operation reached MCP")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "example", "sender": "other", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("model-selected sender allowed")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "project_read", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("unguarded project pagination allowed")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("non-local file writes allowed")
	}
	local := NewNativeLocalPrototypeTool(mcp.URL, socket, keyPath)
	inspection := local.Execute(ctx, map[string]interface{}{"tool": "example"})
	if inspection.IsError || !strings.Contains(inspection.ForLLM, "Read example") || !strings.Contains(inspection.ForLLM, `"inputSchema"`) || !strings.Contains(inspection.ForLLM, `"query"`) || calls.Load() != 0 {
		t.Fatal("advertised tool schema could not be inspected without invoking it")
	}
	if inspection := local.Execute(ctx, map[string]interface{}{"tool": "project_read"}); inspection.IsError || !strings.Contains(inspection.ForLLM, "project schema") || calls.Load() != 0 {
		t.Fatal("blocked operation metadata could not be inspected without invoking it")
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": nil}); !result.IsError {
		t.Fatal("explicit invalid arguments were interpreted as inspection")
	}
	impostor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer impostor.Close()
	beforeTrust := admissions.Load()
	untrusted := NewNativeLocalPrototypeTool(impostor.URL, socket, keyPath)
	if result := untrusted.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError || admissions.Load() != beforeTrust {
		t.Fatal("untrusted 401 endpoint was allowed to obtain a connector job")
	}
	if result := untrusted.Execute(ctx, map[string]interface{}{"query": "repository"}); !result.IsError || admissions.Load() != beforeTrust {
		t.Fatal("query bypassed endpoint trust gate")
	}
	if err := os.Chmod(keyPath+".mcp-endpoint", 0644); err != nil {
		t.Fatal(err)
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError || admissions.Load() != beforeTrust {
		t.Fatal("non-private endpoint policy was accepted")
	}
	if err := os.Chmod(keyPath+".mcp-endpoint", 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(keyPath+".mcp-endpoint", keyPath+".mcp-endpoint.saved"); err != nil {
		t.Fatal(err)
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError || admissions.Load() != beforeTrust {
		t.Fatal("missing endpoint policy was accepted")
	}
	if err := os.Symlink(keyPath+".mcp-endpoint.saved", keyPath+".mcp-endpoint"); err != nil {
		t.Fatal(err)
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError || admissions.Load() != beforeTrust {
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
	if result := local.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": map[string]interface{}{"owner": "example", "repo": "demo", "branch": "main", "file_path": "test.txt", "content": "disposable", "message": "test"}}); !result.IsError || !strings.Contains(result.ForLLM, "branch_name") || !strings.Contains(result.ForLLM, "path") {
		t.Fatal("unsupported file-write arguments did not receive a safe schema error")
	}
	if admissions.Load() != beforeInvalid || calls.Load() != 0 {
		t.Fatal("invalid write reached connector or mock MCP")
	}
	if result := local.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": map[string]interface{}{"owner": "example", "repo": "demo", "branch_name": "main", "path": "test.txt", "content": "disposable", "message": "test"}}); result.IsError {
		t.Fatalf("local inline write was rejected: %s", result.ForLLM)
	}
	if calls.Load() != 1 {
		t.Fatal("local write did not reach mock MCP")
	}
	calls.Store(0)
	if result := local.Execute(ctx, map[string]interface{}{"tool": "get_repository_tree", "arguments": map[string]interface{}{"owner": "example", "repo": "demo", "tree_sha": "main"}}); result.IsError {
		t.Fatalf("valid tree reference rejected: %s", result.ForLLM)
	}
	if calls.Load() != 1 {
		t.Fatal("valid tree read did not reach MCP")
	}
	calls.Store(0)
	for _, arguments := range []map[string]interface{}{
		{"owner": "example", "repo": "demo", "message": "test", "branch_name": "main", "path": "test.txt", "content": "text", "local_path": "file"},
		{"owner": "example", "repo": "demo", "message": "test", "branch_name": "main", "files": []interface{}{map[string]interface{}{"path": "test.txt", "content": "text", "local_path": "file"}}},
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
	remote := NewNativeLocalPrototypeTool("https://example.com/mcp", socket, keyPath)
	if result := remote.Execute(ctx, map[string]interface{}{"tool": "create_or_update_file", "arguments": map[string]interface{}{}}); !result.IsError || !strings.Contains(result.ForLLM, "blocks") {
		t.Fatal("remote file write enabled by local prototype")
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{"text": "hello"}}); result.IsError {
		t.Fatalf("call failed: %s", result.ForLLM)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
	oversized.Store(true)
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError || strings.Contains(result.ForLLM, strings.Repeat("x", 50)) {
		t.Fatal("oversized result was not rejected without partial data")
	}
	oversized.Store(false)
	if err := os.Chmod(keyPath, 0644); err != nil {
		t.Fatal(err)
	}
	if result := tool.Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError {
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
	if result := newNativePrototypeTool(open.URL, socket, keyPath).Execute(ctx, map[string]interface{}{"tool": "example", "arguments": map[string]interface{}{}}); !result.IsError {
		t.Fatal("server accepting anonymous MCP requests was allowed")
	}
	if admissions.Load() != before {
		t.Fatal("connector was called for an anonymously accessible MCP endpoint")
	}
	if result := newNativePrototypeTool(open.URL, socket, keyPath).Execute(ctx, map[string]interface{}{"query": "repository"}); !result.IsError || admissions.Load() != before {
		t.Fatal("query bypassed endpoint authentication gate")
	}
	for _, mode := range []int32{1, 2, 3} {
		beforeMetadata := calls.Load()
		largeMode.Store(mode)
		if mode == 3 {
			largeMode.Store(1)
		}
		offset := 0
		var whole strings.Builder
		var digest string
		for page := 0; page < 100; page++ {
			args := map[string]interface{}{"offset": strconv.Itoa(offset)}
			if offset != 0 {
				args["metadata_sha256"] = digest
			}
			if mode == 1 {
				args["tool"] = "large"
			}
			if mode == 3 {
				args["query"] = "界"
			}
			result := local.Execute(ctx, args)
			var chunk struct {
				Chunk      string `json:"chunk"`
				NextOffset *int   `json:"next_offset"`
				SHA256     string `json:"sha256"`
			}
			if result.IsError || len(result.ForLLM) > 4000 || json.Unmarshal([]byte(result.ForLLM), &chunk) != nil || chunk.SHA256 == "" {
				t.Fatalf("large discovery page %d was not retrievable", page)
			}
			if digest != "" && digest != chunk.SHA256 {
				t.Fatal("metadata changed across pages")
			}
			digest = chunk.SHA256
			whole.WriteString(chunk.Chunk)
			if chunk.NextOffset == nil {
				break
			}
			if *chunk.NextOffset <= offset {
				t.Fatal("metadata offset did not advance")
			}
			offset = *chunk.NextOffset
		}
		if !json.Valid([]byte(whole.String())) || ((mode == 1 || mode == 3) && !strings.Contains(whole.String(), strings.Repeat("界", 2000))) || (mode == 2 && !strings.Contains(whole.String(), "operation_0499")) {
			t.Fatal("large metadata was incomplete")
		}
		if fmt.Sprintf("%x", sha256.Sum256([]byte(whole.String()))) != digest {
			t.Fatal("metadata digest did not match reconstructed content")
		}
		if calls.Load() != beforeMetadata {
			t.Fatal("metadata paging invoked an MCP tool")
		}
	}
	largeMode.Store(1)
	first := local.Execute(ctx, map[string]interface{}{"tool": "large", "offset": "0"})
	var original struct {
		NextOffset int    `json:"next_offset"`
		SHA256     string `json:"sha256"`
	}
	if first.IsError || json.Unmarshal([]byte(first.ForLLM), &original) != nil || original.NextOffset == 0 {
		t.Fatal("initial metadata page unavailable")
	}
	largeMode.Store(2)
	if result := local.Execute(ctx, map[string]interface{}{"offset": strconv.Itoa(original.NextOffset), "metadata_sha256": original.SHA256}); !result.IsError {
		t.Fatal("changed metadata accepted as continuation")
	}
	largeMode.Store(1)
	queryPage := local.Execute(ctx, map[string]interface{}{"query": "large"})
	if queryPage.IsError || json.Unmarshal([]byte(queryPage.ForLLM), &original) != nil || original.NextOffset == 0 {
		t.Fatal("query did not automatically page large metadata")
	}
	for _, query := range []string{"界", "no_match"} {
		result := local.Execute(ctx, map[string]interface{}{"query": query, "offset": strconv.Itoa(original.NextOffset), "metadata_sha256": original.SHA256})
		if query == "界" && result.IsError {
			t.Fatal("equivalent filtered results rejected the original digest")
		}
		if query == "no_match" && !result.IsError {
			t.Fatal("changed filtered query result accepted original digest")
		}
	}
	largeMode.Store(2)
	if result := local.Execute(ctx, map[string]interface{}{"query": "large", "offset": strconv.Itoa(original.NextOffset), "metadata_sha256": original.SHA256}); !result.IsError {
		t.Fatal("changed advertised query metadata accepted original digest")
	}
	beforeCall := calls.Load()
	if result := local.Execute(ctx, map[string]interface{}{"tool": "delete_file", "arguments": map[string]interface{}{}, "offset": "0"}); !result.IsError || calls.Load() != beforeCall {
		t.Fatal("metadata offset accepted on an operation call")
	}
	if result := local.Execute(ctx, map[string]interface{}{"offset": "512"}); !result.IsError {
		t.Fatal("continuation without a digest accepted")
	}
}

func TestMetadataPageBoundsAndUTF8(t *testing.T) {
	data := []byte(`"` + strings.Repeat("<界", 300) + `"`)
	for _, offset := range []int{-1, len(data), 3} {
		if _, err := nativeMCPMetadataPage(data, offset, ""); err == nil {
			t.Fatalf("invalid UTF-8 offset %d accepted", offset)
		}
	}
	page, err := nativeMCPMetadataPage(data, 0, "")
	if err != nil || len(page) > 4000 {
		t.Fatal("escaped metadata page exceeded the safe response limit")
	}
}
