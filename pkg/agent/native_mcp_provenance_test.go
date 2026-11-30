package agent

import (
	"context"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/tools"
)

type nativeProvenanceProbe struct{ found chan bool }

func (*nativeProvenanceProbe) Name() string        { return "identity_probe" }
func (*nativeProvenanceProbe) Description() string { return "probe" }
func (*nativeProvenanceProbe) Parameters() map[string]interface{} {
	return map[string]interface{}{"type": "object"}
}
func (p *nativeProvenanceProbe) Execute(ctx context.Context, _ map[string]interface{}) *tools.ToolResult {
	_, ok := tools.NativeMCPProvenanceFromContext(ctx)
	p.found <- ok
	return tools.SilentResult("ok")
}

func TestNativeMCPProvenanceIsJobScoped(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = t.TempDir()
	al := NewAgentLoop(cfg, bus.NewMessageBus(), &identityProvider{})
	defer al.Stop()
	probe := &nativeProvenanceProbe{found: make(chan bool, 3)}
	al.RegisterTool(probe)
	session, _ := discordgo.New("Bot test")
	msg := bus.InboundMessage{Channel: "discord", SenderID: "user", ChatID: "dm", Content: "hi", SessionKey: "one",
		NativeMCPProvenance: &bus.NativeMCPProvenance{Session: session, ChannelID: "dm", SenderID: "user"}}
	if _, err := al.RunJob(context.Background(), msg, nil); err != nil {
		t.Fatal(err)
	}
	if !<-probe.found {
		t.Fatal("provenance missing")
	}
	msg.NativeMCPProvenance = nil
	msg.SessionKey = "two"
	stale := tools.WithNativeMCPProvenance(context.Background(), &bus.NativeMCPProvenance{Session: session, ChannelID: "dm", SenderID: "user"}, "discord", "user", "dm")
	if _, err := al.RunJob(stale, msg, nil); err != nil {
		t.Fatal(err)
	}
	if <-probe.found {
		t.Fatal("provenance leaked to another job")
	}
	if _, err := al.ProcessSyntheticWithChannel(stale, "hi", "synthetic", "discord", "dm", "user"); err != nil {
		t.Fatal(err)
	}
	if <-probe.found {
		t.Fatal("synthetic job inherited provenance")
	}
}
