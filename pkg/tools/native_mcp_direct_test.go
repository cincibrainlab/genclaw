//go:build unix

package tools

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestDirectConnectorUsesAuthenticatedExecutionSender(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "direct-connector-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "s")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	control := base64.RawURLEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			FluxUser   string `json:"flux_user"`
			PersonalDM bool   `json:"personal_dm"`
		}
		if r.Header.Get("Authorization") != "Bearer "+control || json.NewDecoder(r.Body).Decode(&body) != nil || body.FluxUser != "user" || !body.PersonalDM {
			t.Error("execution identity or caller authentication missing")
			http.Error(w, "invalid", http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `{"access_token":"mock-access","expires_at":%d}`, time.Now().Add(time.Hour).Unix())
	})}
	go server.Serve(listener)
	defer server.Close()
	ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	if token, err := nativeConnectorToken(ctx, socket, control); err != nil || token != "mock-access" {
		t.Fatal("direct request failed")
	}
}
