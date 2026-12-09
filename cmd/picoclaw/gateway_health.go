package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/routing"
)

type gatewayDependencyHealth string

const (
	gatewayDependencyUnknown   gatewayDependencyHealth = "unknown"
	gatewayDependencyHealthy   gatewayDependencyHealth = "healthy"
	gatewayDependencyUnhealthy gatewayDependencyHealth = "unhealthy"
)

var errGatewayHealthUnavailable = errors.New("gateway health unavailable")

type gatewayHealthSnapshot struct {
	Version      int                                `json:"version"`
	Timestamp    time.Time                          `json:"timestamp"`
	Jobs         routing.JobHealth                  `json:"jobs"`
	Dependencies map[string]gatewayDependencyHealth `json:"dependencies"`
}

type gatewayHealthSource interface {
	SnapshotHealth() (routing.JobHealth, map[string]gatewayDependencyHealth)
}

type liveGatewayHealthSource struct {
	jobs     *routing.JobManager
	channels config.ChannelsConfig
}

func (source liveGatewayHealthSource) SnapshotHealth() (routing.JobHealth, map[string]gatewayDependencyHealth) {
	jobs := routing.JobHealth{}
	dependencies := map[string]gatewayDependencyHealth{"provider": gatewayDependencyUnknown, "scheduler": gatewayDependencyUnknown}
	if source.jobs != nil {
		jobs = source.jobs.SnapshotHealth()
		dependencies["scheduler"] = gatewayDependencyHealthy
	}
	for label, enabled := range map[string]bool{
		"channel.whatsapp": source.channels.WhatsApp.Enabled,
		"channel.telegram": source.channels.Telegram.Enabled,
		"channel.feishu":   source.channels.Feishu.Enabled,
		"channel.discord":  source.channels.Discord.Enabled,
		"channel.email":    source.channels.Email.Enabled,
		"channel.maixcam":  source.channels.MaixCam.Enabled,
		"channel.qq":       source.channels.QQ.Enabled,
		"channel.dingtalk": source.channels.DingTalk.Enabled,
		"channel.slack":    source.channels.Slack.Enabled,
		"channel.line":     source.channels.LINE.Enabled,
	} {
		if enabled {
			dependencies[label] = gatewayDependencyUnknown
		}
	}
	return jobs, dependencies
}

func isGatewayHealthCommand(args []string) bool {
	return len(args) > 0 && strings.EqualFold(strings.TrimSpace(args[0]), "health")
}

func gatewayHealthSnapshotPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "health", "gateway.json")
}

func privateGatewayHealthEntry(path string, directory bool) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, errGatewayHealthUnavailable
	}
	mode := os.FileMode(0600)
	if directory {
		mode = 0700
	}
	owner, supported := info.Sys().(*syscall.Stat_t)
	if !supported || int(owner.Uid) != os.Geteuid() || info.Mode().Perm() != mode || info.IsDir() != directory || (!directory && !info.Mode().IsRegular()) || info.Mode()&os.ModeSymlink != 0 {
		return nil, errGatewayHealthUnavailable
	}
	return info, nil
}

func writeGatewayHealthSnapshot(path string, snapshot gatewayHealthSnapshot) error {
	return writeGatewayHealthSnapshotContext(context.Background(), path, snapshot, nil)
}

func writeGatewayHealthSnapshotContext(ctx context.Context, path string, snapshot gatewayHealthSnapshot, beforeCommit func()) error {
	directory := filepath.Dir(path)
	if err := os.Mkdir(directory, 0700); err != nil && !os.IsExist(err) {
		return errGatewayHealthUnavailable
	}
	if _, err := privateGatewayHealthEntry(directory, true); err != nil {
		return err
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return errGatewayHealthUnavailable
	}
	temporary, err := os.CreateTemp(directory, ".gateway-*")
	if err != nil {
		return errGatewayHealthUnavailable
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	if err := temporary.Chmod(0600); err != nil {
		return errGatewayHealthUnavailable
	}
	if _, err := temporary.Write(data); err != nil {
		return errGatewayHealthUnavailable
	}
	if err := temporary.Sync(); err != nil {
		return errGatewayHealthUnavailable
	}
	if err := temporary.Close(); err != nil {
		return errGatewayHealthUnavailable
	}
	if beforeCommit != nil {
		beforeCommit()
	}
	if ctx.Err() != nil {
		return errGatewayHealthUnavailable
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return errGatewayHealthUnavailable
	}
	return nil
}

func readGatewayHealthSnapshot(path string) (gatewayHealthSnapshot, error) {
	snapshot := gatewayHealthSnapshot{}
	if _, err := privateGatewayHealthEntry(filepath.Dir(path), true); err != nil {
		return snapshot, err
	}
	info, err := privateGatewayHealthEntry(path, false)
	if err != nil || info.Size() > 16384 {
		return snapshot, errGatewayHealthUnavailable
	}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return snapshot, errGatewayHealthUnavailable
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil || !os.SameFile(info, openedInfo) {
		return snapshot, errGatewayHealthUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(file, 16385))
	if err != nil || len(data) > 16384 {
		return snapshot, errGatewayHealthUnavailable
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return snapshot, errGatewayHealthUnavailable
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return snapshot, errGatewayHealthUnavailable
	}
	var required struct {
		Version      *int                        `json:"version"`
		Timestamp    *time.Time                  `json:"timestamp"`
		Dependencies *map[string]json.RawMessage `json:"dependencies"`
		Jobs         *struct {
			Queued            *int
			Running           *int
			OldestQueuedAge   *time.Duration
			OldestProgressAge *time.Duration
			Draining          *bool
		} `json:"jobs"`
	}
	if err := json.Unmarshal(data, &required); err != nil || required.Version == nil || required.Timestamp == nil || required.Dependencies == nil || required.Jobs == nil {
		return snapshot, errGatewayHealthUnavailable
	}
	if required.Jobs.Queued == nil || required.Jobs.Running == nil || required.Jobs.OldestQueuedAge == nil || required.Jobs.OldestProgressAge == nil || required.Jobs.Draining == nil {
		return snapshot, errGatewayHealthUnavailable
	}
	return snapshot, nil
}

func validGatewayHealthSnapshot(snapshot gatewayHealthSnapshot) bool {
	if snapshot.Version != 1 || snapshot.Timestamp.IsZero() || snapshot.Dependencies == nil || snapshot.Jobs.Queued < 0 || snapshot.Jobs.Running < 0 || snapshot.Jobs.OldestQueuedAge < 0 || snapshot.Jobs.OldestProgressAge < 0 {
		return false
	}
	for label, status := range snapshot.Dependencies {
		if !config.SupportedHealthDependency(label) || !validGatewayDependencyHealth(status) {
			return false
		}
	}
	return true
}

func validGatewayDependencyHealth(status gatewayDependencyHealth) bool {
	return status == gatewayDependencyUnknown || status == gatewayDependencyHealthy || status == gatewayDependencyUnhealthy
}

func runGatewayHealth(configPath string, now time.Time, output io.Writer) int {
	return runGatewayHealthWithClock(configPath, func() time.Time { return now }, output)
}

func runGatewayHealthWithClock(configPath string, clock func() time.Time, output io.Writer) int {
	fail := func() int {
		fmt.Fprintln(output, "gateway health: unavailable")
		return 1
	}
	cfg, err := config.LoadConfig(configPath)
	if err != nil || cfg.Gateway.Health == nil {
		return fail()
	}
	snapshot, err := readGatewayHealthSnapshot(gatewayHealthSnapshotPath(configPath))
	if err != nil || !validGatewayHealthSnapshot(snapshot) {
		return fail()
	}
	stale, err := time.ParseDuration(cfg.Gateway.Health.StaleAfter)
	now := clock()
	if err != nil || snapshot.Timestamp.After(now) || now.Sub(snapshot.Timestamp) > stale {
		return fail()
	}
	if snapshot.Jobs.Draining {
		fmt.Fprintln(output, "gateway health: snapshot=fresh; state=draining")
		return 1
	}
	for _, label := range cfg.Gateway.Health.RequiredDependencies {
		if snapshot.Dependencies[label] != gatewayDependencyHealthy {
			fmt.Fprintln(output, "gateway health: snapshot=fresh; required-dependencies=unavailable")
			return 1
		}
	}
	if len(cfg.Gateway.Health.RequiredDependencies) == 1 && cfg.Gateway.Health.RequiredDependencies[0] == "scheduler" {
		fmt.Fprintln(output, "gateway health: fresh; scope=manager-liveness; not job progress or end-to-end readiness")
	} else {
		fmt.Fprintln(output, "gateway health: fresh; scope=configured-dependencies; not end-to-end readiness")
	}
	return 0
}

func collectGatewayHealth(source gatewayHealthSource, now time.Time) gatewayHealthSnapshot {
	jobs, dependencies := source.SnapshotHealth()
	sanitized := make(map[string]gatewayDependencyHealth)
	for label, status := range dependencies {
		if !config.SupportedHealthDependency(label) {
			continue
		}
		if !validGatewayDependencyHealth(status) {
			status = gatewayDependencyUnknown
		}
		sanitized[label] = status
	}
	return gatewayHealthSnapshot{Version: 1, Timestamp: now.UTC(), Jobs: jobs, Dependencies: sanitized}
}

func runGatewayHealthProducer(ctx context.Context, path string, source gatewayHealthSource, ticks <-chan time.Time, now func() time.Time, publish func(gatewayHealthSnapshot) error, initial ...gatewayHealthSnapshot) {
	if publish == nil {
		publish = func(snapshot gatewayHealthSnapshot) error {
			writeCtx := ctx
			if snapshot.Jobs.Draining {
				writeCtx = context.Background()
			}
			return writeGatewayHealthSnapshotContext(writeCtx, path, snapshot, nil)
		}
	}
	cached := gatewayHealthSnapshot{Version: 1, Dependencies: map[string]gatewayDependencyHealth{}}
	if len(initial) > 0 {
		cached = initial[0]
	}
	finish := func() {
		cached.Jobs.Draining = true
		if err := publish(cached); err != nil {
			_ = os.Remove(path)
		}
	}
	observe := func() bool {
		if ctx.Err() != nil {
			return false
		}
		snapshot := collectGatewayHealth(source, now())
		if ctx.Err() != nil {
			return false
		}
		if err := publish(snapshot); err != nil {
			_ = os.Remove(path)
		} else {
			cached = snapshot
		}
		return ctx.Err() == nil
	}
	if !observe() {
		finish()
		return
	}
	for {
		select {
		case <-ctx.Done():
			finish()
			return
		case _, open := <-ticks:
			if !open {
				return
			}
			if !observe() {
				finish()
				return
			}
		}
	}
}

func startGatewayHealthProducer(ctx context.Context, configPath string, health *config.GatewayHealthConfig, source gatewayHealthSource) (func() bool, error) {
	if health == nil {
		return func() bool { return true }, nil
	}
	if err := config.ValidateGatewayHealthConfig(health); err != nil || source == nil {
		return nil, errGatewayHealthUnavailable
	}
	path := gatewayHealthSnapshotPath(configPath)
	initial := collectGatewayHealth(source, time.Now())
	if err := writeGatewayHealthSnapshotContext(ctx, path, initial, nil); err != nil {
		return nil, err
	}
	interval, _ := time.ParseDuration(health.Heartbeat)
	ticker := time.NewTicker(interval)
	producerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer ticker.Stop()
		runGatewayHealthProducer(producerCtx, path, source, ticker.C, time.Now, nil, initial)
	}()
	return func() bool {
		cancel()
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, nil
}
