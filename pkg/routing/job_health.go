package routing

import (
	"context"
	"errors"
	"strings"
	"time"
)

var ErrDraining = errors.New("background jobs are draining; retry after the gateway restarts")

type JobHealth struct {
	Queued            int
	Running           int
	OldestQueuedAge   time.Duration
	OldestProgressAge time.Duration
	Draining          bool
}

func (job *activeJob) markProgress() {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.lastProgressAt = time.Now()
}

func (manager *JobManager) SnapshotHealth() JobHealth {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	now := time.Now()
	health := JobHealth{Draining: manager.draining}
	for _, activeSet := range manager.active {
		for _, job := range activeSet.snapshotAll() {
			if job == nil {
				continue
			}
			job.mu.RLock()
			switch job.record.State {
			case JobStateQueued:
				health.Queued++
				if job.record.StartedAt > 0 {
					if age := now.Sub(time.UnixMilli(job.record.StartedAt)); age > health.OldestQueuedAge {
						health.OldestQueuedAge = age
					}
				}
			case JobStateRunning:
				health.Running++
				if !job.lastProgressAt.IsZero() {
					if age := now.Sub(job.lastProgressAt); age > health.OldestProgressAge {
						health.OldestProgressAge = age
					}
				}
			}
			job.mu.RUnlock()
		}
	}
	return health
}

func (manager *JobManager) BeginDrain() {
	manager.mu.Lock()
	if !manager.draining {
		for _, activeSet := range manager.active {
			for _, job := range activeSet.snapshotAll() {
				if job != nil && strings.TrimSpace(job.snapshot().StatusMessageID) != "" {
					manager.acknowledgedDrain = append(manager.acknowledgedDrain, job)
				}
			}
		}
	}
	manager.draining = true
	manager.mu.Unlock()
}

func (manager *JobManager) Drain(ctx context.Context) error {
	manager.BeginDrain()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		manager.mu.Lock()
		empty := len(manager.active) == 0 && manager.inFlight == 0
		manager.mu.Unlock()
		if empty {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (manager *JobManager) DrainAcknowledged(ctx context.Context) error {
	manager.BeginDrain()
	manager.mu.Lock()
	pending := append([]*activeJob(nil), manager.acknowledgedDrain...)
	manager.mu.Unlock()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for len(pending) > 0 {
		remaining := pending[:0]
		for _, job := range pending {
			job.mu.RLock()
			finished := job.finished
			job.mu.RUnlock()
			if !finished {
				remaining = append(remaining, job)
			}
		}
		pending = remaining
		if len(pending) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

func (manager *JobManager) finishInFlight() {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	manager.inFlight--
}
