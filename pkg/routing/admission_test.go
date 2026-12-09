package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestAdmissionRejectsMissingSenderBeforeDispatch(t *testing.T) {
	var cfg config.JobsConfig
	json.Unmarshal([]byte(`{"max_concurrent":2,"max_queued":8,"max_queued_per_user":2}`), &cfg)
	jm, err := NewJobManager(filepathJoin(t.TempDir(), "jobs.json"), cfg, nil, &fakeProgressMessenger{}, func(LoopTarget) (JobRunner, error) { return &fakeJobRunner{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := NewDispatcher(nil, nil, nil)
	d.SetJobManager(jm)
	err = d.enqueueDispatch(ctx, dispatchTask{target: LoopTarget{Workspace: t.TempDir()}, msg: bus.InboundMessage{Channel: "discord", Content: "work"}})
	if err == nil {
		t.Fatal("missing sender admitted before staging")
	}
	if len(d.lanes) != 0 {
		t.Fatal("rejected request created lane")
	}
}
func TestAdmissionRejectsExplicitNonpositiveLimits(t *testing.T) {
	for _, raw := range []string{`{"max_queued":0}`, `{"max_queued_per_user":-1}`} {
		var cfg config.JobsConfig
		json.Unmarshal([]byte(raw), &cfg)
		_, err := NewJobManager(filepathJoin(t.TempDir(), "jobs.json"), cfg, nil, nil, func(LoopTarget) (JobRunner, error) { return &fakeJobRunner{}, nil })
		if err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestAdmissionRecoveredQueuesBoundUsersAndGlobal(t *testing.T) {
	var cfg config.JobsConfig
	json.Unmarshal([]byte(`{"max_concurrent":2,"max_queued":8,"max_queued_per_user":2}`), &cfg)
	path := filepathJoin(t.TempDir(), "jobs.json")
	makeManager := func() *JobManager {
		jm, err := NewJobManager(path, cfg, nil, &fakeProgressMessenger{}, func(LoopTarget) (JobRunner, error) { return &fakeJobRunner{}, nil })
		if err != nil {
			t.Fatal(err)
		}
		return jm
	}
	jm := makeManager()
	target := LoopTarget{Workspace: t.TempDir()}.normalized()
	for _, id := range []string{"saved-1", "saved-2"} {
		err := jm.store.Save(JobRecord{ID: id, ShortID: id, State: JobStateQueued, Class: JobClassWrite, Workspace: target.Workspace, TargetKey: target.key(), Runtime: target.Runtime, Message: bus.InboundMessage{Channel: "discord", ChatID: "room", SessionKey: "discord:room", SenderID: "alice", Content: "saved"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	jm = makeManager()
	msg := bus.InboundMessage{Channel: "discord", ChatID: "room", SenderID: "alice", Content: "more"}
	if err := jm.Submit(context.Background(), target, msg); err != ErrQueueFull {
		t.Fatalf("per-user: %v", err)
	}
	records, _ := jm.store.All()
	if len(records) != 2 {
		t.Fatal("recovered records lost")
	}
	limit := 2
	cfg.MaxQueued = &limit
	jm = makeManager()
	msg.SenderID = "bob"
	if err := jm.Submit(context.Background(), LoopTarget{Workspace: t.TempDir()}, msg); err != ErrQueueFull {
		t.Fatalf("global across targets: %v", err)
	}
	limit = 8
	cfg.MaxQueued = &limit
	jm = makeManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner := &fakeJobRunner{started: make(chan struct{}), block: make(chan struct{})}
	jm.resolve = func(LoopTarget) (JobRunner, error) { return runner, nil }
	other := LoopTarget{Workspace: t.TempDir()}
	if err := jm.Submit(ctx, other, msg); err != nil {
		t.Fatalf("other user fairness: %v", err)
	}
	<-runner.started
	cancel()
	waitForNoActiveJobs(t, jm, other.key())
}

func TestAdmissionBoundsStagingAcrossTargetsAndAcceptsControl(t *testing.T) {
	var cfg config.JobsConfig
	json.Unmarshal([]byte(`{"max_concurrent":2,"max_queued":8,"max_queued_per_user":2}`), &cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{}, 20)
	defer func() { cancel() }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { entered <- struct{}{}; <-r.Context().Done() }))
	defer func() { cancel(); server.Close() }()
	jm, err := NewJobManager(filepathJoin(t.TempDir(), "jobs.json"), cfg, nil, &fakeProgressMessenger{}, func(LoopTarget) (JobRunner, error) { return &fakeJobRunner{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	mb := bus.NewMessageBus()
	defer mb.Close()
	jm.bus = mb
	d := NewDispatcher(nil, nil, nil)
	d.SetJobManager(jm)
	targets := make([]LoopTarget, 10)
	for index := 0; index < 10; index++ {
		targets[index] = LoopTarget{Workspace: t.TempDir()}
		msg := bus.InboundMessage{Channel: "discord", ChatID: "room", SenderID: fmt.Sprintf("user-%d", index), Content: "work", Media: []string{server.URL + "/file.txt"}}
		if err := d.enqueueDispatch(ctx, dispatchTask{target: targets[index], msg: msg}); err != nil {
			t.Fatalf("submit %d: %v", index, err)
		}
		if index < 2 {
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("staging not started")
			}
		}
	}
	if err := d.enqueueDispatch(ctx, dispatchTask{target: LoopTarget{Workspace: t.TempDir()}, msg: bus.InboundMessage{Channel: "discord", SenderID: "overflow", Content: "more"}}); err != ErrQueueFull {
		t.Fatalf("overflow: %v", err)
	}
	select {
	case <-entered:
		t.Fatal("staging exceeded concurrency")
	default:
	}
	if len(d.lanes) != 0 {
		t.Fatal("pilot created dispatch lanes")
	}
	for _, content := range []string{"status", "cancel"} {
		if err := jm.Submit(ctx, targets[2], bus.InboundMessage{Channel: "discord", ChatID: "room", SenderID: "user-2", Content: content, Metadata: map[string]string{"has_direct_mention": "true"}}); err != nil {
			t.Fatalf("control %s: %v", content, err)
		}
	}
	cancel()
	for _, target := range targets {
		waitForNoActiveJobs(t, jm, target.key())
	}
}

func TestAdmissionRecoveryDrainsWithoutSubmissions(t *testing.T) {
	for _, count := range []int{2, 4} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			limit := 2
			cfg := config.JobsConfig{MaxConcurrent: 1, MaxQueued: &limit, MaxQueuedPerUser: &limit}
			path := filepathJoin(t.TempDir(), "jobs.json")
			store, err := newJobStore(path)
			if err != nil {
				t.Fatal(err)
			}
			target := LoopTarget{Workspace: t.TempDir()}.normalized()
			for index := 0; index < count; index++ {
				if err := store.Save(JobRecord{ID: fmt.Sprint(index), State: JobStateQueued, Class: JobClassWrite, Workspace: target.Workspace, TargetKey: target.key(), Runtime: target.Runtime, Message: bus.InboundMessage{Channel: "discord", ChatID: "room", SessionKey: "discord:room", SenderID: "alice", Content: "saved"}}); err != nil {
					t.Fatal(err)
				}
			}
			runner := &fakeJobRunner{}
			jm, err := NewJobManager(path, cfg, nil, &fakeProgressMessenger{}, func(LoopTarget) (JobRunner, error) { return runner, nil })
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			jm.Start(ctx)
			waitForNoActiveJobs(t, jm, target.key())
			runner.mu.Lock()
			runs := runner.runs
			runner.mu.Unlock()
			if runs != count {
				t.Fatalf("recovered runs=%d want %d", runs, count)
			}
			if err := jm.Submit(ctx, target, bus.InboundMessage{Channel: "discord", ChatID: "room", SenderID: "alice", Content: "new"}); err != nil {
				t.Fatal(err)
			}
			waitForNoActiveJobs(t, jm, target.key())
		})
	}
}

type recoveryAcceptanceRunner struct {
	mu       sync.Mutex
	started  chan bus.InboundMessage
	release  chan struct{}
	messages []bus.InboundMessage
	running  int
	peak     int
}

func (runner *recoveryAcceptanceRunner) HandleInbound(context.Context, bus.InboundMessage) {}

func (runner *recoveryAcceptanceRunner) RunJob(ctx context.Context, message bus.InboundMessage, _ func(string, string)) (string, error) {
	runner.mu.Lock()
	runner.messages = append(runner.messages, message)
	runner.running++
	if runner.running > runner.peak {
		runner.peak = runner.running
	}
	runner.mu.Unlock()
	defer func() {
		runner.mu.Lock()
		runner.running--
		runner.mu.Unlock()
	}()
	runner.started <- message
	select {
	case <-runner.release:
		return "done", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestAdmissionRecoveryMultipleTargetsWithStartupCancellation(test *testing.T) {
	for _, scenario := range []string{"drain", "cancel_waiting", "cancelled_start"} {
		test.Run(scenario, func(test *testing.T) {
			limit := 2
			cfg := config.JobsConfig{MaxConcurrent: 1, MaxQueued: &limit, MaxQueuedPerUser: &limit}
			storePath := filepathJoin(test.TempDir(), "jobs.json")
			store, err := newJobStore(storePath)
			if err != nil {
				test.Fatal(err)
			}
			targets := make([]LoopTarget, 3)
			originals := make(map[string]JobRecord)
			for targetIndex := range targets {
				targets[targetIndex] = LoopTarget{Workspace: test.TempDir()}.normalized()
				for jobIndex := 0; jobIndex < 4; jobIndex++ {
					jobID := fmt.Sprintf("saved-%d-%d", targetIndex, jobIndex)
					record := JobRecord{
						ID: jobID, ShortID: fmt.Sprintf("%05d", targetIndex*4+jobIndex),
						State: JobStateQueued, Class: JobClassWrite, Phase: "queued",
						Channel: "discord", ChatID: "room", Workspace: targets[targetIndex].Workspace,
						TargetKey: targets[targetIndex].key(), Runtime: targets[targetIndex].Runtime,
						StartedAt: int64(jobIndex + 1), StatusMessageID: "card-" + jobID,
						Message: bus.InboundMessage{Channel: "discord", ChatID: "room", SessionKey: "discord:room", SenderID: "alice", Content: jobID, Metadata: map[string]string{"message_id": jobID}},
					}
					originals[jobID] = record
					if err := store.Save(record); err != nil {
						test.Fatal(err)
					}
				}
			}
			runner := &recoveryAcceptanceRunner{started: make(chan bus.InboundMessage, len(originals)), release: make(chan struct{})}
			manager, err := NewJobManager(storePath, cfg, nil, nil, func(LoopTarget) (JobRunner, error) { return runner, nil })
			if err != nil {
				test.Fatal(err)
			}
			var preparationMu sync.Mutex
			var prepared []string
			manager.SetInboundPreparer(func(_ context.Context, message *bus.InboundMessage) error {
				preparationMu.Lock()
				defer preparationMu.Unlock()
				prepared = append(prepared, message.Content)
				return nil
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if scenario == "cancelled_start" {
				cancel()
			}
			manager.Start(ctx)
			manager.Start(ctx)
			firstID := ""
			if scenario != "cancelled_start" {
				select {
				case message := <-runner.started:
					firstID = message.Content
				case <-time.After(2 * time.Second):
					test.Fatal("recovery never started a runner")
				}
				manager.mu.Lock()
				activeTargets := len(manager.active)
				promoted, waiting := 0, 0
				for _, activeSet := range manager.active {
					if activeSet.write != nil {
						promoted++
					}
					waiting += len(activeSet.queuedWrites)
				}
				manager.mu.Unlock()
				if activeTargets != 3 || promoted != 3 || waiting != 9 || len(manager.semaphore) != 1 {
					test.Fatalf("recovery did not contend across targets: targets=%d promoted=%d waiting=%d semaphore=%d", activeTargets, promoted, waiting, len(manager.semaphore))
				}
				runner.mu.Lock()
				runs := len(runner.messages)
				runner.mu.Unlock()
				if runs != 1 {
					test.Fatalf("semaphore allowed %d blocked runners", runs)
				}
			}
			if scenario == "drain" {
				close(runner.release)
			} else {
				cancel()
			}
			for _, target := range targets {
				waitForNoActiveJobs(test, manager, target.key())
			}
			manager.mu.Lock()
			remainingTargets := len(manager.active)
			manager.mu.Unlock()
			if remainingTargets != 0 || len(manager.semaphore) != 0 {
				test.Fatalf("stranded active targets=%d semaphore=%d", remainingTargets, len(manager.semaphore))
			}
			runner.mu.Lock()
			messages := append([]bus.InboundMessage(nil), runner.messages...)
			peak := runner.peak
			runner.mu.Unlock()
			wantRuns := len(originals)
			if scenario == "cancel_waiting" {
				wantRuns = 1
			} else if scenario == "cancelled_start" {
				wantRuns = 0
			}
			if len(messages) != wantRuns {
				test.Errorf("recovered runner calls=%d want %d; waiting jobs ran after startup cancellation: %+v", len(messages), wantRuns, messages)
			}
			if peak > 1 {
				test.Errorf("recovery exceeded semaphore concurrency: %d", peak)
			}
			preparationMu.Lock()
			preparationCount := len(prepared)
			preparationMu.Unlock()
			if preparationCount != wantRuns {
				test.Errorf("preparation calls=%d want %d", preparationCount, wantRuns)
			}
			seen := make(map[string]bool)
			lastByTarget := make(map[string]int64)
			for _, message := range messages {
				original, exists := originals[message.Content]
				if !exists || seen[message.Content] || !reflect.DeepEqual(message, original.Message) {
					test.Errorf("recovery duplicated or changed inbound identity: %+v", message)
				}
				if original.StartedAt <= lastByTarget[original.TargetKey] {
					test.Errorf("recovery violated per-target FIFO for %s", original.ID)
				}
				lastByTarget[original.TargetKey] = original.StartedAt
				seen[message.Content] = true
			}
			reloaded, err := newJobStore(storePath)
			if err != nil {
				test.Fatal(err)
			}
			records, err := reloaded.All()
			if err != nil {
				test.Fatal(err)
			}
			if len(records) != len(originals) {
				test.Fatalf("persisted recovery records=%d want %d", len(records), len(originals))
			}
			for _, record := range records {
				original, exists := originals[record.ID]
				if !exists || record.ShortID != original.ShortID || record.StatusMessageID != original.StatusMessageID || record.TargetKey != original.TargetKey || record.StartedAt != original.StartedAt || !reflect.DeepEqual(record.Message, original.Message) {
					test.Errorf("persisted queue identity changed: %+v", record)
				}
				wantState := JobStateDone
				if scenario != "drain" {
					wantState = JobStateCancelled
				}
				if record.State != wantState {
					test.Errorf("persisted %s state=%s want %s", record.ID, record.State, wantState)
				}
				if scenario != "drain" && record.ID != firstID && record.Detail != "Cancelled before start" {
					test.Errorf("waiting job %s crossed start boundary: %s", record.ID, record.Detail)
				}
			}
		})
	}
}
