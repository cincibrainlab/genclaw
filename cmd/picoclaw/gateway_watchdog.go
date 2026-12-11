package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
)

type gatewayWatchdogState struct {
	delivered   string
	lastAttempt time.Time
}

func watchdogCondition(snapshot gatewayHealthSnapshot, failure error, now time.Time, stale, stall time.Duration) string {
	if failure != nil || !validGatewayHealthSnapshot(snapshot) || snapshot.Timestamp.After(now) || now.Sub(snapshot.Timestamp) > stale {
		return "health-unavailable"
	}
	if snapshot.Jobs.Draining {
		return "draining"
	}
	if snapshot.Jobs.Running > 0 && snapshot.Jobs.OldestProgressAge >= stall {
		return "job-stalled"
	}
	return "healthy"
}

func watchdogMessage(condition string) string {
	switch condition {
	case "health-unavailable":
		return "GenClaw alert: gateway health evidence is unavailable or stale. Check local health and logs."
	case "job-stalled":
		return "GenClaw alert: a running job has not reported progress within the configured threshold. Check job status; no automatic retry was started."
	case "healthy":
		return "GenClaw recovery: gateway health evidence is fresh and no running job exceeds the configured progress threshold."
	default:
		return ""
	}
}

func (state *gatewayWatchdogState) poll(ctx context.Context, now time.Time, condition string, cooldown time.Duration, send func(context.Context, string) error) {
	if condition == "draining" || condition == state.delivered || (state.delivered == "" && condition == "healthy") {
		return
	}
	if !state.lastAttempt.IsZero() && now.Sub(state.lastAttempt) < cooldown {
		return
	}
	state.lastAttempt = now
	if err := send(ctx, watchdogMessage(condition)); err == nil {
		state.delivered = condition
	} else {
		logger.WarnC("watchdog", "Operational alert delivery incomplete; check configured destination and connectivity")
	}
}

func startGatewayWatchdog(parent context.Context, configPath string, settings *config.GatewayWatchdogConfig, health *config.GatewayHealthConfig, send func(context.Context, string) error) (func(), error) {
	if settings == nil {
		return func() {}, nil
	}
	if config.ValidateGatewayWatchdogConfig(settings, health) != nil || send == nil {
		return nil, errors.New("gateway watchdog unavailable")
	}
	interval, _ := time.ParseDuration(settings.Interval)
	stall, _ := time.ParseDuration(settings.StallAfter)
	timeout, _ := time.ParseDuration(settings.SendTimeout)
	cooldown, _ := time.ParseDuration(settings.Cooldown)
	stale, _ := time.ParseDuration(health.StaleAfter)
	ctx, cancel := context.WithCancel(parent)
	var senderMu sync.Mutex
	busy := false
	completed := make(chan string, 1)
	boundedSend := func(ctx context.Context, message string) error {
		senderMu.Lock()
		if busy {
			senderMu.Unlock()
			return errors.New("alert delivery pending")
		}
		busy = true
		senderMu.Unlock()
		attempt, stop := context.WithTimeout(ctx, timeout)
		defer stop()
		result := make(chan error, 1)
		go func() {
			err := send(attempt, message)
			if err == nil {
				select {
				case completed <- message:
				case <-parent.Done():
				case <-ctx.Done():
				}
			}
			senderMu.Lock()
			busy = false
			senderMu.Unlock()
			result <- err
		}()
		select {
		case err := <-result:
			return err
		case <-attempt.Done():
			return attempt.Err()
		}
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		state := &gatewayWatchdogState{}
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				select {
				case message := <-completed:
					for _, condition := range []string{"health-unavailable", "job-stalled", "healthy"} {
						if message == watchdogMessage(condition) {
							state.delivered = condition
						}
					}
				default:
				}
				snapshot, err := readGatewayHealthSnapshot(gatewayHealthSnapshotPath(configPath))
				now := time.Now()
				state.poll(ctx, now, watchdogCondition(snapshot, err, now, stale, stall), cooldown, boundedSend)
			}
		}
	}()
	return cancel, nil
}
