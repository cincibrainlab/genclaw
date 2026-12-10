package channels

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

func discordPipelineAuthority(t *testing.T) *atomic.Bool {
	return discordPipelineAuthorityForKind(t, "ask")
}

func discordPipelineAuthorityForKind(t *testing.T, kind string) *atomic.Bool {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("private Unix socket fixture")
	}
	dir, err := os.MkdirTemp("/tmp", "genclaw-discord-pipeline-")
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
	revoked := &atomic.Bool{}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/resync" {
			var request struct {
				SenderID string `json:"sender_id"`
			}
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.SenderID != "11" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if revoked.Load() {
				fmt.Fprint(w, "[]")
			} else {
				fmt.Fprint(w, `[{"repository_id":81}]`)
			}
			return
		}
		var identity workspaceaccess.Identity
		if json.NewDecoder(r.Body).Decode(&identity) != nil || identity.SenderID != "11" || identity.GuildID != "22" || identity.ChannelID != "33" ||
			identity.WorkspaceID != "" && identity.WorkspaceID != "repo-one" {
			w.WriteHeader(400)
			return
		}
		if revoked.Load() {
			w.WriteHeader(403)
			return
		}
		fmt.Fprintf(w, `{"workspace_id":"repo-one","channel_kind":%q}`, kind)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	t.Setenv("GENCLAW_ATOMICQMS_ACCESS_SOCKET", path)
	return revoked
}

type discordPipelineProvider struct {
	entered, release chan struct{}
	calls            atomic.Int32
}

func (p *discordPipelineProvider) GetDefaultModel() string { return "fixture" }
func (p *discordPipelineProvider) Chat(ctx context.Context, messages []providers.Message, tools []providers.ToolDefinition, model string, options map[string]interface{}) (*providers.LLMResponse, error) {
	p.calls.Add(1)
	close(p.entered)
	select {
	case <-p.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &providers.LLMResponse{Content: "genuine reply from normal agent"}, nil
}

func TestProtectedDiscordNormalGatewayAgentAndActualSend(t *testing.T) {
	for _, mode := range []string{"allowed", "revoke in flight", "revoke after queue"} {
		t.Run(mode, func(t *testing.T) {
			revoked := discordPipelineAuthority(t)
			mb := bus.NewMessageBus()
			defer mb.Close()
			channel, err := NewDiscordChannel(config.DiscordConfig{Token: "fixture-only"}, mb)
			if err != nil {
				t.Fatal(err)
			}
			channel.setRunning(true)
			var sends atomic.Int32
			channel.sendMessageFn = func(id string, msg bus.OutboundMessage) error {
				if id != "33" || msg.Content != "genuine reply from normal agent" {
					return fmt.Errorf("wrong normal reply")
				}
				sends.Add(1)
				return nil
			}
			channel.processIncomingMessage(nil, &discordgo.Message{ID: "44", GuildID: "22", ChannelID: "33", Content: "hello", Author: &discordgo.User{ID: "11", Username: "alice"}}, false)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			inbound, ok := mb.ConsumeInbound(ctx)
			if !ok || inbound.WorkspaceIdentity == nil || inbound.WorkspaceIdentity.WorkspaceID != "repo-one" {
				t.Fatal("gateway lost bound identity", inbound)
			}
			provider := &discordPipelineProvider{entered: make(chan struct{}), release: make(chan struct{})}
			cfg := config.DefaultConfig()
			cfg.Agents.Defaults.Workspace = t.TempDir()
			loop := agent.NewAgentLoop(cfg, mb, provider)
			defer loop.Stop()
			done := make(chan struct{})
			go func() { defer close(done); loop.HandleInbound(ctx, inbound) }()
			select {
			case <-provider.entered:
			case <-ctx.Done():
				t.Fatal("normal provider did not start")
			}
			if mode == "revoke in flight" {
				revoked.Store(true)
			}
			close(provider.release)
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("agent did not finish")
			}
			if mode != "revoke in flight" {
				out, ok := mb.SubscribeOutbound(ctx)
				if !ok {
					t.Fatal("normal agent did not publish reply")
				}
				if mode == "revoke after queue" {
					revoked.Store(true)
					if err := channel.Send(ctx, out); !errors.Is(err, workspaceaccess.ErrUnavailable) || sends.Load() != 0 {
						t.Fatal("queued reply escaped after revocation", err, sends.Load())
					}
					return
				}
				if err := channel.Send(ctx, out); err != nil || sends.Load() != 1 {
					t.Fatal("genuine allowed reply did not reach actual transport", err, sends.Load())
				}
			} else {
				wait, cancel := context.WithTimeout(ctx, 15*time.Millisecond)
				defer cancel()
				if out, ok := mb.SubscribeOutbound(wait); ok {
					t.Fatal("revoked turn published", out)
				}
				if sends.Load() != 0 {
					t.Fatal("revoked turn sent to transport")
				}
			}
		})
	}
}

func TestProtectedDiscordDeniesBeforeMediaAndDisablesSlashCallbacks(t *testing.T) {
	for _, mode := range []string{"denied", "DM"} {
		t.Run(mode, func(t *testing.T) {
			revoked := discordPipelineAuthority(t)
			revoked.Store(mode == "denied")
			mb := bus.NewMessageBus()
			defer mb.Close()
			channel, err := NewDiscordChannel(config.DiscordConfig{Token: "fixture-only"}, mb)
			if err != nil {
				t.Fatal(err)
			}
			var downloads, callbacks atomic.Int32
			media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { downloads.Add(1); fmt.Fprint(w, "synthetic audio") }))
			defer media.Close()
			guild := "22"
			if mode == "DM" {
				guild = ""
			}
			channel.processIncomingMessage(nil, &discordgo.Message{ID: "44", GuildID: guild, ChannelID: "33", Content: "hello", Author: &discordgo.User{ID: "11"},
				Attachments: []*discordgo.MessageAttachment{{URL: media.URL, Filename: "fixture.wav", ContentType: "audio/wav"}}}, false)
			channel.interactionRespondFn = func(*discordgo.Interaction, *discordgo.InteractionResponse) error { callbacks.Add(1); return nil }
			channel.handleInteractionCreate(nil, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand}})
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Millisecond)
			defer cancel()
			if msg, ok := mb.ConsumeInbound(ctx); ok {
				t.Fatal("denied input reached agent bus", msg)
			}
			if downloads.Load() != 0 || callbacks.Load() != 0 {
				t.Fatal("unscoped media or command acted", downloads.Load(), callbacks.Load())
			}
		})
	}
}

func TestProtectedWorkspaceChannelInvocation(t *testing.T) {
	for _, tc := range []struct {
		name, kind, invocation string
		denied, want           bool
	}{
		{name: "ask", kind: "ask", want: true},
		{name: "draft", kind: "draft", want: true},
		{name: "check", kind: "check", want: true},
		{name: "general quiet", kind: "general"},
		{name: "general mention", kind: "general", invocation: "mention", want: true},
		{name: "general reply", kind: "general", invocation: "reply", want: true},
		{name: "old verifier quiet"},
		{name: "old verifier mention", invocation: "mention", want: true},
		{name: "unauthorized mention", kind: "ask", invocation: "mention", denied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			discordPipelineAuthorityForKind(t, tc.kind).Store(tc.denied)
			mb := bus.NewMessageBus()
			defer mb.Close()
			ch, err := NewDiscordChannel(config.DiscordConfig{Token: "fixture-only"}, mb)
			if err != nil {
				t.Fatal(err)
			}
			defer ch.stopAllTyping()
			ch.botUserID = "55"
			ch.setRunning(true)
			var typed atomic.Bool
			ch.sendTypingFn = func(string) error { typed.Store(true); return nil }
			msg := &discordgo.Message{ID: "44", GuildID: "22", ChannelID: "33", Content: "hello", Author: &discordgo.User{ID: "11"}}
			bot := &discordgo.User{ID: "55", Bot: true}
			switch tc.invocation {
			case "mention":
				msg.Mentions = []*discordgo.User{bot}
			case "reply":
				msg.MessageReference = &discordgo.MessageReference{MessageID: "88"}
				msg.ReferencedMessage = &discordgo.Message{ID: "88", Author: bot}
			}

			ch.processIncomingMessage(nil, msg, false)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if !tc.want {
				cancel()
				ctx, cancel = context.WithTimeout(t.Context(), 25*time.Millisecond)
				defer cancel()
			}
			got, ok := mb.ConsumeInbound(ctx)
			if ok != tc.want || !tc.want && typed.Load() {
				t.Fatalf("forwarded=%v typing=%v, want forwarded=%v: %+v", ok, typed.Load(), tc.want, got)
			}
		})
	}
}
