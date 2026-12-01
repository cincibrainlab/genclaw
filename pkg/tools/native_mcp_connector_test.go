//go:build unix

package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestNativeConnectorRequiresPersonalDMAndValidCapability(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "genclaw-socket-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "job.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	capability := base64.RawURLEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	calls := make(chan struct{}, 2)
	var deny atomic.Bool
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- struct{}{}
		var body struct {
			FluxUser   string `json:"flux_user"`
			PersonalDM bool   `json:"personal_dm"`
		}
		if r.Method != "POST" || r.URL.Path != "/v1/access-token" || r.Header.Get("Authorization") != "Bearer "+capability ||
			json.NewDecoder(r.Body).Decode(&body) != nil || body.FluxUser != "user" || !body.PersonalDM {
			t.Error("invalid connector request")
		}
		if deny.Load() {
			http.Error(w, "mock-access "+capability, http.StatusForbidden)
			return
		}
		fmt.Fprintf(w, `{"access_token":"mock-access","expires_at":%d}`, time.Now().Add(time.Hour).Unix())
	})}
	go server.Serve(listener)
	defer server.Close()

	client := newNativeMCPPrototype("unused", nil)
	ctx := prototypeDM(client, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	token, err := nativeConnectorToken(ctx, path, capability)
	if err != nil || token != "mock-access" {
		t.Fatalf("token retrieval failed: %v", err)
	}
	<-calls
	deny.Store(true)
	if _, err := nativeConnectorToken(ctx, path, capability); err == nil || strings.Contains(err.Error(), capability) || strings.Contains(err.Error(), "mock-access") {
		t.Fatal("connector rejection was not safely handled")
	}
	<-calls
	for _, tc := range []struct {
		ctx        context.Context
		capability string
	}{
		{context.Background(), capability},
		{ctx, ""},
		{ctx, "short"},
	} {
		if _, err := nativeConnectorToken(tc.ctx, path, tc.capability); err == nil {
			t.Fatal("missing identity or capability was accepted")
		}
	}
	select {
	case <-calls:
		t.Fatal("rejected request reached connector")
	default:
	}
	if _, err := nativeConnectorToken(ctx, path, strings.Repeat("x", 32)+"\nsecret"); err == nil {
		t.Fatal("invalid capability accepted")
	}
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeConnectorToken(ctx, path, capability); err == nil {
		t.Fatal("non-owner-only socket accepted")
	}
	select {
	case <-calls:
		t.Fatal("insecure socket reached connector")
	default:
	}
}
