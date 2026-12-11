package routing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
)

func TestDrainAcknowledgedWaitsForFinalization(test *testing.T) {
	job := &activeJob{record: JobRecord{StatusMessageID: "card", State: JobStateRunning}, launched: true}
	manager := &JobManager{active: map[string]*targetActiveJobs{"target": {write: job}}}
	ctx, cancel := context.WithTimeout(test.Context(), 20*time.Millisecond)
	defer cancel()
	if err := manager.DrainAcknowledged(ctx); err != context.DeadlineExceeded {
		test.Fatalf("acknowledged job did not retain drain ownership: %v", err)
	}
	manager.mu.Lock()
	delete(manager.active, "target")
	manager.mu.Unlock()
	job.mu.Lock()
	job.finished = true
	job.mu.Unlock()
	if err := manager.DrainAcknowledged(test.Context()); err != nil {
		test.Fatal(err)
	}
}

func TestDrainAcknowledgedRetainsDetachedJob(test *testing.T) {
	job := &activeJob{record: JobRecord{StatusMessageID: "card", State: JobStateRunning}, launched: true}
	manager := &JobManager{active: map[string]*targetActiveJobs{"target": {write: job}}}
	manager.BeginDrain()
	done := make(chan error, 1)
	go func() { done <- manager.DrainAcknowledged(test.Context()) }()
	for !manager.SnapshotHealth().Draining {
		select {
		case <-test.Context().Done():
			test.Fatal("drain did not start")
		case <-time.After(time.Millisecond):
		}
	}
	manager.mu.Lock()
	delete(manager.active, "target")
	manager.mu.Unlock()
	select {
	case <-done:
		test.Fatal("drain lost detached job ownership")
	default:
	}
	job.mu.Lock()
	job.finished = true
	job.mu.Unlock()
	if err := <-done; err != nil {
		test.Fatal(err)
	}
}

func TestDrainAcknowledgedCompletesAfterQueuedRollback(test *testing.T) {
	manager, err := NewJobManager(test.TempDir()+"/jobs.json", config.JobsConfig{MaxConcurrent: 1}, nil, nil, func(LoopTarget) (JobRunner, error) { return nil, errors.New("unused synthetic resolver") })
	if err != nil {
		test.Fatal(err)
	}
	job := &activeJob{record: JobRecord{ID: "failed", StatusMessageID: "card", State: JobStateQueued}}
	manager.active["target"] = &targetActiveJobs{queuedWrites: []*activeJob{job}}
	manager.BeginDrain()
	cause := errors.New("synthetic queue save failure")
	if err := manager.rollbackQueuedSubmission("target", job, cause); err != cause {
		test.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(test.Context(), time.Second)
	defer cancel()
	if err := manager.DrainAcknowledged(ctx); err != nil {
		test.Fatalf("rolled-back acknowledged job stranded drain: %v", err)
	}
}
