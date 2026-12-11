package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

type capacityFixtureRunner struct {
	mu         sync.Mutex
	release    chan struct{}
	started    chan struct{}
	submitted  map[string]time.Time
	queue      []time.Duration
	completion []time.Duration
	running    int
	peak       int
}

func (*capacityFixtureRunner) HandleInbound(context.Context, bus.InboundMessage) {}

func (runner *capacityFixtureRunner) RunJob(ctx context.Context, message bus.InboundMessage, _ func(string, string)) (string, error) {
	runner.mu.Lock()
	start := runner.submitted[message.Content]
	runner.queue = append(runner.queue, time.Since(start))
	runner.running++
	if runner.running > runner.peak {
		runner.peak = runner.running
	}
	runner.mu.Unlock()
	runner.started <- struct{}{}
	defer func() {
		runner.mu.Lock()
		runner.running--
		runner.completion = append(runner.completion, time.Since(start))
		runner.mu.Unlock()
	}()
	select {
	case <-runner.release:
		return "synthetic completion", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func capacityPercentile(values []time.Duration, percentile int) float64 {
	ordered := append([]time.Duration(nil), values...)
	sort.Slice(ordered, func(first, second int) bool { return ordered[first] < ordered[second] })
	index := (len(ordered)*percentile+99)/100 - 1
	return float64(ordered[index]) / float64(time.Millisecond)
}

func TestCapacityFixtureBoundedBurst(test *testing.T) {
	const enrolled = 300
	const activeUsers = 12
	const concurrent = 2
	queueLimit, perUser := 8, 2
	runner := &capacityFixtureRunner{release: make(chan struct{}), started: make(chan struct{}, activeUsers), submitted: make(map[string]time.Time)}
	manager, err := NewJobManager(filepath.Join(test.TempDir(), "jobs.json"), config.JobsConfig{MaxConcurrent: concurrent, MaxQueued: &queueLimit, MaxQueuedPerUser: &perUser}, nil, nil, func(LoopTarget) (JobRunner, error) { return runner, nil })
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(test.Context(), 5*time.Second)
	defer cancel()
	released := false
	defer func() {
		if !released {
			close(runner.release)
		}
		cancel()
		cleanup, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		_ = manager.Drain(cleanup)
	}()
	accepted, rejected := 0, 0
	for index := 0; index < activeUsers; index++ {
		identifier := fmt.Sprintf("synthetic-%d", index)
		runner.mu.Lock()
		runner.submitted[identifier] = time.Now()
		runner.mu.Unlock()
		err := manager.Submit(ctx, LoopTarget{Workspace: filepath.Join(test.TempDir(), "workspace")}, bus.InboundMessage{Channel: "discord", ChatID: "fixture", SenderID: identifier, Content: identifier})
		if err == ErrQueueFull {
			rejected++
		} else if err != nil {
			test.Fatal(err)
		} else {
			accepted++
		}
		if index < concurrent {
			select {
			case <-runner.started:
			case <-ctx.Done():
				test.Fatal("fixture runner failed to start")
			}
		}
	}
	health := manager.SnapshotHealth()
	if accepted != concurrent+queueLimit || rejected != activeUsers-accepted || health.Running != concurrent || health.Queued != queueLimit {
		test.Fatalf("unexpected burst: accepted=%d rejected=%d health=%+v", accepted, rejected, health)
	}
	close(runner.release)
	released = true
	if err := manager.Drain(ctx); err != nil {
		test.Fatal(err)
	}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.peak > concurrent || len(runner.completion) != accepted || runner.running != 0 {
		test.Fatal("concurrency or completion invariant failed")
	}
	report := map[string]any{
		"scope":                        "synthetic scheduler-only; not model/download capacity or production sizing",
		"enrolled_users_scenario_only": enrolled, "active_users": activeUsers,
		"accepted": accepted, "rejected": rejected, "peak_concurrent": runner.peak,
		"queue_p50_ms": capacityPercentile(runner.queue, 50), "queue_p95_ms": capacityPercentile(runner.queue, 95),
		"completion_p50_ms": capacityPercentile(runner.completion, 50), "completion_p95_ms": capacityPercentile(runner.completion, 95),
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		test.Fatal(err)
	}
	test.Log(string(encoded))
}
