package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

type healthJobRunner struct {
	started chan func(string, string)
}

func (runner *healthJobRunner) HandleInbound(context.Context, bus.InboundMessage) {}

func (runner *healthJobRunner) RunJob(ctx context.Context, _ bus.InboundMessage, progress func(string, string)) (string, error) {
	runner.started <- progress
	<-ctx.Done()
	return "", ctx.Err()
}

func newHealthManager(test *testing.T, concurrent int, runner JobRunner, messenger ProgressMessenger) *JobManager {
	test.Helper()
	manager, err := NewJobManager(filepath.Join(test.TempDir(), "jobs.json"), config.JobsConfig{
		MaxConcurrent: concurrent, AllowBTWDuringWrite: true,
	}, nil, messenger, func(LoopTarget) (JobRunner, error) { return runner, nil })
	if err != nil {
		test.Fatal(err)
	}
	manager.progressInterval = time.Hour
	manager.SetSideLaneResolver(func(LoopTarget) (JobRunner, error) { return runner, nil })
	return manager
}

func healthStarted(test *testing.T, runner *healthJobRunner) func(string, string) {
	test.Helper()
	select {
	case progress := <-runner.started:
		return progress
	case <-time.After(time.Second):
		test.Fatal("runner did not start")
		return nil
	}
}

func waitHealthCounts(test *testing.T, manager *JobManager, queued, running int) JobHealth {
	test.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		health := manager.SnapshotHealth()
		if health.Queued == queued && health.Running == running {
			return health
		}
		time.Sleep(time.Millisecond)
	}
	test.Fatalf("health counts did not reach queued=%d running=%d: %+v", queued, running, manager.SnapshotHealth())
	return JobHealth{}
}

func submitHealthJob(test *testing.T, manager *JobManager, ctx context.Context, target LoopTarget, content string) {
	test.Helper()
	if err := manager.Submit(ctx, target, bus.InboundMessage{
		Channel: "discord", ChatID: "synthetic-room", SessionKey: "synthetic-session", Content: content,
	}); err != nil {
		test.Fatal(err)
	}
}

func TestSnapshotHealthCountsLanesAndSemaphoreWait(test *testing.T) {
	runner := &healthJobRunner{started: make(chan func(string, string), 2)}
	manager := newHealthManager(test, 2, runner, nil)
	target := LoopTarget{Workspace: test.TempDir()}
	other := LoopTarget{Workspace: test.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		waitForNoActiveJobs(test, manager, target.key())
		waitForNoActiveJobs(test, manager, other.key())
	}()
	if health := manager.SnapshotHealth(); health != (JobHealth{}) {
		test.Fatalf("nonempty initial health: %+v", health)
	}
	submitHealthJob(test, manager, ctx, target, "synthetic write")
	healthStarted(test, runner)
	submitHealthJob(test, manager, ctx, target, "/btw synthetic side lane")
	healthStarted(test, runner)
	submitHealthJob(test, manager, ctx, target, "synthetic queued write")
	submitHealthJob(test, manager, ctx, other, "synthetic semaphore waiter")
	health := waitHealthCounts(test, manager, 2, 2)
	if health.OldestQueuedAge < 0 || health.OldestProgressAge < 0 || health.Draining {
		test.Fatalf("unexpected health: %+v", health)
	}
	cancel()
	waitForNoActiveJobs(test, manager, target.key())
	waitForNoActiveJobs(test, manager, other.key())
	if health := manager.SnapshotHealth(); health != (JobHealth{}) {
		test.Fatalf("cancelled jobs still counted: %+v", health)
	}
}

func TestSnapshotHealthActualProgressBeforeThrottle(test *testing.T) {
	runner := &healthJobRunner{started: make(chan func(string, string), 1)}
	messenger := &fakeProgressMessenger{}
	manager := newHealthManager(test, 1, runner, messenger)
	target := LoopTarget{Workspace: test.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); waitForNoActiveJobs(test, manager, target.key()) }()
	submitHealthJob(test, manager, ctx, target, "synthetic stalled job")
	progress := healthStarted(test, runner)
	time.Sleep(20 * time.Millisecond)
	if age := manager.SnapshotHealth().OldestProgressAge; age < 20*time.Millisecond {
		test.Fatalf("runner without callbacks has no running-start age: %s", age)
	}
	progress("thinking", "synthetic first callback")
	time.Sleep(20 * time.Millisecond)
	before := manager.SnapshotHealth().OldestProgressAge
	manager.mu.Lock()
	active := manager.active[target.key()].write
	manager.mu.Unlock()
	recordBefore := active.snapshot()
	progress("thinking", "synthetic throttled callback")
	after := manager.SnapshotHealth().OldestProgressAge
	if after >= before {
		test.Fatalf("same-phase callback did not reset actual progress age: before=%s after=%s", before, after)
	}
	if active.snapshot().Detail != recordBefore.Detail {
		test.Fatal("fixture did not exercise a throttled callback")
	}
	time.Sleep(20 * time.Millisecond)
	before = manager.SnapshotHealth().OldestProgressAge
	reporter := &progressReporter{manager: manager, active: active, ctx: ctx}
	reporter.heartbeat()
	active.update(func(record *JobRecord) { record.UpdatedAt = time.Now().UnixMilli() })
	manager.refreshSelectedJobCard(ctx, active)
	if after = manager.SnapshotHealth().OldestProgressAge; after < before {
		test.Fatalf("card heartbeat/status/UpdatedAt refreshed actual progress: before=%s after=%s", before, after)
	}
	if countMatchingProgress(messenger, "**Thinking**") < 2 {
		test.Fatal("heartbeat did not edit the progress card")
	}
}

func TestSnapshotHealthQueueAgeSurvivesReindexAndRecovery(test *testing.T) {
	storePath := filepath.Join(test.TempDir(), "jobs.json")
	store, err := newJobStore(storePath)
	if err != nil {
		test.Fatal(err)
	}
	target := LoopTarget{Workspace: test.TempDir()}.normalized()
	for index, state := range []JobState{JobStateQueued, JobStateQueued, JobStateRunning, JobStateDone, JobStateFailed, JobStateCancelled} {
		record := JobRecord{
			ID: fmt.Sprintf("synthetic-%d", index), Class: JobClassWrite, State: state,
			Workspace: target.Workspace, Runtime: target.Runtime, StartedAt: time.Now().Add(-time.Hour).UnixMilli(),
			Message: bus.InboundMessage{Channel: "discord", ChatID: "synthetic-room", SessionKey: "synthetic-session", Content: "synthetic-only"},
		}
		if err := store.Save(record); err != nil {
			test.Fatal(err)
		}
	}
	runner := &healthJobRunner{started: make(chan func(string, string), 1)}
	manager, err := NewJobManager(storePath, config.JobsConfig{MaxConcurrent: 1}, nil, nil, func(LoopTarget) (JobRunner, error) { return runner, nil })
	if err != nil {
		test.Fatal(err)
	}
	before := waitHealthCounts(test, manager, 2, 0)
	if before.OldestQueuedAge < time.Hour || before.OldestProgressAge != 0 {
		test.Fatalf("recovery lost queue age or included queued progress: %+v", before)
	}
	manager.mu.Lock()
	manager.reindexQueuedWritesLocked(manager.active[target.key()])
	manager.mu.Unlock()
	if after := manager.SnapshotHealth(); after.OldestQueuedAge < before.OldestQueuedAge {
		test.Fatalf("reindex reset immutable queue age: before=%+v after=%+v", before, after)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); waitForNoActiveJobs(test, manager, target.key()) }()
	manager.Start(ctx)
	healthStarted(test, runner)
	health := waitHealthCounts(test, manager, 1, 1)
	if health.OldestProgressAge >= time.Minute {
		test.Fatalf("running baseline reused queued/recovered age: %+v", health)
	}
	records, err := manager.store.All()
	if err != nil {
		test.Fatal(err)
	}
	if record := findRecordByID(test, records, "synthetic-2"); record.State != JobStateInterrupted {
		test.Fatal("stale running job was not interrupted")
	}
}

func TestSnapshotHealthSanitizedAndOldestRunningOnly(test *testing.T) {
	now := time.Now()
	manager := &JobManager{active: map[string]*targetActiveJobs{
		"synthetic-private-path": {
			write:        &activeJob{record: JobRecord{State: JobStateRunning, ID: "synthetic-private-id", Detail: "synthetic-private-message"}, lastProgressAt: now.Add(-time.Minute)},
			btw:          &activeJob{record: JobRecord{State: JobStateRunning}, lastProgressAt: now.Add(-2 * time.Minute)},
			queuedWrites: []*activeJob{{record: JobRecord{State: JobStateQueued, StartedAt: now.Add(-time.Hour).UnixMilli()}, lastProgressAt: now.Add(-24 * time.Hour)}},
		},
	}}
	health := manager.SnapshotHealth()
	if health.OldestProgressAge < 2*time.Minute || health.OldestProgressAge >= 3*time.Minute || health.Queued != 1 || health.Running != 2 {
		test.Fatalf("wrong aggregation: %+v", health)
	}
	encoded, err := json.Marshal(health)
	if err != nil {
		test.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		test.Fatal(err)
	}
	if reflect.TypeOf(health).NumField() != 5 || len(fields) != 5 {
		test.Fatalf("health exposes extra fields: %s", encoded)
	}
	for _, field := range []string{"Queued", "Running", "OldestQueuedAge", "OldestProgressAge", "Draining"} {
		if _, present := fields[field]; !present {
			test.Fatalf("missing sanitized field %s: %s", field, encoded)
		}
	}
}

func TestJobManagerDrainBoundedAllowsControlsAndFinishes(test *testing.T) {
	runner := &healthJobRunner{started: make(chan func(string, string), 1)}
	manager := newHealthManager(test, 1, runner, nil)
	target := LoopTarget{Workspace: test.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); waitForNoActiveJobs(test, manager, target.key()) }()
	submitHealthJob(test, manager, ctx, target, "synthetic running")
	healthStarted(test, runner)
	submitHealthJob(test, manager, ctx, target, "synthetic queued")
	drainCtx, stopDrain := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stopDrain()
	if err := manager.Drain(drainCtx); !errors.Is(err, context.DeadlineExceeded) {
		test.Fatalf("blocked runner drain must honor caller deadline: %v", err)
	}
	if !manager.SnapshotHealth().Draining {
		test.Fatal("drain transition was not retained after timeout")
	}
	if err := manager.Submit(ctx, target, bus.InboundMessage{Content: "synthetic rejected"}); !errors.Is(err, ErrDraining) {
		test.Fatalf("new work accepted during drain: %v", err)
	}
	manager.mu.Lock()
	queuedID := manager.active[target.key()].queuedWrites[0].snapshot().ShortID
	manager.mu.Unlock()
	for _, content := range []string{"status", "cancel " + queuedID, "cancel"} {
		submit := bus.InboundMessage{Channel: "discord", Content: content, Metadata: map[string]string{"has_direct_mention": "true"}}
		if err := manager.Submit(ctx, target, submit); err != nil {
			test.Fatalf("control rejected during drain: %v", err)
		}
	}
	waitForNoActiveJobs(test, manager, target.key())
	if err := manager.Drain(context.Background()); err != nil {
		test.Fatal(err)
	}
	if health := manager.SnapshotHealth(); health != (JobHealth{Draining: true}) {
		test.Fatalf("unexpected drained health: %+v", health)
	}
}

func TestJobManagerDrainCompletesAcceptedQueue(test *testing.T) {
	runner := &fakeJobRunner{started: make(chan struct{}), block: make(chan struct{})}
	manager := newHealthManager(test, 1, runner, nil)
	target := LoopTarget{Workspace: test.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); waitForNoActiveJobs(test, manager, target.key()) }()
	submitHealthJob(test, manager, ctx, target, "synthetic first")
	select {
	case <-runner.started:
	case <-time.After(time.Second):
		test.Fatal("runner did not start")
	}
	submitHealthJob(test, manager, ctx, target, "synthetic second")
	drainCtx, stopDrain := context.WithTimeout(context.Background(), time.Second)
	defer stopDrain()
	drained := make(chan error, 1)
	go func() { drained <- manager.Drain(drainCtx) }()
	deadline := time.Now().Add(time.Second)
	for !manager.SnapshotHealth().Draining && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !manager.SnapshotHealth().Draining {
		test.Fatal("drain did not begin")
	}
	close(runner.block)
	if err := <-drained; err != nil {
		test.Fatal(err)
	}
	runner.mu.Lock()
	runs := runner.runs
	runner.mu.Unlock()
	if runs != 2 {
		test.Fatalf("drain discarded accepted queued work: runs=%d", runs)
	}
	if health := manager.SnapshotHealth(); health != (JobHealth{Draining: true}) {
		test.Fatalf("drain returned before work finished: %+v", health)
	}
}

func TestSnapshotHealthConcurrentProgressAndCancellation(test *testing.T) {
	runner := &healthJobRunner{started: make(chan func(string, string), 1)}
	manager := newHealthManager(test, 1, runner, nil)
	target := LoopTarget{Workspace: test.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() { cancel(); waitForNoActiveJobs(test, manager, target.key()) }()
	submitHealthJob(test, manager, ctx, target, "synthetic concurrent")
	progress := healthStarted(test, runner)
	var workers sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for iteration := 0; iteration < 50; iteration++ {
				progress("thinking", "synthetic concurrent callback")
				manager.SnapshotHealth()
			}
		}()
	}
	workers.Wait()
	observed := make(chan struct{})
	go func() {
		defer close(observed)
		for iteration := 0; iteration < 200; iteration++ {
			manager.SnapshotHealth()
		}
	}()
	cancel()
	<-observed
	waitForNoActiveJobs(test, manager, target.key())
	waitHealthCounts(test, manager, 0, 0)
}

type blockingHealthMessenger struct {
	match   string
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (messenger *blockingHealthMessenger) SendOrEditProgress(_ context.Context, _, _, _ string, message bus.OutboundMessage) (string, error) {
	if strings.Contains(message.Content, messenger.match) {
		messenger.once.Do(func() {
			close(messenger.entered)
			<-messenger.release
		})
	}
	return "synthetic-progress", nil
}

func TestJobManagerDrainWaitsForCancelledLaunchFinalization(test *testing.T) {
	messenger := &blockingHealthMessenger{match: "**Queued**", entered: make(chan struct{}), release: make(chan struct{})}
	runner := &fakeJobRunner{}
	manager := newHealthManager(test, 1, runner, messenger)
	target := LoopTarget{Workspace: test.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(messenger.release) }) }
	defer release()
	submitHealthJob(test, manager, ctx, target, "synthetic blocked launch")
	select {
	case <-messenger.entered:
	case <-time.After(time.Second):
		test.Fatal("queued launch did not block before semaphore acquisition")
	}
	manager.mu.Lock()
	jobID := manager.active[target.key()].write.snapshot().ID
	manager.mu.Unlock()
	if _, err := manager.cancelQueuedJob(target.key(), jobID); err != nil {
		test.Fatal(err)
	}
	waitForNoActiveJobs(test, manager, target.key())
	drainCtx, stopDrain := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stopDrain()
	blockedErr := manager.Drain(drainCtx)
	release()
	finishCtx, stopFinish := context.WithTimeout(context.Background(), time.Second)
	defer stopFinish()
	if err := manager.Drain(finishCtx); err != nil {
		test.Fatal(err)
	}
	if !errors.Is(blockedErr, context.DeadlineExceeded) {
		test.Fatalf("Drain returned before blocked launched job finalized: %v", blockedErr)
	}
	if len(manager.semaphore) != 0 {
		test.Fatal("drained launch retained semaphore slot")
	}
	runner.mu.Lock()
	runs := runner.runs
	runner.mu.Unlock()
	if runs != 0 {
		test.Fatalf("cancelled launch called runner: %d", runs)
	}
}

func TestJobManagerDrainWaitsForQueuedCancellationFinalization(test *testing.T) {
	messenger := &blockingHealthMessenger{match: "This job was cancelled.", entered: make(chan struct{}), release: make(chan struct{})}
	manager := newHealthManager(test, 1, &fakeJobRunner{}, messenger)
	target := LoopTarget{Workspace: test.TempDir()}.normalized()
	jobCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	active := &activeJob{
		record: JobRecord{ID: "synthetic-queued", State: JobStateQueued, StatusMessageID: "synthetic-progress"},
		ctx:    jobCtx, cancel: cancel,
	}
	manager.mu.Lock()
	manager.active[target.key()] = &targetActiveJobs{queuedWrites: []*activeJob{active}}
	manager.mu.Unlock()
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(messenger.release) }) }
	defer release()
	cancelled := make(chan error, 1)
	go func() {
		_, err := manager.cancelQueuedJob(target.key(), "synthetic-queued")
		cancelled <- err
	}()
	select {
	case <-messenger.entered:
	case <-time.After(time.Second):
		test.Fatal("queued cancellation did not block in finalization")
	}
	waitForNoActiveJobs(test, manager, target.key())
	drainCtx, stopDrain := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stopDrain()
	blockedErr := manager.Drain(drainCtx)
	release()
	if err := <-cancelled; err != nil {
		test.Fatal(err)
	}
	finishCtx, stopFinish := context.WithTimeout(context.Background(), time.Second)
	defer stopFinish()
	if err := manager.Drain(finishCtx); err != nil {
		test.Fatal(err)
	}
	if !errors.Is(blockedErr, context.DeadlineExceeded) {
		test.Fatalf("Drain returned before queued cancellation finalized: %v", blockedErr)
	}
	if jobCtx.Err() == nil || len(manager.semaphore) != 0 {
		test.Fatal("cancellation finalization leaked context or semaphore slot")
	}
}
