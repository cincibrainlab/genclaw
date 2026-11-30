package tools

// This transport is deliberately not registered as a tool. The connector
// authentication and trusted Fluxer DM boundary are not yet available.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/bus"
)

type nativeMCPPrototype struct {
	endpoint string
	http     *http.Client
	session  string
	version  string
	nextID   int
}

type nativeMCPProvenanceKey struct{}

// WithNativeMCPProvenance replaces inherited evidence, including with nil.
// Call only at the job boundary; this value is not authentication by itself.
func WithNativeMCPProvenance(ctx context.Context, p *bus.NativeMCPProvenance, channel, sender, chat string) context.Context {
	if p == nil || channel != "discord" || p.ChannelID != chat || p.SenderID != sender || chat == "" || sender == "" {
		return context.WithValue(ctx, nativeMCPProvenanceKey{}, (*bus.NativeMCPProvenance)(nil))
	}
	copy := *p
	return context.WithValue(ctx, nativeMCPProvenanceKey{}, &copy)
}

func NativeMCPProvenanceFromContext(ctx context.Context) (*bus.NativeMCPProvenance, bool) {
	p, ok := ctx.Value(nativeMCPProvenanceKey{}).(*bus.NativeMCPProvenance)
	if !ok || p == nil {
		return nil, false
	}
	copy := *p
	return &copy, true
}

func newNativeMCPPrototype(endpoint string, client *http.Client) *nativeMCPPrototype {
	return &nativeMCPPrototype{endpoint: endpoint, http: client}
}

func requireNativePersonalDM(ctx context.Context) error {
	id, ok := SenderIdentityFromContext(ctx)
	p, hasProvenance := NativeMCPProvenanceFromContext(ctx)
	if !ok || id.Channel != "discord" || !hasProvenance || p.SenderID != id.RawID ||
		p.Bot || p.WebhookID != "" || p.GuildID != "" || p.ChannelID == "" || p.Session == nil || ctx.Err() != nil {
		return errors.New("MCP requires a verified personal bot DM")
	}
	if !strings.HasPrefix(p.Session.Token, "Bot ") || strings.TrimSpace(strings.TrimPrefix(p.Session.Token, "Bot ")) == "" {
		return errors.New("MCP requires a verified personal bot DM")
	}
	channel, err := p.Session.Channel(p.ChannelID, discordgo.WithContext(ctx))
	if err != nil || ctx.Err() != nil || channel == nil || channel.ID != p.ChannelID || channel.GuildID != "" ||
		channel.Type != discordgo.ChannelTypeDM || len(channel.Recipients) != 1 ||
		channel.Recipients[0] == nil || channel.Recipients[0].ID != id.RawID {
		return errors.New("MCP requires a verified personal bot DM")
	}
	return nil
}

func (c *nativeMCPPrototype) request(ctx context.Context, method string, params interface{}, notification bool) (json.RawMessage, error) {
	if c.http == nil || c.endpoint == "" {
		return nil, errors.New("MCP endpoint or authenticated transport unavailable")
	}
	if err := requireNativePersonalDM(ctx); err != nil {
		return nil, err
	}
	c.nextID++
	body := map[string]interface{}{"jsonrpc": "2.0", "method": method, "params": params}
	if !notification {
		body["id"] = c.nextID
	}
	input, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("invalid MCP request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(input))
	if err != nil {
		return nil, errors.New("invalid MCP endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	if c.version != "" {
		req.Header.Set("Mcp-Protocol-Version", c.version)
	}
	// Do not allow redirects to move a connector's credentials to another host.
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("MCP transport failed; reconcile remote state before retrying a write")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MCP HTTP status %d; reconcile remote state before retrying a write", resp.StatusCode)
	}
	if notification {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20+1))
	if err != nil || len(data) > 32<<20 {
		return nil, errors.New("invalid or oversized MCP response; reconcile remote state before retrying a write")
	}
	var response struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &response) != nil || response.JSONRPC != "2.0" || string(response.ID) != fmt.Sprint(c.nextID) || len(response.Result) == 0 || len(response.Error) != 0 {
		return nil, errors.New("invalid or error MCP response; reconcile remote state before retrying a write")
	}
	if method == "initialize" {
		c.session = resp.Header.Get("Mcp-Session-Id")
	}
	return response.Result, nil
}

func (c *nativeMCPPrototype) initialize(ctx context.Context) error {
	result, err := c.request(ctx, "initialize", map[string]interface{}{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]interface{}{},
		"clientInfo":      map[string]string{"name": "sciclaw-prototype", "version": "0"},
	}, false)
	if err != nil {
		return err
	}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(result, &init) != nil || init.ProtocolVersion != "2025-03-26" {
		return errors.New("unsupported MCP protocol version")
	}
	c.version = init.ProtocolVersion
	_, err = c.request(ctx, "notifications/initialized", map[string]interface{}{}, true)
	return err
}

func (c *nativeMCPPrototype) discover(ctx context.Context) ([]string, error) {
	var names []string
	cursor := ""
	seen := map[string]bool{}
	cursors := map[string]bool{}
	for {
		params := map[string]interface{}{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		result, err := c.request(ctx, "tools/list", params, false)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if json.Unmarshal(result, &page) != nil || page.Tools == nil {
			return nil, errors.New("invalid MCP tool list")
		}
		for _, tool := range page.Tools {
			if tool.Name == "" || seen[tool.Name] {
				return nil, errors.New("invalid or duplicate MCP tool name")
			}
			seen[tool.Name] = true
			names = append(names, tool.Name)
		}
		if page.NextCursor == "" {
			return names, nil
		}
		if cursors[page.NextCursor] {
			return nil, errors.New("repeated MCP discovery cursor")
		}
		cursors[page.NextCursor] = true
		cursor = page.NextCursor
	}
}

func (c *nativeMCPPrototype) call(ctx context.Context, name string, arguments map[string]interface{}) (json.RawMessage, error) {
	if name == "" || arguments == nil {
		return nil, errors.New("invalid MCP tool call")
	}
	return c.request(ctx, "tools/call", map[string]interface{}{"name": name, "arguments": arguments}, false)
}
