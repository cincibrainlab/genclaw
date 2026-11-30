package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNativeMCPPrototypeDiscoveryAndStructuredCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "test-session")
			json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": map[string]interface{}{"protocolVersion": "2025-03-26", "capabilities": map[string]interface{}{}, "serverInfo": map[string]interface{}{"name": "test", "version": "1"}}})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			if r.Header.Get("Mcp-Session-Id") != "test-session" {
				t.Error("missing session")
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": map[string]interface{}{"tools": []interface{}{map[string]interface{}{"name": "new_operation", "inputSchema": map[string]interface{}{"type": "object"}}}}})
		case "tools/call":
			var p struct {
				Name      string                 `json:"name"`
				Arguments map[string]interface{} `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil || p.Name != "new_operation" || p.Arguments["text"] != "a 'quoted' $value" {
				t.Errorf("bad arguments: %s", req.Params)
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"jsonrpc": "2.0", "id": req.ID, "result": map[string]interface{}{"content": []interface{}{map[string]interface{}{"type": "text", "text": "ok"}}}})
		default:
			t.Errorf("unexpected method %q", req.Method)
		}
	}))
	defer server.Close()

	client := newNativeMCPPrototype(server.URL, server.Client())
	ctx := context.Background()
	if err := client.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	names, err := client.discover(ctx)
	if err != nil || len(names) != 1 || names[0] != "new_operation" {
		t.Fatalf("discovery: %v %v", names, err)
	}
	result, err := client.call(ctx, "new_operation", map[string]interface{}{"text": "a 'quoted' $value"})
	if err != nil || !json.Valid(result) {
		t.Fatalf("call: %s %v", result, err)
	}
}

func TestNativeMCPPrototypeRejectsMissingTransportAndRepeatedCursor(t *testing.T) {
	if _, err := newNativeMCPPrototype("", nil).discover(context.Background()); err == nil {
		t.Fatal("missing endpoint and transport accepted")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID int `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"jsonrpc": "2.0", "id": req.ID,
			"result": map[string]interface{}{"tools": []interface{}{}, "nextCursor": "repeated"},
		})
	}))
	defer server.Close()
	if _, err := newNativeMCPPrototype(server.URL, server.Client()).discover(context.Background()); err == nil {
		t.Fatal("repeated cursor accepted")
	}
}
