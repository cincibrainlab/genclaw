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
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

type nativePrototypeTool struct {
	endpoint, socket, controlFile string
}

func newNativePrototypeTool(endpoint, socket, controlFile string) *nativePrototypeTool {
	return &nativePrototypeTool{endpoint: endpoint, socket: socket, controlFile: controlFile}
}

func NewNativePrototypeTool(endpoint, socket, controlFile string) Tool {
	return newNativePrototypeTool(endpoint, socket, controlFile)
}

func (*nativePrototypeTool) Name() string { return "atomicqms_mcp" }

func (*nativePrototypeTool) Description() string {
	return "Prototype: omit tool to discover operations; otherwise call a discovered tool with structured arguments."
}

func (*nativePrototypeTool) Parameters() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"tool":      map[string]interface{}{"type": "string"},
			"arguments": map[string]interface{}{"type": "object", "additionalProperties": true},
		},
		"additionalProperties": false,
	}
}

func readNativeControl(path string) (string, error) {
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
	key := strings.TrimSpace(string(data))
	raw, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(raw) < 32 {
		return "", fail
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
	for key := range args {
		if key != "tool" && key != "arguments" {
			return ErrorResult("unsupported prototype argument")
		}
	}
	name, hasName := args["tool"].(string)
	if _, present := args["tool"]; present && (!hasName || strings.TrimSpace(name) == "") {
		return ErrorResult("tool must be a nonempty string")
	}
	arguments, hasArgs := args["arguments"].(map[string]interface{})
	if hasName && (!hasArgs || arguments == nil) {
		return ErrorResult("arguments must be a JSON object")
	}
	if name == "create_or_update_file" || name == "project_read" {
		return ErrorResult("prototype blocks this operation until upload and pagination safeguards are implemented")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if requireNativePersonalDM(ctx) != nil {
		return ErrorResult("prototype requires verified personal DM evidence")
	}
	if !nativeMCPRequiresAuth(ctx, t.endpoint) {
		return ErrorResult("prototype MCP endpoint does not require authentication")
	}
	control, err := readNativeControl(t.controlFile)
	if err != nil {
		return ErrorResult("prototype connector credential unavailable")
	}
	var output json.RawMessage
	err = withNativeMCPJob(ctx, t.endpoint, t.socket, control, func(ctx context.Context, client *nativeMCPPrototype) error {
		if err := client.initialize(ctx); err != nil {
			return err
		}
		names, err := client.discover(ctx)
		if err != nil {
			return err
		}
		if !hasName {
			output, err = json.Marshal(names)
			return err
		}
		if !slices.Contains(names, name) {
			return errors.New("undiscovered tool")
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
	})
	if err != nil {
		return ErrorResult("prototype MCP call failed; reconcile remote state before retrying")
	}
	// ponytail: fixed 4000-byte ceiling; reuse safe response-file handling when larger results are needed.
	if len(output) > 4000 {
		return ErrorResult("prototype MCP result exceeds the safe limit; no partial result returned. Reconcile remote state before retrying; use smaller pages where supported")
	}
	return NewToolResult(string(output))
}
