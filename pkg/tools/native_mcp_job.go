//go:build unix

package tools

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path/filepath"

	"github.com/bwmarrin/discordgo"
)

// nativeMCPForJob is not registered as a tool. Its caller must obtain a
// job-bound capability from the trusted launcher, never from model arguments.
func nativeMCPForJob(ctx context.Context, endpoint, socket, capability string) (*nativeMCPPrototype, error) {
	fail := errors.New("per-job MCP transport unavailable")
	id, ok := SenderIdentityFromContext(ctx)
	p, hasProvenance := NativeMCPProvenanceFromContext(ctx)
	u, err := url.Parse(endpoint)
	raw, capErr := base64.RawURLEncoding.DecodeString(capability)
	if !ok || !hasProvenance || id.Channel != "discord" || p.SenderID != id.RawID || p.Session == nil ||
		err != nil || u.Host == "" || u.User != nil || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) ||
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
	return t.base.RoundTrip(clone)
}
