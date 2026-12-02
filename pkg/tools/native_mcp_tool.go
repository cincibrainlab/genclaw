//go:build unix

package tools

// This prototype is opt-in only. A configuration error must never fall back
// to the legacy CLI. It is not production ready.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type nativePrototypeTool struct {
	endpoint, socket, controlFile string
	localWrite                    bool
	localMode                     bool
	operations                    map[string]bool
}

type nativeMCPOperationTool struct {
	definition nativeMCPCatalogDefinition
	executor   *nativePrototypeTool
}

func NewNativePrototypeTools(endpoint, socket, controlFile string, localMode bool) ([]Tool, error) {
	definitions, err := parseNativeMCPCatalog(nativeMCPCatalog)
	if err != nil {
		return nil, err
	}
	executor := &nativePrototypeTool{endpoint: endpoint, socket: socket, controlFile: controlFile, localMode: localMode, operations: make(map[string]bool, len(definitions))}
	if localMode {
		endpointURL, parseErr := url.Parse(endpoint)
		executor.localWrite = parseErr == nil && endpointURL.Scheme == "http" && net.ParseIP(endpointURL.Hostname()).IsLoopback()
	}
	result := make([]Tool, 0, len(definitions))
	for _, definition := range definitions {
		executor.operations[definition.Name] = true
		result = append(result, &nativeMCPOperationTool{definition: definition, executor: executor})
	}
	return result, nil
}
func (t *nativeMCPOperationTool) Name() string        { return "atomicqms_" + t.definition.Name }
func (t *nativeMCPOperationTool) Description() string { return t.definition.Description }
func (t *nativeMCPOperationTool) Parameters() map[string]interface{} {
	var schema map[string]interface{}
	json.Unmarshal(t.definition.InputSchema, &schema)
	return schema
}
func (t *nativeMCPOperationTool) Execute(ctx context.Context, args map[string]interface{}) *ToolResult {
	return t.executor.Execute(ctx, map[string]interface{}{"tool": t.definition.Name, "arguments": args})
}

func readNativePrivateFile(path string) (string, error) {
	fail := errors.New("private connector control credential unavailable")
	if !filepath.IsAbs(path) {
		return "", fail
	}
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0077 != 0 {
		return "", fail
	}
	stat, ok := dir.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return "", fail
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", fail
	}
	f := os.NewFile(uintptr(fd), "private-control")
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", fail
	}
	stat, ok = info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return "", fail
	}
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(data) > 4096 {
		return "", fail
	}
	return strings.TrimSpace(string(data)), nil
}

func readNativeControl(path string) (string, error) {
	key, err := readNativePrivateFile(path)
	if err != nil {
		return "", err
	}
	raw, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(raw) < 32 {
		return "", errors.New("private connector control credential unavailable")
	}
	return key, nil
}

// Refuse an endpoint which accepts unauthenticated MCP requests. This is a
// necessary check, not proof that an endpoint has no static-token fallback.
func nativeMCPRequiresAuth(ctx context.Context, endpoint string) bool {
	if !validNativeMCPEndpoint(endpoint) {
		return false
	}
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"sciclaw-prototype","version":"0"}}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusUnauthorized
}

func (t *nativePrototypeTool) Execute(ctx context.Context, args map[string]interface{}) *ToolResult {
	name, hasName := args["tool"].(string)
	arguments, hasArgs := args["arguments"].(map[string]interface{})
	if len(args) != 2 || !hasName || !hasArgs || arguments == nil {
		return ErrorResult("native MCP requires a static operation and argument object")
	}
	if !t.operations[name] {
		return ErrorResult("operation not in static catalog; no operation invoked")
	}
	if name == "get_repository_tree" {
		ref, ok := arguments["tree_sha"].(string)
		if !ok || strings.TrimSpace(ref) == "" {
			return ErrorResult("get_repository_tree requires tree_sha: provide a branch, tag or commit")
		}
	}
	if name == "project_read" || (name == "create_or_update_file" && !t.localWrite) {
		return ErrorResult("prototype blocks this operation until upload and pagination safeguards are implemented")
	}
	if name == "create_or_update_file" {
		if _, ok := arguments["branch"]; ok {
			return ErrorResult("create_or_update_file uses branch_name and path (or files), not branch or file_path; no write attempted")
		}
		if _, ok := arguments["file_path"]; ok {
			return ErrorResult("create_or_update_file uses branch_name and path (or files), not branch or file_path; no write attempted")
		}
		if _, ok := arguments["local_path"]; ok {
			return ErrorResult("local file uploads are not supported in the prototype")
		}
		if files, ok := arguments["files"].([]interface{}); ok {
			for _, file := range files {
				if entry, ok := file.(map[string]interface{}); ok {
					if _, exists := entry["local_path"]; exists {
						return ErrorResult("local file uploads are not supported in the prototype")
					}
				}
			}
		}
		for _, field := range []string{"owner", "repo", "message", "branch_name"} {
			value, ok := arguments[field].(string)
			if !ok || strings.TrimSpace(value) == "" {
				return ErrorResult("create_or_update_file requires owner, repo, message, branch_name and path or files; no write attempted")
			}
		}
		path, _ := arguments["path"].(string)
		files, _ := arguments["files"].([]interface{})
		if strings.TrimSpace(path) == "" && len(files) == 0 {
			return ErrorResult("create_or_update_file requires owner, repo, message, branch_name and path or files; no write attempted")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if requireNativePersonalDM(ctx) != nil {
		return ErrorResult("prototype requires verified personal DM evidence")
	}
	if t.localMode {
		trusted, err := readNativePrivateFile(t.controlFile + ".mcp-endpoint")
		if err != nil || !t.localWrite || trusted != t.endpoint {
			return ErrorResult("prototype MCP destination is not trusted")
		}
	}
	if !nativeMCPRequiresAuth(ctx, t.endpoint) {
		return ErrorResult("prototype MCP endpoint does not require authentication")
	}
	control, err := readNativeControl(t.controlFile)
	if err != nil {
		return ErrorResult("prototype connector credential unavailable")
	}
	var output json.RawMessage
	client, err := nativeMCPForJob(ctx, t.endpoint, t.socket, control)
	if err != nil {
		return ErrorResult("prototype connector credential unavailable")
	}
	err = func() error {
		if err := client.initialize(ctx); err != nil {
			return err
		}
		output, err = client.call(ctx, name, arguments)
		if err != nil {
			return err
		}
		var response struct {
			IsError bool `json:"isError"`
		}
		if json.Unmarshal(output, &response) != nil || response.IsError {
			return errors.New("MCP call failed")
		}
		return nil
	}()
	if err != nil {
		return ErrorResult("prototype MCP call failed; reconcile remote state before retrying")
	}
	// ponytail: fixed 4000-byte ceiling; reuse safe response-file handling when larger results are needed.
	if len(output) > 4000 {
		return ErrorResult("prototype MCP result exceeds the safe limit; no partial result returned. Reconcile remote state before retrying; use smaller pages where supported")
	}
	return NewToolResult(string(output))
}
