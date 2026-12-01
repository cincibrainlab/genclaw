package channels

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestDiscordLocalModeRoutesOnlyToConfiguredAPI(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/discord-compat/api/v9/channels/123" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Write([]byte(`{"id":"123","type":1,"recipients":[{"id":"456"}]}`))
	}))
	defer server.Close()
	cfg := config.DiscordConfig{Token: "test", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789",
		APIEndpoint: server.URL + "/discord-compat/", GatewayURL: "ws" + strings.TrimPrefix(server.URL, "http") + "/discord-compat/gateway"}
	ch, err := NewDiscordChannel(cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatal(err)
	}
	channel, err := ch.session.Channel("123")
	if err != nil || channel.ID != "123" || requests.Load() != 1 {
		t.Fatalf("channel lookup failed: %v", err)
	}
	gateway, err := ch.session.Gateway()
	if err != nil || gateway != cfg.GatewayURL {
		t.Fatalf("gateway resolution failed: %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	if _, err := ch.session.Client.Do(req); err == nil {
		t.Fatal("unrelated host accepted")
	}
}

func TestDiscordLocalModeGatewayIdentifyUsesFluxerFormat(t *testing.T) {
	cfg := config.DiscordConfig{Token: "test-token", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789", APIEndpoint: "http://127.0.0.1:1234/", GatewayURL: "ws://127.0.0.1:1234/gateway"}
	ch, err := NewDiscordChannel(cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(ch.session.Identify)
	if err != nil {
		t.Fatal(err)
	}
	var identify struct {
		Token      string            `json:"token"`
		Properties map[string]string `json:"properties"`
	}
	if err := json.Unmarshal(data, &identify); err != nil {
		t.Fatal(err)
	}
	if identify.Token != "test-token" || identify.Properties["os"] == "" || identify.Properties["browser"] == "" {
		t.Fatal("local gateway identify must use a raw token and modern properties")
	}
	if _, ok := identify.Properties["$os"]; ok {
		t.Fatal("local gateway identify contains legacy properties")
	}
	if ch.session.Token != "Bot test-token" {
		t.Fatal("REST authentication changed")
	}
}

func TestDiscordLocalModeSendsValidFluxerMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v9/channels/123":
			io.WriteString(w, `{"id":"123","type":1,"recipients":[{"id":"456"}]}`)
		case "/api/v9/channels/123/messages":
			var data map[string]json.RawMessage
			if json.NewDecoder(r.Body).Decode(&data) != nil || string(data["embeds"]) == "null" {
				http.Error(w, "invalid embeds", http.StatusBadRequest)
				return
			}
			io.WriteString(w, `{"id":"1"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg := config.DiscordConfig{Token: "test", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789", APIEndpoint: server.URL, GatewayURL: "ws" + strings.TrimPrefix(server.URL, "http") + "/gateway"}
	ch, err := NewDiscordChannel(cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.sendMessage("123", bus.OutboundMessage{Content: "hello"}); err != nil {
		t.Fatalf("local send failed: %v", err)
	}
}

func TestDiscordLocalModeBlocksNonPersonalDMsAndInteractions(t *testing.T) {
	var sends, interactions atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/v9/channels/")
		if strings.HasSuffix(id, "/messages") {
			w.Write([]byte(`[]`))
			return
		}
		switch id {
		case "123":
			json.NewEncoder(w).Encode(map[string]interface{}{"id": id, "type": 1, "recipients": []interface{}{map[string]string{"id": "456"}}})
		case "124":
			json.NewEncoder(w).Encode(map[string]interface{}{"id": id, "type": 3, "recipients": []interface{}{map[string]string{"id": "456"}}})
		default:
			http.Error(w, "unknown", http.StatusNotFound)
		}
	}))
	defer server.Close()
	cfg := config.DiscordConfig{Token: "test", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789", APIEndpoint: server.URL + "/", GatewayURL: "ws" + strings.TrimPrefix(server.URL, "http") + "/gateway"}
	ch, err := NewDiscordChannel(cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatal(err)
	}
	ch.sendMessageFn = func(string, bus.OutboundMessage) error { sends.Add(1); return nil }
	ch.sendTypingFn = func(string) error { return nil }
	defer ch.stopAllTyping()
	ch.interactionRespondFn = func(*discordgo.Interaction, *discordgo.InteractionResponse) error { interactions.Add(1); return nil }
	ch.botUserID = "789"
	ch.listCommandsFn = func(string, string) ([]*discordgo.ApplicationCommand, error) {
		t.Error("slash command list called")
		return nil, nil
	}
	ch.createCommandFn = func(string, string, *discordgo.ApplicationCommand) (*discordgo.ApplicationCommand, error) {
		t.Error("slash command created")
		return nil, nil
	}
	ch.editCommandFn = func(string, string, string, *discordgo.ApplicationCommand) (*discordgo.ApplicationCommand, error) {
		t.Error("slash command edited")
		return nil, nil
	}
	if err := ch.ensureSlashCommands(); err != nil {
		t.Fatal(err)
	}
	if err := ch.sendMessage("123", bus.OutboundMessage{}); err != nil {
		t.Fatal(err)
	}
	if err := ch.sendMessage("124", bus.OutboundMessage{}); err == nil {
		t.Fatal("group DM allowed")
	}
	if err := ch.sendMessage("125", bus.OutboundMessage{}); err == nil {
		t.Fatal("unknown channel allowed")
	}
	if _, err := ch.sendProgressMessage("124", bus.OutboundMessage{}); err == nil {
		t.Fatal("group progress allowed")
	}
	if err := ch.editProgressMessage("124", "1", bus.OutboundMessage{}); err == nil {
		t.Fatal("group edit allowed")
	}
	if err := ch.sendFile("124", "", bus.OutboundAttachment{}); err == nil {
		t.Fatal("group attachment allowed")
	}
	if err := ch.sendTyping("124"); err == nil {
		t.Fatal("group typing allowed")
	}
	if _, err := ch.GetChannelMessages("124", 1, ""); err == nil {
		t.Fatal("group history allowed")
	}
	ch.handleInteractionCreate(ch.session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{}})
	if sends.Load() != 1 || interactions.Load() != 0 {
		t.Fatal("unexpected send or interaction")
	}
	for _, msg := range []*discordgo.Message{
		{ID: "1", ChannelID: "124", Content: "hi", Author: &discordgo.User{ID: "456"}},
		{ID: "2", ChannelID: "123", GuildID: "guild", Content: "hi", Author: &discordgo.User{ID: "456"}},
		{ID: "3", ChannelID: "123", Content: "hi", Author: &discordgo.User{ID: "other"}},
	} {
		ch.processIncomingMessage(ch.session, msg, false)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, ok := ch.bus.ConsumeInbound(ctx); ok {
		t.Fatal("unverified event reached agent")
	}
	ch.processIncomingMessage(ch.session, &discordgo.Message{ID: "4", ChannelID: "123", Content: "hi", Author: &discordgo.User{ID: "456"}}, false)
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	if msg, ok := ch.bus.ConsumeInbound(ctx2); !ok || msg.NativeMCPProvenance == nil {
		t.Fatal("verified personal DM lost provenance")
	}
}

func TestDiscordLocalModeRejectsUnsafeConfig(t *testing.T) {
	base := config.DiscordConfig{Token: "test", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789", APIEndpoint: "http://127.0.0.1:1234/", GatewayURL: "ws://127.0.0.1:1234/gateway"}
	tests := []func(*config.DiscordConfig){
		func(c *config.DiscordConfig) { c.LocalBotID = "1572071907132440576" },
		func(c *config.DiscordConfig) { c.LocalBotID = c.LocalUserID },
		func(c *config.DiscordConfig) { c.LocalUserID = "" },
		func(c *config.DiscordConfig) { c.GatewayURL = "ws://example.com/gateway" },
		func(c *config.DiscordConfig) { c.APIEndpoint = "http://example.com/" },
		func(c *config.DiscordConfig) { c.LocalDMOnly = false },
	}
	for _, modify := range tests {
		cfg := base
		modify(&cfg)
		if _, err := NewDiscordChannel(cfg, bus.NewMessageBus()); err == nil {
			t.Fatal("unsafe config accepted")
		}
	}
	if _, err := NewDiscordChannel(config.DiscordConfig{Token: "test"}, bus.NewMessageBus()); err != nil {
		t.Fatalf("non-prototype config changed: %v", err)
	}
}

func TestDiscordLocalModeRejectsWrongBotBeforeGateway(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/api/v9/users/@me" {
			t.Errorf("unexpected request %q", r.URL.Path)
		}
		w.Write([]byte(`{"id":"999","bot":true}`))
	}))
	defer server.Close()
	cfg := config.DiscordConfig{Token: "test", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789", APIEndpoint: server.URL + "/", GatewayURL: "ws" + strings.TrimPrefix(server.URL, "http") + "/gateway"}
	ch, err := NewDiscordChannel(cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Start(context.Background()); err == nil {
		t.Fatal("wrong bot identity accepted")
	}
	if requests.Load() != 1 {
		t.Fatal("unexpected request before refusing wrong bot")
	}
}

func TestDiscordLocalModeRejectsGuildMembershipBeforeGateway(t *testing.T) {
	for _, body := range []string{`[{"id":"1"}]`, `null`, "unavailable"} {
		t.Run(body, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				switch r.URL.Path {
				case "/api/v9/users/@me":
					w.Write([]byte(`{"id":"789","bot":true}`))
				case "/api/v9/users/@me/guilds":
					if body == "unavailable" {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					w.Write([]byte(body))
				default:
					t.Errorf("unexpected request %q", r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			cfg := config.DiscordConfig{Token: "test", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789", APIEndpoint: server.URL + "/", GatewayURL: "ws" + strings.TrimPrefix(server.URL, "http") + "/gateway"}
			ch, err := NewDiscordChannel(cfg, bus.NewMessageBus())
			if err != nil {
				t.Fatal(err)
			}
			if err := ch.Start(context.Background()); err == nil || requests.Load() != 2 {
				t.Fatalf("guild membership was not rejected before gateway: %v", err)
			}
		})
	}
}

func TestDiscordLocalModeChecksEmptyGuildsBeforeGateway(t *testing.T) {
	var order []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		order = append(order, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/v9/users/@me":
			w.Write([]byte(`{"id":"789","bot":true}`))
		case "/api/v9/users/@me/guilds":
			w.Write([]byte(`[]`))
		case "/gateway":
			w.WriteHeader(http.StatusBadRequest)
		default:
			t.Errorf("unexpected request %q", r.URL.Path)
		}
	}))
	defer server.Close()
	cfg := config.DiscordConfig{Token: "test", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789", APIEndpoint: server.URL + "/", GatewayURL: "ws" + strings.TrimPrefix(server.URL, "http") + "/gateway"}
	ch, err := NewDiscordChannel(cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Start(context.Background()); err == nil {
		t.Fatal("mock gateway unexpectedly accepted connection")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 3 || order[0] != "/api/v9/users/@me" || order[1] != "/api/v9/users/@me/guilds" || order[2] != "/gateway" {
		t.Fatalf("unsafe startup order: %v", order)
	}
}

func TestDiscordLocalModeInitializesNoOtherChannels(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Channels.MaixCam.Enabled = true
	cfg.Channels.Discord = config.DiscordConfig{Enabled: true, Token: "test", LocalDMOnly: true, LocalUserID: "456", LocalBotID: "789", APIEndpoint: "http://127.0.0.1:1234/", GatewayURL: "ws://127.0.0.1:1234/gateway"}
	manager, err := NewManager(cfg, bus.NewMessageBus())
	if err != nil {
		t.Fatal(err)
	}
	if len(manager.channels) != 1 || manager.channels["discord"] == nil {
		t.Fatal("non-Discord channel initialized")
	}
}
