//go:build unix

package tools

// This client is not registered or wired to a launcher. A trusted per-job
// capability and an isolated connector process are prerequisites.

import (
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

func nativeConnectorToken(ctx context.Context, socket, capability string) (string, error) {
	fail := errors.New("per-job connector credential unavailable")
	raw, err := base64.RawURLEncoding.DecodeString(capability)
	if err != nil || len(raw) < 32 || !filepath.IsAbs(socket) {
		return "", fail
	}
	if err := requireNativePersonalDM(ctx); err != nil {
		return "", fail
	}
	client, err := nativeConnectorClient(socket)
	if err != nil {
		return "", fail
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/v1/access-token", nil)
	if err != nil {
		return "", fail
	}
	req.Header.Set("Authorization", "Bearer "+capability)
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
