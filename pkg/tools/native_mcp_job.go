//go:build unix

package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"

	"github.com/bwmarrin/discordgo"
)

// nativeMCPForJob receives launcher authentication, never from model arguments.
func nativeMCPForJob(ctx context.Context, endpoint, socket, control string) (*nativeMCPPrototype, error) {
	fail := errors.New("per-job MCP transport unavailable")
	id, ok := SenderIdentityFromContext(ctx)
	p, hasProvenance := NativeMCPProvenanceFromContext(ctx)
	raw, capErr := base64.RawURLEncoding.DecodeString(control)
	if !ok || !hasProvenance || id.Channel != "discord" || p.SenderID != id.RawID || p.Session == nil ||
		!validNativeMCPEndpoint(endpoint) ||
		!filepath.IsAbs(socket) || capErr != nil || len(raw) < 32 {
		return nil, fail
	}
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.Proxy = nil
	client := &http.Client{Transport: nativeJobTransport{
		base: base, socket: socket, control: control, sender: id.RawID,
		channel: p.ChannelID, session: p.Session, credential: &nativeMCPCredentialState{},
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
	control    string
	sender     string
	channel    string
	session    *discordgo.Session
	credential *nativeMCPCredentialState
}

type nativeMCPCredentialState struct {
	mu      sync.Mutex
	digest  [32]byte
	set     bool
	invalid bool
}

func (t nativeJobTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	id, ok := SenderIdentityFromContext(req.Context())
	p, hasProvenance := NativeMCPProvenanceFromContext(req.Context())
	if !ok || !hasProvenance || id.Channel != "discord" || id.RawID != t.sender ||
		p.SenderID != t.sender || p.ChannelID != t.channel || p.Session != t.session {
		return nil, errors.New("per-job MCP transport unavailable")
	}
	token, err := nativeConnectorToken(req.Context(), t.socket, t.control)
	if err != nil {
		return nil, errors.New("per-job MCP transport unavailable")
	}
	if t.credential == nil {
		return nil, errors.New("per-job MCP transport unavailable")
	}
	digest := sha256.Sum256([]byte(token))
	t.credential.mu.Lock()
	if t.credential.invalid || (t.credential.set && t.credential.digest != digest) {
		t.credential.invalid = true
		t.credential.mu.Unlock()
		return nil, errors.New("MCP credential changed; reconcile remote state before retrying")
	}
	t.credential.digest, t.credential.set = digest, true
	t.credential.mu.Unlock()
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+token)
	resp, err := t.base.RoundTrip(clone)
	if err != nil {
		return nil, errors.New("per-job MCP transport unavailable")
	}
	if media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); media == "text/event-stream" {
		// The parser validates each complete event before exposing it.
		resp.Body = &nativeMCPTokenBody{ReadCloser: resp.Body, token: token}
		return resp, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20+1))
	resp.Body.Close()
	if err != nil || len(data) > 32<<20 || bytes.Contains(data, []byte(token)) {
		return nil, errors.New("per-job MCP response unavailable")
	}
	if json.Valid(data) && nativeJSONContainsToken(data, token) {
		return nil, errors.New("per-job MCP response unavailable")
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}
