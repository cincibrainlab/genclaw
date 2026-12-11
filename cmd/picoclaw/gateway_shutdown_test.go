package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/routing"
)

type shutdownRunner struct {
	started chan context.Context
	release chan struct{}
}

type blockedShutdownDrainer struct {
	begun bool
}

func TestGatewayShutdownActualFiveMinuteGrace(test *testing.T) {
	if os.Getenv("GENCLAW_VERIFY_FIVE_MINUTE_GRACE") != "1" {
		test.Skip("opt-in five-minute local fixture")
	}
	started := time.Now()
	err := drainGatewayJobs(&blockedShutdownDrainer{}, func() {})
	elapsed := time.Since(started)
	if !errors.Is(err, context.DeadlineExceeded) || elapsed < gatewayShutdownGrace || elapsed > gatewayShutdownGrace+15*time.Second {
		test.Fatalf("grace=%v elapsed=%v error=%v", gatewayShutdownGrace, elapsed, err)
	}
	test.Logf("Actual local drain wait: %v; cancellation deadline returned", elapsed)
}

func (drainer *blockedShutdownDrainer) BeginDrain() { drainer.begun = true }

func (drainer *blockedShutdownDrainer) DrainAcknowledged(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestGatewayShutdownGraceExpires(test *testing.T) {
	if gatewayShutdownGrace != 5*time.Minute {
		test.Fatal("shutdown grace differs from approved five minutes")
	}
	drainer := &blockedShutdownDrainer{}
	ctx, cancel := context.WithTimeout(test.Context(), 10*time.Millisecond)
	defer cancel()
	err := drainGatewayJobsWithContext(ctx, drainer, func() {
		if !drainer.begun {
			test.Fatal("scheduled producers stopped before admission closed")
		}
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		test.Fatalf("expected bounded drain timeout: %v", err)
	}
}

func (runner *shutdownRunner) HandleInbound(context.Context, bus.InboundMessage) {}

func (runner *shutdownRunner) RunJob(ctx context.Context, _ bus.InboundMessage, _ func(string, string)) (string, error) {
	runner.started <- ctx
	select {
	case <-runner.release:
		return "done", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestGatewayShutdownDoesNotWaitForUnacknowledgedJobs(test *testing.T) {
	runner := &shutdownRunner{started: make(chan context.Context, 1), release: make(chan struct{})}
	manager, err := routing.NewJobManager(test.TempDir()+"/jobs.json", config.JobsConfig{MaxConcurrent: 1}, nil, nil, func(routing.LoopTarget) (routing.JobRunner, error) { return runner, nil })
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithCancel(test.Context())
	defer cancel()
	test.Cleanup(func() {
		select {
		case <-runner.release:
		default:
			close(runner.release)
		}
	})
	target := routing.LoopTarget{Workspace: test.TempDir()}
	message := bus.InboundMessage{Channel: "discord", ChatID: "room", SenderID: "user", Content: "work"}
	if err := manager.Submit(ctx, target, message); err != nil {
		test.Fatal(err)
	}
	jobContext := <-runner.started
	scheduledStopped := make(chan struct{})
	finished := make(chan error, 1)
	go func() { finished <- drainGatewayJobs(manager, func() { close(scheduledStopped) }) }()
	<-scheduledStopped
	if !manager.SnapshotHealth().Draining {
		test.Fatal("scheduled producers stopped before admission was closed")
	}
	if err := manager.Submit(ctx, target, message); err != routing.ErrDraining {
		test.Fatalf("new admission during shutdown: %v", err)
	}
	if jobContext.Err() != nil {
		test.Fatal("shutdown canceled accepted work")
	}
	if err := <-finished; err != nil {
		test.Fatal(err)
	}
	if jobContext.Err() != nil {
		test.Fatal("drain helper canceled work before gateway teardown")
	}
	close(runner.release)
	if err := manager.Drain(test.Context()); err != nil {
		test.Fatal(err)
	}
}
