//go:build unix

package tools

// This prototype is opt-in only. A configuration error must never fall back
// to the legacy CLI. It is not production ready.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type nativePrototypeTool struct {
	endpoint, socket, controlFile string
	localWrite                    bool
	localMode                     bool
}

func newNativePrototypeTool(endpoint, socket, controlFile string) *nativePrototypeTool {
	return &nativePrototypeTool{endpoint: endpoint, socket: socket, controlFile: controlFile}
}

func NewNativePrototypeTool(endpoint, socket, controlFile string) Tool {
	return newNativePrototypeTool(endpoint, socket, controlFile)
}

// NewNativeLocalPrototypeTool permits repository file writes only to a literal
// loopback MCP endpoint; its connector still supplies the user-scoped token.
func NewNativeLocalPrototypeTool(endpoint, socket, controlFile string) Tool {
	t := newNativePrototypeTool(endpoint, socket, controlFile)
	t.localMode = true
	u, err := url.Parse(endpoint)
	t.localWrite = err == nil && u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()
	return t
}

func (*nativePrototypeTool) Name() string { return "atomicqms_mcp" }

func (*nativePrototypeTool) Description() string {
	return "Prototype: provide query alone to find schemas without execution. Use a short subject keyword, not a sentence or guessed operation name: the entire query must occur literally in an operation name or description (case-insensitive). Choose by advertised description and schema, not name alone; omit tool and query to list operations; provide tool without arguments to inspect its advertised description and input schema; provide tool and structured arguments to call it. Large metadata is returned in chunks: continue with next_offset as a decimal string and metadata_sha256 from the previous page. get_repository_tree requires owner, repo and tree_sha (a branch, tag or commit). create_or_update_file requires owner, repo, message, branch_name and path or files; use path and branch_name, not file_path or branch."
}

func (*nativePrototypeTool) Parameters() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"tool":            map[string]interface{}{"type": "string"},
			"query":           map[string]interface{}{"type": "string", "description": "Literal case-insensitive substring search of names/descriptions. Use a short subject keyword, not a sentence or guessed operation name. Omit tool and arguments; repeat query when continuing metadata pages."},
			"arguments":       map[string]interface{}{"type": "object", "additionalProperties": true},
			"offset":          map[string]interface{}{"type": "string", "description": "Byte offset for continuing a metadata response; omit for calls"},
			"metadata_sha256": map[string]interface{}{"type": "string", "description": "Digest from the first page, required for later metadata pages"},
		},
		"additionalProperties": false,
	}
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
	for key := range args {
		if key != "tool" && key != "arguments" && key != "query" && key != "offset" && key != "metadata_sha256" {
			return ErrorResult("unsupported prototype argument")
		}
	}
	queryValue, queryProvided := args["query"]
	query, validQuery := queryValue.(string)
	if queryProvided {
		_, toolProvided := args["tool"]
		_, argumentsProvided := args["arguments"]
		if !validQuery || strings.TrimSpace(query) == "" || toolProvided || argumentsProvided {
			return ErrorResult("query must be a nonempty string and must omit tool and arguments")
		}
		query = strings.ToLower(strings.TrimSpace(query))
	}
	name, hasName := args["tool"].(string)
	if _, present := args["tool"]; present && (!hasName || strings.TrimSpace(name) == "") {
		return ErrorResult("tool must be a nonempty string")
	}
	arguments, hasArgs := args["arguments"].(map[string]interface{})
	_, argsProvided := args["arguments"]
	if hasName && argsProvided && (!hasArgs || arguments == nil) {
		return ErrorResult("arguments must be a JSON object")
	}
	inspect := hasName && !argsProvided
	offset := 0
	offsetValue, offsetProvided := args["offset"]
	if offsetProvided {
		value, ok := offsetValue.(string)
		var err error
		if !ok || value == "" || (hasName && !inspect) {
			return ErrorResult("offset is only available for metadata")
		}
		offset, err = strconv.Atoi(value)
		if err != nil || offset < 0 || strconv.Itoa(offset) != value {
			return ErrorResult("invalid metadata offset")
		}
	}
	expectedHash, hashProvided := args["metadata_sha256"].(string)
	if _, present := args["metadata_sha256"]; present && (!hashProvided || !offsetProvided || offset == 0 || len(expectedHash) != 64) {
		return ErrorResult("invalid metadata digest")
	}
	if offset > 0 && !hashProvided {
		return ErrorResult("metadata_sha256 is required for continuation")
	}
	if !inspect && name == "get_repository_tree" {
		ref, ok := arguments["tree_sha"].(string)
		if !ok || strings.TrimSpace(ref) == "" {
			return ErrorResult("get_repository_tree requires tree_sha: provide a branch, tag or commit")
		}
	}
	if !inspect && (name == "project_read" || (name == "create_or_update_file" && !t.localWrite)) {
		return ErrorResult("prototype blocks this operation until upload and pagination safeguards are implemented")
	}
	if !inspect && name == "create_or_update_file" {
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
	undiscovered := false
	client, err := nativeMCPForJob(ctx, t.endpoint, t.socket, control)
	if err != nil {
		return ErrorResult("prototype connector credential unavailable")
	}
	err = func() error {
		if err := client.initialize(ctx); err != nil {
			return err
		}
		definitions, err := client.discover(ctx)
		if err != nil {
			return err
		}
		if queryProvided {
			matches := make([]json.RawMessage, 0)
			for _, definition := range definitions {
				var metadata struct {
					Description string `json:"description"`
				}
				if err := json.Unmarshal(definition.Raw, &metadata); err != nil {
					return err
				}
				if strings.Contains(strings.ToLower(definition.Name), query) || strings.Contains(strings.ToLower(metadata.Description), query) {
					matches = append(matches, definition.Raw)
				}
			}
			result := map[string]interface{}{"tools": matches}
			if len(matches) == 0 {
				result["message"] = "No matching operations; try a different query or omit query to list available names. No operation invoked."
			}
			output, err = json.Marshal(result)
			return err
		}
		if !hasName {
			names := make([]string, 0, len(definitions))
			for _, definition := range definitions {
				names = append(names, definition.Name)
			}
			output, err = json.Marshal(names)
			return err
		}
		found := false
		for _, definition := range definitions {
			if definition.Name == name {
				found = true
				if inspect {
					output = definition.Raw
					return nil
				}
				break
			}
		}
		if !found {
			undiscovered = true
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
	}()
	if undiscovered {
		return ErrorResult("operation not advertised; no operation invoked; omit tool and arguments to discover available operations, then provide a tool without arguments to inspect its schema")
	}
	if err != nil {
		return ErrorResult("prototype MCP call failed; reconcile remote state before retrying")
	}
	if !hasName || inspect {
		if offsetProvided || len(output) > 4000 {
			page, err := nativeMCPMetadataPage(output, offset, expectedHash)
			if err != nil {
				return ErrorResult("metadata changed or offset or encoding is invalid; restart discovery")
			}
			return NewToolResult(string(page))
		}
	}
	// ponytail: fixed 4000-byte ceiling; reuse safe response-file handling when larger results are needed.
	if len(output) > 4000 {
		return ErrorResult("prototype MCP result exceeds the safe limit; no partial result returned. Reconcile remote state before retrying; use smaller pages where supported")
	}
	return NewToolResult(string(output))
}

// Metadata pages are bounded and carry a digest so callers can detect changes.
func nativeMCPMetadataPage(data []byte, offset int, expectedHash string) ([]byte, error) {
	if !utf8.Valid(data) || offset < 0 || offset >= len(data) || !utf8.RuneStart(data[offset]) {
		return nil, errors.New("invalid metadata page")
	}
	end := min(offset+512, len(data))
	for end < len(data) && !utf8.RuneStart(data[end]) {
		end--
	}
	sum := sha256.Sum256(data)
	digest := fmt.Sprintf("%x", sum)
	if expectedHash != "" && expectedHash != digest {
		return nil, errors.New("metadata changed")
	}
	page := map[string]interface{}{"chunk": string(data[offset:end]), "sha256": digest}
	if end < len(data) {
		page["next_offset"] = end
	}
	return json.Marshal(page)
}
