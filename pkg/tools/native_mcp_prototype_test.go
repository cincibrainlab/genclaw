package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/bus"
)

type prototypeRoundTrip func(*http.Request) (*http.Response, error)

func (f prototypeRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func prototypeDM(client *nativeMCPPrototype, channel *discordgo.Channel) context.Context {
	session, _ := discordgo.New("Bot test")
	session.Client = &http.Client{Transport: prototypeRoundTrip(func(r *http.Request) (*http.Response, error) {
		body, _ := json.Marshal(channel)
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body))), Request: r}, nil
	})}
	p := &bus.NativeMCPProvenance{Session: session, ChannelID: "dm", SenderID: "user"}
	return WithNativeMCPProvenance(WithSenderIdentity(context.Background(), "discord", "user"), p, "discord", "user", "dm")
}

func TestNativeMCPPrototypeEventStreamResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		io.WriteString(w, ": keepalive\r\nevent: message\r\ndata: {\"jsonrpc\":\"2.0\",\r\ndata: \"id\":1,\"result\":{\"ok\":true}}\r\n\r\n")
	}))
	defer server.Close()
	client := newNativeMCPPrototype(server.URL, server.Client())
	ctx := prototypeDM(client, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	result, err := client.request(ctx, "tools/list", nil, false)
	if err != nil || !strings.Contains(string(result), `"ok":true`) {
		t.Fatalf("SSE result not decoded: %v", err)
	}
}

func TestNativeMCPEventResponseBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, stream string
		ok           bool
	}{
		{"cr-only", ":keepalive\rdata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}\r\r", true},
		{"prior-event-token", "data: {\"method\":\"notice\",\"params\":{\"secret\":\"\\u0074oken\"}}\n\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}\n\n", false},
		{"unsupported-request", "data: {\"method\":\"server/request\",\"id\":2}\n\n", false},
		{"incomplete", "data: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := nativeMCPEventResponse(strings.NewReader(tc.stream), 1, "token")
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected SSE result: %v", err)
			}
		})
	}
}

func TestNativeJSONTokenScanIncludesDuplicateKeysAndValues(t *testing.T) {
	for _, data := range []string{
		`{"text":"\u0074oken","text":"safe"}`,
		`{"\u0074oken":"secret","token":"safe"}`,
		`{"nested":[{"value":"\u0074oken","value":"safe"}]}`,
	} {
		if !nativeJSONContainsToken([]byte(data), "token") {
			t.Fatal("escaped token hidden by duplicate JSON keys")
		}
	}
	if nativeJSONContainsToken([]byte(`{"number":1e1000,"text":"safe"}`), "token") {
		t.Fatal("safe JSON with a large number was rejected")
	}
}

func TestNativeMCPPrototypeRequiresPersonalDM(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}))
	defer server.Close()
	valid := &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}}
	tests := []struct {
		name     string
		channel  *discordgo.Channel
		identity string
		message  *discordgo.Message
		allow    bool
	}{
		{"personal", valid, "user", nil, true},
		{"missing identity", valid, "", nil, false},
		{"other identity", valid, "other", nil, false},
		{"unknown channel", nil, "user", nil, false},
		{"group", &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeGroupDM, Recipients: []*discordgo.User{{ID: "user"}}}, "user", nil, false},
		{"guild", &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeGuildText, GuildID: "guild"}, "user", nil, false},
		{"no recipients", &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM}, "user", nil, false},
		{"wrong recipient", &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "other"}}}, "user", nil, false},
		{"wrong channel", &discordgo.Channel{ID: "other", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}}, "user", nil, false},
		{"webhook", valid, "user", &discordgo.Message{ChannelID: "dm", WebhookID: "hook", Author: &discordgo.User{ID: "user"}}, false},
		{"bot", valid, "user", &discordgo.Message{ChannelID: "dm", Author: &discordgo.User{ID: "user", Bot: true}}, false},
		{"guild event", valid, "user", &discordgo.Message{ChannelID: "dm", GuildID: "guild", Author: &discordgo.User{ID: "user"}}, false},
		{"guild channel", &discordgo.Channel{ID: "dm", GuildID: "guild", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}}, "user", nil, false},
		{"multiple recipients", &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}, {ID: "other"}}}, "user", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := newNativeMCPPrototype(server.URL, server.Client())
			ctx := prototypeDM(client, tc.channel)
			p, _ := NativeMCPProvenanceFromContext(ctx)
			if tc.message != nil {
				p.ChannelID, p.GuildID, p.WebhookID, p.Bot = tc.message.ChannelID, tc.message.GuildID, tc.message.WebhookID, tc.message.Author.Bot
			}
			ctx = WithNativeMCPProvenance(ctx, p, "discord", "user", "dm")
			before := requests
			ctx = WithSenderIdentity(ctx, "discord", tc.identity)
			_, err := client.request(ctx, "tools/list", nil, false)
			if (err == nil) != tc.allow || requests-before != map[bool]int{true: 1, false: 0}[tc.allow] {
				t.Fatalf("allowed=%v requests=%d err=%v", tc.allow, requests-before, err)
			}
		})
	}
	client := newNativeMCPPrototype(server.URL, server.Client())
	ctx := prototypeDM(client, valid)
	p, _ := NativeMCPProvenanceFromContext(ctx)
	ctx = WithNativeMCPProvenance(ctx, p, "discord", "user", "other")
	if _, err := client.request(ctx, "tools/list", nil, false); err == nil {
		t.Fatal("mismatched job destination accepted")
	}
	ctx = prototypeDM(client, valid)
	p, _ = NativeMCPProvenanceFromContext(ctx)
	p.Session = nil
	ctx = WithNativeMCPProvenance(ctx, p, "discord", "user", "dm")
	if _, err := client.request(ctx, "tools/list", nil, false); err == nil {
		t.Fatal("missing authenticated session accepted")
	}
	ctx = prototypeDM(client, valid)
	p, _ = NativeMCPProvenanceFromContext(ctx)
	p.Session.Token = ""
	if _, err := client.request(ctx, "tools/list", nil, false); err == nil {
		t.Fatal("session without bot token accepted")
	}
}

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
	ctx := prototypeDM(client, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	if err := client.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	names, err := client.discover(ctx)
	if err != nil || len(names) != 1 || names[0].Name != "new_operation" {
		t.Fatalf("discovery: %v %v", names, err)
	}
	result, err := client.call(ctx, "new_operation", map[string]interface{}{"text": "a 'quoted' $value"})
	if err != nil || !json.Valid(result) {
		t.Fatalf("call: %s %v", result, err)
	}
}

func TestNativeMCPDiscoveryPreservesSchemasAcrossPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int `json:"id"`
			Params struct {
				Cursor string `json:"cursor"`
			} `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid request")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if req.Params.Cursor == "" {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"first","description":"first description","inputSchema":{"type":"object"}}],"nextCursor":"next"}}`, req.ID)
		} else {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"second","description":"second description","inputSchema":{"type":"object","required":["x"]}}]}}`, req.ID)
		}
	}))
	defer server.Close()
	client := newNativeMCPPrototype(server.URL, server.Client())
	ctx := prototypeDM(client, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	defs, err := client.discover(ctx)
	if err != nil || len(defs) != 2 || defs[1].Name != "second" || !strings.Contains(string(defs[1].Raw), `"required":["x"]`) || !strings.Contains(string(defs[1].Raw), "second description") {
		t.Fatal("paginated tool metadata was not preserved")
	}
}

func TestNativeMCPDiscoveryBoundsDistinctCursors(t *testing.T) {
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID int `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		count++
		if count > 64 {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[]}}`, req.ID)
			return
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[],"nextCursor":"%d"}}`, req.ID, count)
	}))
	defer server.Close()
	client := newNativeMCPPrototype(server.URL, server.Client())
	ctx := prototypeDM(client, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	if _, err := client.discover(ctx); err == nil || count > 64 {
		t.Fatalf("discovery did not stop at its page limit: %d", count)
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
	client := newNativeMCPPrototype(server.URL, server.Client())
	ctx := prototypeDM(client, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	if _, err := client.discover(ctx); err == nil {
		t.Fatal("repeated cursor accepted")
	}
}
