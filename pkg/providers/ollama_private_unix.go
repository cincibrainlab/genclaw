//go:build unix

package providers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

func NewPrivateOllamaProvider(socket string) (*OllamaProvider, error) {
	if !filepath.IsAbs(socket) || filepath.Clean(socket) != socket {
		return nil, errors.New("private model unavailable")
	}
	directory := filepath.Dir(socket)
	canonical, err := filepath.EvalSymlinks(directory)
	if err != nil || canonical != directory {
		return nil, errors.New("private model unavailable")
	}
	approvedPeer, err := os.Lstat(socket)
	if err != nil {
		return nil, errors.New("private model unavailable")
	}
	owned := func(info os.FileInfo) bool {
		stat, ok := info.Sys().(*syscall.Stat_t)
		return ok && stat.Uid == uint32(os.Geteuid())
	}
	valid := func() bool {
		parent, parentErr := os.Lstat(directory)
		peer, peerErr := os.Lstat(socket)
		return parentErr == nil && parent.IsDir() && owned(parent) && parent.Mode().Perm()&0077 == 0 && peerErr == nil && owned(peer) && peer.Mode()&os.ModeSocket != 0 && peer.Mode().Perm()&0077 == 0 && os.SameFile(approvedPeer, peer)
	}
	if !valid() {
		return nil, errors.New("private model unavailable")
	}
	dialer := net.Dialer{Timeout: time.Second}
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "private-model:80" || !valid() {
				return nil, errors.New("private model unavailable")
			}
			return dialer.DialContext(ctx, "unix", socket)
		},
	}
	return &OllamaProvider{apiBase: "http://private-model", privateResponseLimit: 128 << 10, httpClient: &http.Client{
		Transport:     transport,
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}
