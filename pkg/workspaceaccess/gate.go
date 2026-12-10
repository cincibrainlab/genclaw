// Package workspaceaccess checks a Fluxer turn with a trusted local verifier.
package workspaceaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const socketEnv = "GENCLAW_ATOMICQMS_ACCESS_SOCKET"
const maxResponseBytes = 4096

// ErrUnavailable hides the distinction between a missing workspace, a denied
// request, and an unreachable authority in user-facing code.
var ErrUnavailable = errors.New("workspace access unavailable")

// Identity comes from the authenticated gateway event. WorkspaceID is bound
// by the first successful check and pinned on subsequent checks for that turn.
type Identity struct {
	SenderID    string `json:"sender_id"`
	GuildID     string `json:"guild_id"`
	ChannelID   string `json:"channel_id"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	ChannelKind string `json:"-"`
}

// RespondsWithoutMention reports whether the verified workspace room is open
// to ordinary messages. Missing and unknown kinds require explicit invocation.
func (i *Identity) RespondsWithoutMention() bool {
	if i == nil {
		return false
	}
	switch i.ChannelKind {
	case "ask", "draft", "check":
		return true
	default:
		return false
	}
}

type Gate struct {
	client *http.Client
}

// FromEnv enables the gate only for an explicitly configured private socket.
func FromEnv() (*Gate, error) {
	path, configured := os.LookupEnv(socketEnv)
	if !configured {
		return nil, nil
	}
	return New(path)
}

// New trusts an owner-only socket directory selected by the operator. It never
// connects to a network address or follows a redirect for an access decision.
func New(path string) (*Gate, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("AtomicQMS access socket must be an absolute path")
	}
	canonical, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil || !privateDirectory(canonical) {
		return nil, errors.New("AtomicQMS access socket needs an owner-only directory")
	}
	path = filepath.Join(canonical, filepath.Base(path))
	dialer := net.Dialer{Timeout: 2 * time.Second}
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			info, err := os.Lstat(path)
			if err != nil || !privateDirectory(canonical) || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0077 != 0 {
				return nil, ErrUnavailable
			}
			return dialer.DialContext(ctx, "unix", path)
		},
	}
	return &Gate{client: &http.Client{Transport: transport, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func privateDirectory(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode().Perm()&0077 == 0
}

// Authorize obtains a fresh decision. The verifier responds with HTTP 200
// and the stable workspace ID only after confirming the sender and route.
func (g *Gate) Authorize(ctx context.Context, identity Identity) (Identity, error) {
	if g == nil || !snowflake(identity.SenderID) || !snowflake(identity.GuildID) || !snowflake(identity.ChannelID) ||
		(identity.WorkspaceID != "" && !workspaceID(identity.WorkspaceID)) {
		return Identity{}, ErrUnavailable
	}
	var grant struct {
		WorkspaceID string `json:"workspace_id"`
		ChannelKind string `json:"channel_kind"`
	}
	if err := g.request(ctx, "/v1/authorize", identity, &grant, maxResponseBytes); err != nil || !workspaceID(grant.WorkspaceID) ||
		(identity.WorkspaceID != "" && identity.WorkspaceID != grant.WorkspaceID) {
		return Identity{}, ErrUnavailable
	}
	identity.WorkspaceID = grant.WorkspaceID
	identity.ChannelKind = grant.ChannelKind
	return identity, nil
}

// ReadFile asks the trusted verifier to read from the pinned AtomicQMS
// repository. The verifier must independently check the sender and route
// against this same ID before accessing repository contents.
func (g *Gate) ReadFile(ctx context.Context, identity Identity, path string) (string, error) {
	const maxText = 16 << 10
	if g == nil || !snowflake(identity.SenderID) || !snowflake(identity.GuildID) || !snowflake(identity.ChannelID) ||
		!workspaceID(identity.WorkspaceID) || !fs.ValidPath(path) || path == "." || len(path) > 1024 ||
		strings.ContainsAny(path, "\\%\x00\r\n") {
		return "", ErrUnavailable
	}
	request := struct {
		Identity
		Path string `json:"path"`
	}{identity, path}
	var result struct {
		WorkspaceID string  `json:"workspace_id"`
		Text        *string `json:"text"`
	}
	if err := g.request(ctx, "/v1/read-file", request, &result, 6*maxText+4096); err != nil ||
		result.WorkspaceID != identity.WorkspaceID || result.Text == nil || len(*result.Text) > maxText ||
		!utf8.ValidString(*result.Text) || strings.ContainsRune(*result.Text, 0) {
		return "", ErrUnavailable
	}
	return *result.Text, nil
}

// Resync returns the current verified workspace IDs for the authenticated
// gateway sender. Channel links are deliberately discarded by this caller.
func (g *Gate) Resync(ctx context.Context, senderID string) (map[int64]struct{}, error) {
	if g == nil || !snowflake(senderID) {
		return nil, ErrUnavailable
	}
	request := struct {
		SenderID string `json:"sender_id"`
	}{senderID}
	var view []struct {
		RepositoryID int64 `json:"repository_id"`
	}
	if err := g.request(ctx, "/v1/resync", request, &view, 1<<20); err != nil || view == nil {
		return nil, ErrUnavailable
	}
	ids := make(map[int64]struct{}, len(view))
	for _, ws := range view {
		if ws.RepositoryID < 1 {
			return nil, ErrUnavailable
		}
		ids[ws.RepositoryID] = struct{}{}
	}
	return ids, nil
}

func (g *Gate) request(ctx context.Context, path string, input, output any, limit int64) error {
	body, err := json.Marshal(input)
	if err != nil {
		return ErrUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://workspace-access"+path, bytes.NewReader(body))
	if err != nil {
		return ErrUnavailable
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := g.client.Do(request)
	if err != nil {
		return ErrUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(raw)) > limit || json.Unmarshal(raw, output) != nil {
		return ErrUnavailable
	}
	return nil
}

func snowflake(id string) bool {
	v, err := strconv.ParseUint(id, 10, 64)
	return err == nil && v > 0 && strconv.FormatUint(v, 10) == id
}

func workspaceID(id string) bool {
	return id != "" && len(id) <= 128 && strings.TrimSpace(id) == id && !strings.ContainsAny(id, "\r\n\x00")
}
