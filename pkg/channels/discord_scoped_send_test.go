package channels

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

func TestProtectedDiscordSendStopsAfterMidReplyRevocation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("owner-only Unix socket fixture")
	}
	directory, err := os.MkdirTemp("/tmp", "genclaw-send-check-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(directory) })
	path := filepath.Join(directory, "access.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	var revoked atomic.Bool
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var identity workspaceaccess.Identity
		if r.Method != http.MethodPost || r.URL.Path != "/v1/authorize" || json.NewDecoder(r.Body).Decode(&identity) != nil ||
			identity.SenderID != "11" || identity.GuildID != "22" || identity.ChannelID != "33" || identity.WorkspaceID != "repo-91" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if revoked.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"workspace_id":"repo-91"}`)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	gate, err := workspaceaccess.New(path)
	if err != nil {
		t.Fatal(err)
	}
	channel := newTestDiscordChannel()
	channel.accessGate = gate
	var sent atomic.Int32
	channel.sendMessageFn = func(_ string, _ bus.OutboundMessage) error {
		sent.Add(1)
		revoked.Store(true)
		return nil
	}
	identity := workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33", WorkspaceID: "repo-91"}
	message := bus.OutboundMessage{Channel: "discord", ChatID: identity.ChannelID,
		Content: strings.Repeat("a", discordMaxRunes+1), WorkspaceIdentity: &identity}
	if err := channel.Send(t.Context(), message); !errors.Is(err, workspaceaccess.ErrUnavailable) || sent.Load() != 1 {
		t.Fatalf("revocation did not stop remaining chunks: %v, %d sends", err, sent.Load())
	}
	revoked.Store(false)
	message.WorkspaceIdentity = nil
	if err := channel.Send(t.Context(), message); !errors.Is(err, workspaceaccess.ErrUnavailable) || sent.Load() != 1 {
		t.Fatalf("unscoped output reached Discord: %v, %d sends", err, sent.Load())
	}
}
