package agent

import (
	"context"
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
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type liveAccessFixture struct {
	revoked  atomic.Bool
	remapped atomic.Bool
	checks   atomic.Int32
	denyAt   atomic.Int32
}

func liveAccessSocket(t *testing.T) *liveAccessFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("private Unix socket fixture")
	}
	dir, err := os.MkdirTemp("/tmp", "genclaw-turn-access-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "access.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	fixture := &liveAccessFixture{}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var identity workspaceaccess.Identity
		if r.Method != http.MethodPost || r.URL.Path != "/v1/authorize" || json.NewDecoder(r.Body).Decode(&identity) != nil ||
			identity.SenderID != "11" || identity.GuildID != "22" || identity.ChannelID != "33" {
			http.Error(w, "bad identity", 400)
			return
		}
		check := fixture.checks.Add(1)
		if fixture.revoked.Load() || fixture.denyAt.Load() > 0 && check >= fixture.denyAt.Load() {
			w.WriteHeader(403)
			return
		}
		workspace := "repo-one"
		if fixture.remapped.Load() {
			workspace = "repo-two"
		}
		fmt.Fprintf(w, `{"workspace_id":%q}`, workspace)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	t.Setenv("GENCLAW_ATOMICQMS_ACCESS_SOCKET", path)
	return fixture
}

type accessFlightProvider struct {
	calls    atomic.Int32
	started  chan struct{}
	release  chan struct{}
	tools    []providers.ToolDefinition
	messages []providers.Message
	toolName string
}

func (p *accessFlightProvider) GetDefaultModel() string { return "fixture" }
func (p *accessFlightProvider) Chat(ctx context.Context, messages []providers.Message, definitions []providers.ToolDefinition, model string, options map[string]interface{}) (*providers.LLMResponse, error) {
	call := p.calls.Add(1)
	p.tools, p.messages = definitions, messages
	if len(definitions) != 0 {
		return nil, errors.New("unbound tools exposed")
	}
	if call == 1 && p.started != nil {
		close(p.started)
	}
	if p.release != nil {
		select {
		case <-p.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if call == 1 && p.toolName != "" {
		return &providers.LLMResponse{ToolCalls: []providers.ToolCall{{ID: "fixture-tool", Name: p.toolName, Arguments: map[string]interface{}{"path": "protected.txt", "content": "authorized content", "channel": "discord", "chat_id": "999"}}}}, nil
	}
	return &providers.LLMResponse{Content: "Genuine allowed reply"}, nil
}

func protectedTestLoop(t *testing.T, provider providers.LLMProvider) (*AgentLoop, *bus.MessageBus) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = t.TempDir()
	cfg.Agents.Defaults.MaxToolIterations = 4
	mb := bus.NewMessageBus()
	t.Cleanup(mb.Close)
	al := NewAgentLoop(cfg, mb, provider)
	t.Cleanup(al.Stop)
	return al, mb
}

func trustedAccessMessage() bus.InboundMessage {
	return bus.InboundMessage{Channel: "discord", SenderID: "11", ChatID: "33", SessionKey: "discord:33", Content: "Please answer this question.",
		WorkspaceIdentity: &workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33", WorkspaceID: "repo-one"},
		Metadata:          map[string]string{"user_id": "11", "guild_id": "22", "channel_id": "33", "is_dm": "false"}}
}

func requireNoProtectedOutbound(t *testing.T, mb *bus.MessageBus) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Millisecond)
	defer cancel()
	if msg, ok := mb.SubscribeOutbound(ctx); ok {
		t.Fatal("protected output escaped", msg)
	}
}

func TestWorkspaceAccessRealAgentFlight(t *testing.T) {
	for _, mode := range []string{"allowed", "revoked", "remapped"} {
		t.Run(mode, func(t *testing.T) {
			fixture := liveAccessSocket(t)
			provider := &accessFlightProvider{started: make(chan struct{}), release: make(chan struct{})}
			al, mb := protectedTestLoop(t, provider)
			msg := trustedAccessMessage()
			if err := os.WriteFile(filepath.Join(al.workspace, "AGENTS.md"), []byte("local directory secret must stay local"), 0600); err != nil {
				t.Fatal(err)
			}
			al.sessions.AddMessage(msg.SessionKey, "user", "old workspace secret must not enter this turn")
			done := make(chan struct{})
			go func() { defer close(done); al.HandleInbound(t.Context(), msg) }()
			select {
			case <-provider.started:
			case <-time.After(2 * time.Second):
				t.Fatal("normal agent provider never started")
			}
			if mode == "revoked" {
				fixture.revoked.Store(true)
			}
			if mode == "remapped" {
				fixture.remapped.Store(true)
			}
			close(provider.release)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("agent did not complete")
			}
			if provider.calls.Load() != 1 {
				t.Fatal("unexpected provider calls", provider.calls.Load())
			}
			if len(provider.tools) != 0 {
				t.Fatal("unbound local tools exposed", provider.tools)
			}
			for _, message := range provider.messages {
				if strings.Contains(message.Content, "old workspace secret") || strings.Contains(message.Content, "local directory secret") {
					t.Fatal("reused another binding's history")
				}
			}
			if mode != "allowed" {
				requireNoProtectedOutbound(t, mb)
				return
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			out, ok := mb.SubscribeOutbound(ctx)
			if !ok || out.Content != "Genuine allowed reply" || out.ChatID != "33" || out.WorkspaceIdentity == nil || *out.WorkspaceIdentity != *msg.WorkspaceIdentity {
				t.Fatal("normal reply lost trusted scope", out)
			}
			if len(al.sessions.GetHistory(msg.SessionKey)) != 1 {
				t.Fatal("protected turn persisted history")
			}
		})
	}
}

func TestWorkspaceAccessDeniedStartAndUnscopedEntrancesNeverCallProvider(t *testing.T) {
	for _, mode := range []string{"denied", "unbound", "DM", "forged metadata", "recovered job", "system", "CLI", "heartbeat"} {
		t.Run(mode, func(t *testing.T) {
			fixture := liveAccessSocket(t)
			provider := &accessFlightProvider{}
			al, mb := protectedTestLoop(t, provider)
			msg := trustedAccessMessage()
			switch mode {
			case "denied":
				fixture.revoked.Store(true)
			case "unbound":
				msg.WorkspaceIdentity = nil
			case "DM":
				msg.WorkspaceIdentity.GuildID = ""
				msg.Metadata["guild_id"] = ""
				msg.Metadata["is_dm"] = "true"
			case "forged metadata":
				msg.Metadata["user_id"] = "99"
			case "recovered job":
				raw, _ := json.Marshal(msg)
				var recovered bus.InboundMessage
				json.Unmarshal(raw, &recovered)
				msg = recovered
			case "system":
				msg.Channel = "system"
			case "CLI":
				msg.Channel = "cli"
			case "heartbeat":
				if _, err := al.ProcessHeartbeat(t.Context(), "act now", "discord", "33"); !errors.Is(err, workspaceaccess.ErrUnavailable) {
					t.Fatal(err)
				}
			}
			if mode == "heartbeat" {
				requireNoProtectedOutbound(t, mb)
				if provider.calls.Load() != 0 {
					t.Fatal("heartbeat reached provider")
				}
				return
			}
			if _, err := al.RunJob(t.Context(), msg, func(string, string) { t.Error("untrusted progress callback invoked") }); mode != "heartbeat" && !errors.Is(err, workspaceaccess.ErrUnavailable) {
				t.Fatal(err)
			}
			if provider.calls.Load() != 0 {
				t.Fatal("denied turn reached provider")
			}
			requireNoProtectedOutbound(t, mb)
		})
	}
}

func TestWorkspaceAccessRechecksBeforeFileToolAndBlocksBypasses(t *testing.T) {
	for _, mode := range []string{"write_file", "revoke before tool", "read_file", "list_dir", "word_count", "message", "exec", "spawn", "subagent", "channel_history"} {
		t.Run(mode, func(t *testing.T) {
			fixture := liveAccessSocket(t)
			tool := mode
			if mode == "revoke before tool" {
				tool = "write_file"
			}
			provider := &accessFlightProvider{toolName: tool}
			al, mb := protectedTestLoop(t, provider)
			if mode == "revoke before tool" {
				fixture.denyAt.Store(5)
			}
			al.HandleInbound(t.Context(), trustedAccessMessage())
			_, err := os.Stat(filepath.Join(al.workspace, "protected.txt"))
			if !os.IsNotExist(err) || provider.calls.Load() != 1 {
				t.Fatal("denied tool executed", err, provider.calls.Load())
			}
			requireNoProtectedOutbound(t, mb)
		})
	}
}

func TestWorkspaceAccessFinalDenialDropsRawRunJobAndDirectResult(t *testing.T) {
	for _, mode := range []string{"RunJob", "direct core"} {
		t.Run(mode, func(t *testing.T) {
			fixture := liveAccessSocket(t)
			provider := &accessFlightProvider{}
			al, mb := protectedTestLoop(t, provider)
			// Checks: inbound, core, before provider, after provider, before
			// returning the core result, then before publishing RunJob's reply.
			fixture.denyAt.Store(6)
			if mode == "direct core" {
				fixture.denyAt.Store(5)
			}
			var response string
			var err error
			if mode == "RunJob" {
				response, err = al.RunJob(t.Context(), trustedAccessMessage(), nil)
			} else {
				response, err = al.processMessage(t.Context(), trustedAccessMessage())
			}
			if response != "" || !errors.Is(err, workspaceaccess.ErrUnavailable) || provider.calls.Load() != 1 {
				t.Fatal("final denial returned raw reply", response, err)
			}
			requireNoProtectedOutbound(t, mb)
		})
	}
}
