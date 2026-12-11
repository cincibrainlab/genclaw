package main

import (
	"context"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/routing"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPHIGatewayDefaultDispatchDeniedOffline(t *testing.T) {
	for _, jobs := range []bool{false, true} {
		for _, channel := range []string{"discord", "system", "heartbeat"} {
			t.Run(channel+map[bool]string{false: "-sync", true: "-jobs"}[jobs], func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				msgBus := bus.NewMessageBus()
				defer msgBus.Close()
				target := routing.LoopTarget{Workspace: t.TempDir(), Runtime: routing.RuntimeProfile{Mode: config.ModePhi}}
				var manager *routing.JobManager
				if jobs {
					var err error
					manager, err = routing.NewJobManager(filepath.Join(t.TempDir(), "jobs.json"), config.DefaultConfig().Jobs, msgBus, nil, func(routing.LoopTarget) (routing.JobRunner, error) {
						t.Error("PHI reached job resolver")
						return nil, nil
					})
					if err != nil {
						t.Fatal(err)
					}
				}
				_ = msgBus.PublishInbound(ctx, bus.InboundMessage{Channel: channel, ChatID: "synthetic", Content: "synthetic"})

				done := make(chan struct{})
				go func() { defer close(done); runGatewayDefaultDispatch(ctx, msgBus, nil, manager, target) }()
				if channel != "discord" {
					_ = msgBus.PublishInbound(ctx, bus.InboundMessage{Channel: "discord", ChatID: "barrier", Content: "synthetic"})
				}
				{
					reply, ok := msgBus.SubscribeOutbound(ctx)
					if !ok || !strings.Contains(reply.Content, "PHI chat admission disabled") {
						t.Fatalf("missing denial: %+v", reply)
					}
				}
				cancel()
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Fatal("dispatch did not cancel")
				}
			})
		}
	}
}

func TestPHIGatewayDefaultJobResolverDeniedOffline(t *testing.T) {
	for _, mode := range []string{"phi", "cloud"} {
		cfg := config.DefaultConfig()
		cfg.Agents.Defaults.Mode = mode
		target := routing.LoopTarget{Runtime: routing.RuntimeProfile{Mode: "phi"}}
		if mode == "phi" {
			target.Runtime.Mode = "cloud"
		}
		runner, err := resolveGatewayDefaultJob(cfg, nil, nil, target)
		if mode == "phi" {
			if err != nil {
				t.Fatalf("cloud target incorrectly blocked by global default: %v", err)
			}
			continue
		}
		if err == nil || runner != nil {
			t.Fatalf("PHI default job admitted: %T %v", runner, err)
		}
	}
}

func TestPHIGatewayUnspecifiedJobInheritsDefault(test *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Mode = config.ModePhi
	if runner, err := resolveGatewayDefaultJob(cfg, nil, nil, routing.LoopTarget{}); err == nil || runner != nil {
		test.Fatal("unspecified PHI-default target admitted")
	}
}
