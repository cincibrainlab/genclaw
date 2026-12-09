package workspaceaccess

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
)

func TestExplicitlyEmptySocketFailsClosed(t *testing.T) {
	t.Setenv(socketEnv, "")
	if gate, err := FromEnv(); gate != nil || err == nil {
		t.Fatal("explicitly empty config disabled workspace protection")
	}
}

func TestAuthorizeRequiresFreshUnchangedBinding(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("owner-only Unix socket fixture")
	}
	dir, err := os.MkdirTemp("/tmp", "genclaw-access-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "verify.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	var revoked, replaced atomic.Bool
	var decisions atomic.Int32
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var identity Identity
		if r.Method != http.MethodPost || r.URL.Path != "/v1/authorize" || json.NewDecoder(r.Body).Decode(&identity) != nil ||
			identity.SenderID != "11" || identity.GuildID != "22" || identity.ChannelID != "33" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		decisions.Add(1)
		if revoked.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		workspace := "repository-123"
		if replaced.Load() {
			workspace = "repository-456"
		}
		fmt.Fprintf(w, `{"workspace_id":%q}`, workspace)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	gate, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := gate.Authorize(t.Context(), Identity{SenderID: "11", GuildID: "22", ChannelID: "33"})
	if err != nil || identity.WorkspaceID != "repository-123" {
		t.Fatal(identity, err)
	}
	revoked.Store(true)
	if _, err := gate.Authorize(t.Context(), identity); !errors.Is(err, ErrUnavailable) {
		t.Fatal("allowed after revocation", err)
	}
	revoked.Store(false)
	replaced.Store(true)
	if _, err := gate.Authorize(t.Context(), identity); !errors.Is(err, ErrUnavailable) {
		t.Fatal("allowed with a changed binding", err)
	}
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.Authorize(t.Context(), identity); !errors.Is(err, ErrUnavailable) || decisions.Load() != 3 {
		t.Fatal("contacted an unsafe socket", err, decisions.Load())
	}
}
