package routing

import (
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestPHIGlobalDefaultExplicitCloudMappingCurrentPolicy(test *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Mode = config.ModePhi
	cfg.Routing.Enabled = true
	cfg.Routing.Mappings = []config.RoutingMapping{{Channel: "discord", ChatID: "synthetic", Workspace: test.TempDir(), AllowedSenders: []string{"trusted"}, Mode: config.ModeCloud}}
	resolver, err := NewResolver(cfg)
	if err != nil {
		test.Fatal(err)
	}
	message := bus.InboundMessage{Channel: "discord", ChatID: "synthetic", SenderID: "trusted", Metadata: map[string]string{"is_mention": "true"}}
	decision := resolver.Resolve(message)
	if !decision.Allowed || decision.Runtime.Mode != config.ModeCloud {
		test.Fatalf("explicit cloud mapping no longer overrides global default: %+v", decision)
	}
	pool := NewAgentLoopPoolWithFactory(func(target LoopTarget) (inboundHandler, error) {
		return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
	})
	defer pool.Close()
	if err := pool.Dispatch(test.Context(), LoopTarget{Workspace: decision.Workspace, Runtime: decision.Runtime}, message); err != nil {
		test.Fatal(err)
	}
	cfg.Routing.Mappings[0].Mode = config.ModePhi
	resolver, err = NewResolver(cfg)
	if err != nil {
		test.Fatal(err)
	}
	if resolver.Resolve(message).Allowed {
		test.Fatal("PHI-target admitted")
	}
}
