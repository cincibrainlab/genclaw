package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/routing"
)

func TestWatchdogDeduplicatesAndRecovers(test *testing.T) {
	state := &gatewayWatchdogState{}
	now := time.Now()
	var messages []string
	send := func(_ context.Context, message string) error { messages = append(messages, message); return nil }
	state.poll(test.Context(), now, "healthy", time.Second, send)
	state.poll(test.Context(), now, "job-stalled", time.Second, send)
	state.poll(test.Context(), now.Add(2*time.Second), "job-stalled", time.Second, send)
	state.poll(test.Context(), now.Add(3*time.Second), "healthy", time.Second, send)
	if len(messages) != 2 || !strings.Contains(messages[0], "alert:") || !strings.Contains(messages[1], "recovery:") {
		test.Fatalf("unexpected transitions: %v", messages)
	}
}

func TestWatchdogFailedDeliveryIsRateLimited(test *testing.T) {
	state := &gatewayWatchdogState{}
	now := time.Now()
	calls := 0
	send := func(context.Context, string) error { calls++; return errors.New("PRIVATE_ERROR") }
	state.poll(test.Context(), now, "job-stalled", time.Minute, send)
	state.poll(test.Context(), now.Add(time.Second), "job-stalled", time.Minute, send)
	if calls != 1 || state.delivered != "" {
		test.Fatal("failed delivery flooded or was recorded as delivered")
	}
}

func TestWatchdogConditions(test *testing.T) {
	now := time.Now()
	snapshot := gatewayHealthSnapshot{Version: 1, Timestamp: now, Dependencies: map[string]gatewayDependencyHealth{}, Jobs: routing.JobHealth{Running: 1, OldestProgressAge: time.Minute}}
	if condition := watchdogCondition(snapshot, nil, now, time.Minute, time.Minute); condition != "job-stalled" {
		test.Fatal(condition)
	}
	snapshot.Jobs.Draining = true
	if condition := watchdogCondition(snapshot, nil, now, time.Minute, time.Minute); condition != "draining" {
		test.Fatal(condition)
	}
	if condition := watchdogCondition(snapshot, nil, now.Add(2*time.Minute), time.Minute, time.Minute); condition != "health-unavailable" {
		test.Fatal(condition)
	}
}

func TestWatchdogDoesNotOverlapBlockedSends(test *testing.T) {
	path := test.TempDir() + "/config.json"
	health := &config.GatewayHealthConfig{Heartbeat: "1ms", StaleAfter: "1s", RequiredDependencies: []string{"scheduler"}}
	settings := &config.GatewayWatchdogConfig{ChatID: "123", Interval: "1ms", StallAfter: "1s", SendTimeout: "1ms", Cooldown: "1ms"}
	started := make(chan struct{}, 10)
	release := make(chan struct{})
	defer close(release)
	stop, err := startGatewayWatchdog(test.Context(), path, settings, health, func(context.Context, string) error {
		started <- struct{}{}
		<-release
		return nil
	})
	if err != nil {
		test.Fatal(err)
	}
	defer stop()
	select {
	case <-started:
	case <-time.After(time.Second):
		test.Fatal("watchdog did not detect unavailable snapshot independently")
	}
	time.Sleep(20 * time.Millisecond)
	if len(started) != 0 {
		test.Fatal("blocked delivery spawned overlapping senders")
	}
}

func TestWatchdogRecoversAfterLateSuccessfulSend(test *testing.T) {
	path := test.TempDir() + "/config.json"
	health := &config.GatewayHealthConfig{Heartbeat: "1ms", StaleAfter: "1h", RequiredDependencies: []string{"scheduler"}}
	settings := &config.GatewayWatchdogConfig{ChatID: "123", Interval: "1ms", StallAfter: "1s", SendTimeout: "1ms", Cooldown: "1ms"}
	messages := make(chan string, 10)
	release := make(chan struct{})
	stop, err := startGatewayWatchdog(test.Context(), path, settings, health, func(_ context.Context, message string) error {
		messages <- message
		if strings.Contains(message, "alert:") {
			<-release
		}
		return nil
	})
	if err != nil {
		test.Fatal(err)
	}
	defer stop()
	select {
	case <-messages:
	case <-time.After(time.Second):
		test.Fatal("missing initial alert")
	}
	time.Sleep(10 * time.Millisecond)
	snapshot := gatewayHealthSnapshot{Version: 1, Timestamp: time.Now(), Dependencies: map[string]gatewayDependencyHealth{}}
	if err := writeGatewayHealthSnapshot(gatewayHealthSnapshotPath(path), snapshot); err != nil {
		close(release)
		test.Fatal(err)
	}
	close(release)
	select {
	case message := <-messages:
		if !strings.Contains(message, "recovery:") {
			test.Fatal(message)
		}
	case <-time.After(time.Second):
		test.Fatal("late delivered alert did not receive recovery")
	}
}
