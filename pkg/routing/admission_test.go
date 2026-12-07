package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"net/http"
	"net/http/httptest"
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
