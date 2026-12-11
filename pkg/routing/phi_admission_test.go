package routing

import (
	"context"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"strings"
	"testing"
)

func TestPHIAdmissionBlockedBeforeFactory(t *testing.T) {
	pool := NewAgentLoopPoolWithFactories(func(LoopTarget) (inboundHandler, error) {
		t.Fatal("PHI must not create an in-process handler")
		return nil, nil
	}, func(LoopTarget) (JobRunner, error) {
		t.Fatal("PHI must not create a side-lane handler")
		return nil, nil
	})
	defer pool.Close()
	target := LoopTarget{Workspace: t.TempDir(), Runtime: RuntimeProfile{Mode: "phi", LocalBackend: "ollama", LocalModel: "synthetic"}}
	if err := pool.Dispatch(context.Background(), target, bus.InboundMessage{}); err == nil {
		t.Fatal("PHI dispatch admitted")
	}
	if _, err := pool.ResolveJobHandler(target); err == nil {
		t.Fatal("PHI background job admitted")
	}
	if _, err := pool.ResolveBTWJobHandler(target); err == nil {
		t.Fatal("PHI side lane admitted")
	}
	if pool.Size() != 0 {
		t.Fatal("blocked PHI retained state")
	}
}

func TestPHIResolverBlocksMappedDefaultAndInternalAdmission(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := config.DefaultConfig()
		cfg.Agents.Defaults.Mode = config.ModePhi
		cfg.Routing.Enabled = enabled
		cfg.Routing.Mappings = []config.RoutingMapping{{Channel: "discord", ChatID: "synthetic", Workspace: t.TempDir(), AllowedSenders: []string{"trusted"}, Mode: "phi"}}
		resolver, err := NewResolver(cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range []bus.InboundMessage{
			{Channel: "discord", ChatID: "synthetic", SenderID: "trusted"},
			{Channel: "discord", ChatID: "synthetic", SenderID: "forged"},
			{Channel: "system", ChatID: "discord:synthetic"},
			{Channel: "system", ChatID: "synthetic"},
		} {
			if decision := resolver.Resolve(msg); decision.Allowed {
				t.Fatalf("PHI admission allowed: %+v", decision)
			}
		}
	}
}

func TestPHICloneBlockedBeforeBackendProbe(t *testing.T) {
	_, err := CloneConfigForTarget(config.DefaultConfig(), LoopTarget{Workspace: t.TempDir(), Runtime: RuntimeProfile{Mode: "phi", LocalBackend: "ollama", LocalModel: "synthetic"}})
	if err == nil || !strings.Contains(err.Error(), "separate processing") {
		t.Fatalf("expected admission denial before backend probe, got %v", err)
	}
}

func TestPublicSenderAuthorizationRecheckedAfterRevocation(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Routing.Enabled = true
	cfg.Routing.Mappings = []config.RoutingMapping{{Channel: "discord", ChatID: "synthetic", Workspace: t.TempDir(), AllowedSenders: []string{"trusted"}, Mode: "cloud"}}
	resolver, err := NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	msg := bus.InboundMessage{Channel: "discord", ChatID: "synthetic", SenderID: "trusted", Metadata: map[string]string{"is_mention": "true"}}
	if !resolver.Resolve(msg).Allowed {
		t.Fatal("public authorized sender denied")
	}
	msg.SenderID = "forged"
	if resolver.Resolve(msg).Allowed {
		t.Fatal("forged sender admitted")
	}
	msg.SenderID = "trusted"
	cfg.Routing.Mappings[0].AllowedSenders = []string{"replacement"}
	resolver, err = NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if resolver.Resolve(msg).Allowed {
		t.Fatal("revoked sender admitted after config reload")
	}
}
