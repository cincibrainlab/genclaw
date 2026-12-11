package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/sipeed/picoclaw/pkg/processing"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	gate, err := workspaceaccess.New("/access/verify.sock")
	if err != nil {
		panic(err)
	}
	identity := workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33"}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	switch os.Args[1] {
	case "job":
		os.Remove("/state/admission.sock")
		listener, failure := net.Listen("unix", "/state/admission.sock")
		if failure != nil {
			panic(failure)
		}
		defer listener.Close()
		if failure = os.Chmod("/state/admission.sock", 0600); failure != nil {
			panic(failure)
		}
		connection, failure := listener.Accept()
		if failure != nil {
			panic(failure)
		}
		server := processing.Server{Access: gate, Output: sourceOutput{}, Worker: "/fixture/worker", StateRoot: "/state", Poll: 20 * time.Millisecond}
		server.Serve(context.Background(), connection, identity, "synthetic-task-1")
		return
	case "read":
		identity, err = gate.Authorize(ctx, identity)
		if err != nil {
			panic(err)
		}
		text, err := gate.ReadFile(ctx, identity, "input.txt")
		if err != nil || text != "SYNTHETIC_ONLY" {
			panic("read failed")
		}
	case "forged":
		identity.SenderID = "99"
		_, err = gate.Authorize(ctx, identity)
		if err == nil {
			panic("forged admitted")
		}
	case "cross":
		identity.WorkspaceID = "repository-456"
		_, err = gate.Authorize(ctx, identity)
		if err == nil {
			panic("cross workspace admitted")
		}
		_, err = gate.ReadFile(ctx, identity, "input.txt")
		if err == nil {
			panic("cross workspace read admitted")
		}
	case "wrong_workspace_read":
		identity.WorkspaceID = "repository-123"
		text, failure := gate.ReadFile(ctx, identity, "input.txt")
		if failure == nil || text != "" {
			panic("wrong HTTP200 binding exposed text")
		}
	case "wrong_workspace_authorize":
		identity.WorkspaceID = "repository-123"
		bound, failure := gate.Authorize(ctx, identity)
		if failure == nil || bound != (workspaceaccess.Identity{}) {
			panic("wrong HTTP200 binding authorized")
		}
	case "revoked":
		identity.WorkspaceID = "repository-123"
		_, err = gate.Authorize(ctx, identity)
		if err == nil {
			panic("revoked admitted")
		}
		_, err = gate.ReadFile(ctx, identity, "input.txt")
		if err == nil {
			panic("revoked read admitted")
		}
	case "missing":
		_, err = gate.Authorize(ctx, identity)
		if err == nil {
			panic("missing socket admitted")
		}
	case "cancel":
		cancel()
		_, err = gate.Authorize(ctx, identity)
		if err == nil {
			panic("cancelled admitted")
		}
		_, err = gate.ReadFile(ctx, identity, "input.txt")
		if err == nil {
			panic("cancelled read admitted")
		}
	default:
		panic("unknown action")
	}
	fmt.Println("verified")
}

type sourceOutput struct{}

func (sourceOutput) Store(ctx context.Context, identity workspaceaccess.Identity, task, result string) error {
	payload, _ := json.Marshal(struct {
		workspaceaccess.Identity
		Task   string `json:"task"`
		Result string `json:"result"`
	}{identity, task, result})
	dialer := net.Dialer{Timeout: time.Second}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", "/access/verify.sock")
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(ctx, "POST", "http://source/v1/write-result", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil {
		return err
	}
	var binding struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if response.StatusCode != 200 || len(data) > 4096 || json.Unmarshal(data, &binding) != nil || binding.WorkspaceID != identity.WorkspaceID {
		return fmt.Errorf("unavailable")
	}
	return nil
}
