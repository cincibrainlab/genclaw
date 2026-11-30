package channels

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestNativeMCPProvenanceFromDiscordMessageIsNotSerialized(t *testing.T) {
	session, _ := discordgo.New("Bot secret")
	ch := &DiscordChannel{
		BaseChannel:  NewBaseChannel("discord", config.DiscordConfig{}, bus.NewMessageBus(), nil),
		session:      session,
		ctx:          context.Background(),
		typing:       make(map[string]*typingState),
		sendTypingFn: func(string) error { return nil },
	}
	defer ch.stopAllTyping()
	ch.processIncomingMessage(session, &discordgo.Message{ID: "m", ChannelID: "dm", Content: "hi", Author: &discordgo.User{ID: "user"}}, false)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	msg, ok := ch.bus.ConsumeInbound(ctx)
	if !ok || msg.NativeMCPProvenance == nil {
		t.Fatal("adapter event did not carry native MCP provenance")
	}
	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	var restored bus.InboundMessage
	if err := json.Unmarshal(data, &restored); err != nil || restored.NativeMCPProvenance != nil {
		t.Fatalf("provenance survived serialization: %s, %v", data, err)
	}
}
