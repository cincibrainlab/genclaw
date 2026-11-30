//go:build unix

package tools

// This prototype is deliberately unregistered until the server identity,
// fallback behavior, complete result redaction and remaining safeguards are
// verified. A configuration error must never fall back to the legacy CLI.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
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
	return NewToolResult(string(output))
}
