//go:build unix

package tools

// This client authenticates the trusted launcher and forwards execution identity.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

func nativeConnectorToken(ctx context.Context, socket, control string) (string, error) {
	fail := errors.New("connector credential unavailable")
	raw, err := base64.RawURLEncoding.DecodeString(control)
	if err != nil || len(raw) < 32 || !filepath.IsAbs(socket) {
		return "", fail
	}
	if err := requireNativePersonalDM(ctx); err != nil {
		return "", fail
	}
	id, ok := SenderIdentityFromContext(ctx)
	if !ok || id.Channel != "discord" {
		return "", fail
	}
	body, err := json.Marshal(map[string]interface{}{"flux_user": id.RawID, "personal_dm": true})
	if err != nil {
		return "", fail
	}
	client, err := nativeConnectorClient(socket)
	if err != nil {
		return "", fail
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/v1/access-token", bytes.NewReader(body))
	if err != nil {
		return "", fail
	}
	req.Header.Set("Authorization", "Bearer "+control)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fail
	}
	defer resp.Body.Close()
	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresAt   int64  `json:"expires_at"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil ||
		result.AccessToken == "" || result.ExpiresAt <= time.Now().Add(30*time.Second).Unix() {
		return "", fail
	}
	return result.AccessToken, nil
}

func nativeConnectorClient(socket string) (*http.Client, error) {
	fail := errors.New("per-job connector unavailable")
	if !filepath.IsAbs(socket) {
		return nil, fail
	}
	for _, path := range []string{filepath.Dir(socket), socket} {
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Perm()&0077 != 0 {
			return nil, fail
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Geteuid() ||
			(path == socket && info.Mode()&os.ModeSocket == 0) ||
			(path != socket && !info.IsDir()) {
			return nil, fail
		}
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return client, nil
}
