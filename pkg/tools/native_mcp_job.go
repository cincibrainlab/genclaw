//go:build unix

package tools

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
	"path/filepath"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// nativeMCPForJob is not registered as a tool. Its caller must obtain a
// job-bound capability from the trusted launcher, never from model arguments.
func nativeMCPForJob(ctx context.Context, endpoint, socket, capability string) (*nativeMCPPrototype, error) {
	fail := errors.New("per-job MCP transport unavailable")
	id, ok := SenderIdentityFromContext(ctx)
	p, hasProvenance := NativeMCPProvenanceFromContext(ctx)
	raw, capErr := base64.RawURLEncoding.DecodeString(capability)
	if !ok || !hasProvenance || id.Channel != "discord" || p.SenderID != id.RawID || p.Session == nil ||
		!validNativeMCPEndpoint(endpoint) ||
		!filepath.IsAbs(socket) || capErr != nil || len(raw) < 32 {
		return nil, fail
	}
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.Proxy = nil
	client := &http.Client{Transport: nativeJobTransport{
		base: base, socket: socket, capability: capability, sender: id.RawID,
		channel: p.ChannelID, session: p.Session,
	}}
	return newNativeMCPPrototype(endpoint, client), nil
}

func validNativeMCPEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	return err == nil && u.Host != "" && u.User == nil && u.Fragment == "" &&
		(u.Scheme == "https" || (u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()))
}

type nativeJobTransport struct {
	base       http.RoundTripper
	socket     string
	capability string
	sender     string
	channel    string
	session    *discordgo.Session
}

func (t nativeJobTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	id, ok := SenderIdentityFromContext(req.Context())
	p, hasProvenance := NativeMCPProvenanceFromContext(req.Context())
	if !ok || !hasProvenance || id.Channel != "discord" || id.RawID != t.sender ||
		p.SenderID != t.sender || p.ChannelID != t.channel || p.Session != t.session {
		return nil, errors.New("per-job MCP transport unavailable")
	}
	token, err := nativeConnectorToken(req.Context(), t.socket, t.capability)
	if err != nil {
		return nil, errors.New("per-job MCP transport unavailable")
	}
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+token)
	resp, err := t.base.RoundTrip(clone)
	if err != nil {
		return nil, errors.New("per-job MCP transport unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20+1))
	resp.Body.Close()
	if err != nil || len(data) > 32<<20 || bytes.Contains(data, []byte(token)) {
		return nil, errors.New("per-job MCP response unavailable")
	}
	var decoded interface{}
	if json.Unmarshal(data, &decoded) == nil && nativeResponseContainsToken(decoded, token) {
		return nil, errors.New("per-job MCP response unavailable")
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}

func nativeResponseContainsToken(value interface{}, token string) bool {
	switch v := value.(type) {
	case string:
		return strings.Contains(v, token)
	case []interface{}:
		for _, item := range v {
			if nativeResponseContainsToken(item, token) {
				return true
			}
		}
	case map[string]interface{}:
		for key, item := range v {
			if strings.Contains(key, token) || nativeResponseContainsToken(item, token) {
				return true
			}
		}
	}
	return false
}
