package tools

// This transport is deliberately not registered as a tool. The connector
// authentication and trusted Fluxer DM boundary are not yet available.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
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
	var data []byte
	if media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); media == "text/event-stream" {
		token := ""
		if guarded, ok := resp.Body.(*nativeMCPTokenBody); ok {
			token = guarded.token
		}
		data, err = nativeMCPEventResponse(resp.Body, c.nextID, token)
		if err != nil {
			return nil, errors.New("invalid MCP event stream; reconcile remote state before retrying a write")
		}
	} else {
		data, err = io.ReadAll(io.LimitReader(resp.Body, 32<<20+1))
		if err != nil || len(data) > 32<<20 {
			return nil, errors.New("invalid or oversized MCP response; reconcile remote state before retrying a write")
		}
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

type nativeMCPTokenBody struct {
	io.ReadCloser
	token string
}

// Return the first matching response, even when the server keeps the stream open.
func nativeMCPEventResponse(body io.Reader, id int, token string) ([]byte, error) {
	reader := bufio.NewReader(io.LimitReader(body, 32<<20+1))
	var line, event bytes.Buffer
	afterCR := false
	hasData := false
	consumed := 0
	if prefix, _ := reader.Peek(3); bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = reader.Discard(3)
		consumed = 3
	}
	for n := consumed; n <= 32<<20; n++ {
		ch, err := reader.ReadByte()
		if err != nil {
			return nil, errors.New("incomplete SSE response")
		}
		if n == 32<<20 {
			return nil, errors.New("oversized SSE response")
		}
		if afterCR && ch == '\n' {
			afterCR = false
			continue
		}
		afterCR = ch == '\r'
		if ch != '\r' && ch != '\n' {
			line.WriteByte(ch)
			continue
		}
		value := line.String()
		line.Reset()
		if value == "" {
			if !hasData {
				continue
			}
			data := append([]byte(nil), event.Bytes()...)
			event.Reset()
			hasData = false
			var envelope struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			if json.Unmarshal(data, &envelope) != nil ||
				(envelope.Method != "" && len(envelope.ID) != 0) ||
				(token != "" && (bytes.Contains(data, []byte(token)) || nativeJSONContainsToken(data, token))) {
				return nil, errors.New("invalid SSE response")
			}
			if string(envelope.ID) == fmt.Sprint(id) {
				return data, nil
			}
			continue
		}
		if value[0] == ':' {
			continue
		}
		field, part, _ := strings.Cut(value, ":")
		if field == "data" {
			if hasData {
				event.WriteByte('\n')
			}
			event.WriteString(strings.TrimPrefix(part, " "))
			hasData = true
		}
	}
	return nil, errors.New("oversized SSE response")
}

// Scan every JSON string token, including duplicate object keys and their values.
func nativeJSONContainsToken(data []byte, token string) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	for {
		value, err := decoder.Token()
		if err == io.EOF {
			return false
		}
		if err != nil {
			return true
		}
		if text, ok := value.(string); ok && strings.Contains(text, token) {
			return true
		}
	}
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

type nativeMCPToolDefinition struct {
	Name string
	Raw  json.RawMessage
}

func (c *nativeMCPPrototype) discover(ctx context.Context) ([]nativeMCPToolDefinition, error) {
	var definitions []nativeMCPToolDefinition
	cursor := ""
	seen := map[string]bool{}
	cursors := map[string]bool{}
	total := 0
	// ponytail: cap discovery at 64 pages and 32 MiB; stream inventory if larger servers need support.
	for pageCount := 0; pageCount < 64; pageCount++ {
		params := map[string]interface{}{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		result, err := c.request(ctx, "tools/list", params, false)
		if err != nil {
			return nil, err
		}
		total += len(result)
		if total > 32<<20 {
			return nil, errors.New("MCP tool inventory too large")
		}
		var page struct {
			Tools      []json.RawMessage `json:"tools"`
			NextCursor string            `json:"nextCursor"`
		}
		if json.Unmarshal(result, &page) != nil || page.Tools == nil {
			return nil, errors.New("invalid MCP tool list")
		}
		for _, raw := range page.Tools {
			var tool struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(raw, &tool) != nil || tool.Name == "" || seen[tool.Name] {
				return nil, errors.New("invalid or duplicate MCP tool name")
			}
			seen[tool.Name] = true
			definitions = append(definitions, nativeMCPToolDefinition{Name: tool.Name, Raw: raw})
		}
		if page.NextCursor == "" {
			return definitions, nil
		}
		if cursors[page.NextCursor] {
			return nil, errors.New("repeated MCP discovery cursor")
		}
		cursors[page.NextCursor] = true
		cursor = page.NextCursor
	}
	return nil, errors.New("too many MCP discovery pages")
}

func (c *nativeMCPPrototype) call(ctx context.Context, name string, arguments map[string]interface{}) (json.RawMessage, error) {
	if name == "" || arguments == nil {
		return nil, errors.New("invalid MCP tool call")
	}
	return c.request(ctx, "tools/call", map[string]interface{}{"name": name, "arguments": arguments}, false)
}
