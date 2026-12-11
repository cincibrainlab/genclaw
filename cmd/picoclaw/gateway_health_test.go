package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/routing"
)

type fakeGatewayHealthSource struct {
	jobs routing.JobHealth
	deps map[string]gatewayDependencyHealth
}

func (source fakeGatewayHealthSource) SnapshotHealth() (routing.JobHealth, map[string]gatewayDependencyHealth) {
	return source.jobs, source.deps
}

func fixtureGatewayHealthConfig() *config.GatewayHealthConfig {
	return &config.GatewayHealthConfig{
		Heartbeat: "5s", StaleAfter: "15s", RequiredDependencies: []string{"scheduler", "provider", "channel.discord"},
	}
}

func fixtureGatewayHealthSnapshot(now time.Time) gatewayHealthSnapshot {
	return gatewayHealthSnapshot{
		Version: 1, Timestamp: now, Jobs: routing.JobHealth{Queued: 2, Running: 1},
		Dependencies: map[string]gatewayDependencyHealth{
			"scheduler": gatewayDependencyHealthy, "provider": gatewayDependencyHealthy, "channel.discord": gatewayDependencyHealthy,
		},
	}
}

func TestGatewayHealthReaderFailsClosed(test *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		modify func(*gatewayHealthSnapshot)
		code   int
	}{
		{name: "current"},
		{name: "stale boundary", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Timestamp = now.Add(-15 * time.Second) }},
		{name: "stale", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Timestamp = now.Add(-16 * time.Second) }, code: 1},
		{name: "future", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Timestamp = now.Add(time.Nanosecond) }, code: 1},
		{name: "zero timestamp", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Timestamp = time.Time{} }, code: 1},
		{name: "draining", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Jobs.Draining = true }, code: 1},
		{name: "unknown", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Dependencies["provider"] = gatewayDependencyUnknown }, code: 1},
		{name: "unhealthy", modify: func(snapshot *gatewayHealthSnapshot) {
			snapshot.Dependencies["channel.discord"] = gatewayDependencyUnhealthy
		}, code: 1},
		{name: "missing required", modify: func(snapshot *gatewayHealthSnapshot) { delete(snapshot.Dependencies, "scheduler") }, code: 1},
		{name: "invalid status", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Dependencies["provider"] = "SECRET-marker" }, code: 1},
		{name: "invalid label", modify: func(snapshot *gatewayHealthSnapshot) {
			snapshot.Dependencies["SECRET-marker"] = gatewayDependencyHealthy
		}, code: 1},
		{name: "negative jobs", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Jobs.Running = -1 }, code: 1},
		{name: "negative age", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Jobs.OldestProgressAge = -time.Second }, code: 1},
		{name: "unknown schema", modify: func(snapshot *gatewayHealthSnapshot) { snapshot.Version = 2 }, code: 1},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			configPath := filepath.Join(test.TempDir(), "config.json")
			cfg := config.DefaultConfig()
			cfg.Gateway.Health = fixtureGatewayHealthConfig()
			if err := config.SaveConfig(configPath, cfg); err != nil {
				test.Fatal(err)
			}
			snapshot := fixtureGatewayHealthSnapshot(now)
			if testCase.modify != nil {
				testCase.modify(&snapshot)
			}
			path := gatewayHealthSnapshotPath(configPath)
			if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
				test.Fatal(err)
			}
			data, err := json.Marshal(snapshot)
			if err != nil {
				test.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				test.Fatal(err)
			}
			var output bytes.Buffer
			if code := runGatewayHealth(configPath, now, &output); code != testCase.code {
				test.Fatalf("exit = %d, want %d; output %s", code, testCase.code, &output)
			}
			if strings.Contains(output.String(), "SECRET-marker") || strings.Contains(output.String(), configPath) {
				test.Fatal("reader leaked snapshot or path content")
			}
		})
	}
}

func TestGatewayHealthAtomicPrivateSnapshot(test *testing.T) {
	path := gatewayHealthSnapshotPath(filepath.Join(test.TempDir(), "config.json"))
	now := time.Now()
	first := fixtureGatewayHealthSnapshot(now)
	if err := writeGatewayHealthSnapshot(path, first); err != nil {
		test.Fatal(err)
	}
	opened, err := os.Open(path)
	if err != nil {
		test.Fatal(err)
	}
	defer opened.Close()
	second := fixtureGatewayHealthSnapshot(now.Add(time.Second))
	second.Jobs.Draining = true
	if err := writeGatewayHealthSnapshot(path, second); err != nil {
		test.Fatal(err)
	}
	var original gatewayHealthSnapshot
	if err := json.NewDecoder(opened).Decode(&original); err != nil || original.Jobs.Draining {
		test.Fatalf("old inode modified instead of atomic replacement: %v", err)
	}
	for _, entry := range []struct {
		path string
		mode os.FileMode
	}{{filepath.Dir(path), 0700}, {path, 0600}} {
		info, err := os.Lstat(entry.path)
		if err != nil || info.Mode().Perm() != entry.mode {
			test.Fatalf("private permissions: info=%v error=%v", info, err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		test.Fatalf("temporary file leaked: %v, %v", entries, err)
	}
}

func TestGatewayHealthProducerFakeLifecycle(test *testing.T) {
	path := gatewayHealthSnapshotPath(filepath.Join(test.TempDir(), "config.json"))
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	ticks := make(chan time.Time)
	writes := make(chan gatewayHealthSnapshot, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	source := fakeGatewayHealthSource{jobs: routing.JobHealth{Running: 1}, deps: map[string]gatewayDependencyHealth{
		"scheduler": gatewayDependencyHealthy, "provider": gatewayDependencyUnknown, "SECRET-marker": gatewayDependencyHealthy,
	}}
	go func() {
		defer close(done)
		runGatewayHealthProducer(ctx, path, source, ticks, func() time.Time { return now }, func(snapshot gatewayHealthSnapshot) error {
			if err := writeGatewayHealthSnapshot(path, snapshot); err != nil {
				return err
			}
			writes <- snapshot
			return nil
		})
	}()
	select {
	case snapshot := <-writes:
		if snapshot.Timestamp != now || snapshot.Jobs.Running != 1 || snapshot.Dependencies["provider"] != gatewayDependencyUnknown {
			test.Fatal("initial snapshot lost live state")
		}
		if _, present := snapshot.Dependencies["SECRET-marker"]; present {
			test.Fatal("producer retained untrusted label")
		}
	case <-time.After(3 * time.Second):
		test.Fatal("producer did not publish initial snapshot")
	}
	ticks <- now.Add(5 * time.Second)
	select {
	case <-writes:
	case <-time.After(3 * time.Second):
		test.Fatal("producer did not publish heartbeat")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		test.Fatal("producer did not stop")
	}
	if snapshot := <-writes; !snapshot.Jobs.Draining {
		test.Fatal("shutdown snapshot did not fail closed")
	}
}

func TestGatewayHealthLegacyProducerDoesNothing(test *testing.T) {
	path := filepath.Join(test.TempDir(), "absent", "config.json")
	stop, err := startGatewayHealthProducer(context.Background(), path, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	stop()
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		test.Fatal("legacy configuration wrote health files")
	}
}

func TestGatewayHealthMissingCorruptAndInsecureFiles(test *testing.T) {
	for _, failure := range []string{"missing config", "invalid config", "disabled", "missing directory", "missing snapshot", "malformed", "trailing", "unknown field", "missing jobs", "missing draining", "oversized", "public directory", "public snapshot", "directory symlink", "snapshot symlink", "fifo"} {
		test.Run(failure, func(test *testing.T) {
			configPath := filepath.Join(test.TempDir(), "config.json")
			cfg := config.DefaultConfig()
			cfg.Gateway.Health = fixtureGatewayHealthConfig()
			if err := config.SaveConfig(configPath, cfg); err != nil {
				test.Fatal(err)
			}
			path := gatewayHealthSnapshotPath(configPath)
			now := time.Now()
			if err := writeGatewayHealthSnapshot(path, fixtureGatewayHealthSnapshot(now)); err != nil {
				test.Fatal(err)
			}
			var err error
			switch failure {
			case "missing config":
				err = os.Remove(configPath)
			case "invalid config":
				err = os.WriteFile(configPath, []byte(`{"SECRET-marker":`), 0600)
			case "disabled":
				cfg.Gateway.Health = nil
				err = config.SaveConfig(configPath, cfg)
			case "missing directory":
				err = os.Remove(path)
				if err == nil {
					err = os.Remove(filepath.Dir(path))
				}
			case "missing snapshot":
				err = os.Remove(path)
			case "malformed":
				err = os.WriteFile(path, []byte(`{"SECRET-marker":`), 0600)
			case "trailing", "unknown field", "missing jobs", "missing draining":
				data, marshalErr := json.Marshal(fixtureGatewayHealthSnapshot(now))
				if marshalErr != nil {
					test.Fatal(marshalErr)
				}
				if failure == "trailing" {
					data = append(data, []byte(` {"SECRET-marker":true}`)...)
				} else {
					var fields map[string]any
					if err := json.Unmarshal(data, &fields); err != nil {
						test.Fatal(err)
					}
					switch failure {
					case "unknown field":
						fields["SECRET-marker"] = "SECRET-marker"
					case "missing jobs":
						delete(fields, "jobs")
					case "missing draining":
						delete(fields["jobs"].(map[string]any), "Draining")
					}
					data, err = json.Marshal(fields)
				}
				if err == nil {
					err = os.WriteFile(path, data, 0600)
				}
			case "oversized":
				err = os.WriteFile(path, []byte(strings.Repeat(" ", 16385)), 0600)
			case "public directory":
				err = os.Chmod(filepath.Dir(path), 0755)
			case "public snapshot":
				err = os.Chmod(path, 0644)
			case "directory symlink":
				directory := filepath.Dir(path)
				err = os.Rename(directory, directory+"-target")
				if err == nil {
					err = os.Symlink(directory+"-target", directory)
				}
			case "snapshot symlink":
				err = os.Rename(path, path+"-target")
				if err == nil {
					err = os.Symlink(path+"-target", path)
				}
			case "fifo":
				err = os.Remove(path)
				if err == nil {
					err = syscall.Mkfifo(path, 0600)
				}
			}
			if err != nil {
				test.Fatal(err)
			}
			var output bytes.Buffer
			if code := runGatewayHealth(configPath, now, &output); code != 1 || output.String() != "gateway health: unavailable\n" {
				test.Fatalf("failure not sanitized and closed: %d %q", code, output.String())
			}
		})
	}
}

func TestGatewayHealthCommandReadOnlySubprocess(test *testing.T) {
	if os.Getenv("GENCLAW_HEALTH_TEST_HELPER") == "1" {
		os.Args = []string{"sciclaw", "gateway", "health"}
		main()
		return
	}
	for _, invalid := range []bool{false, true} {
		home := test.TempDir()
		configPath := filepath.Join(home, ".picoclaw", "config.json")
		cfg := config.DefaultConfig()
		cfg.Gateway.Health = fixtureGatewayHealthConfig()
		cfg.Channels.Discord.Enabled = true
		if err := config.SaveConfig(configPath, cfg); err != nil {
			test.Fatal(err)
		}
		if invalid {
			if err := os.WriteFile(configPath, []byte(`{"SECRET-marker":`), 0600); err != nil {
				test.Fatal(err)
			}
		}
		statusPath := filepath.Join(filepath.Dir(configPath), "gateway.status.json")
		status := []byte(fmt.Sprintf(`{"pid":%d,"marker":"SECRET-marker"}`, os.Getpid()))
		if err := os.WriteFile(statusPath, status, 0600); err != nil {
			test.Fatal(err)
		}
		path := gatewayHealthSnapshotPath(configPath)
		if err := writeGatewayHealthSnapshot(path, fixtureGatewayHealthSnapshot(time.Now())); err != nil {
			test.Fatal(err)
		}
		before := make(map[string][]byte)
		if err := filepath.WalkDir(home, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() {
				return walkErr
			}
			data, err := os.ReadFile(path)
			before[path] = data
			return err
		}); err != nil {
			test.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGatewayHealthCommandReadOnlySubprocess$")
		command.Env = append(os.Environ(), "GENCLAW_HEALTH_TEST_HELPER=1", "HOME="+home, "PATH="+home, "PICOCLAW_AGENTS_DEFAULTS_MODEL=SECRET-marker")
		output, err := command.CombinedOutput()
		cancel()
		if (err != nil) != invalid {
			test.Fatalf("subprocess failure = %v, invalid config = %v, output %s", err, invalid, output)
		}
		if strings.Contains(string(output), "SECRET-marker") || strings.Contains(string(output), home) || strings.Contains(string(output), "Warning") {
			test.Fatalf("unsanitized output: %s", output)
		}
		seen := 0
		if err := filepath.WalkDir(home, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() {
				return walkErr
			}
			seen++
			data, err := os.ReadFile(path)
			original, exists := before[path]
			if !exists || !bytes.Equal(data, original) {
				test.Fatalf("health command mutated files: %s", path)
			}
			return err
		}); err != nil || seen != len(before) {
			test.Fatalf("health command changed file inventory: %v", err)
		}
	}
}

func TestGatewayHealthLiveSourceDoesNotInventReadiness(test *testing.T) {
	channels := config.ChannelsConfig{}
	channels.Discord.Enabled = true
	for _, manager := range []*routing.JobManager{nil, new(routing.JobManager)} {
		source := liveGatewayHealthSource{jobs: manager, channels: channels}
		jobs, dependencies := source.SnapshotHealth()
		if dependencies["provider"] != gatewayDependencyUnknown || dependencies["channel.discord"] != gatewayDependencyUnknown {
			test.Fatal("configuration or lifecycle was mistaken for connectivity")
		}
		if manager == nil && dependencies["scheduler"] != gatewayDependencyUnknown {
			test.Fatal("missing manager reported available")
		}
		if manager != nil && dependencies["scheduler"] != gatewayDependencyHealthy {
			test.Fatal("responsive manager did not report snapshot availability")
		}
		if jobs.Queued != 0 || jobs.Running != 0 {
			test.Fatal("unexpected scheduler counts")
		}
	}
}

func TestGatewayHealthSchedulerOnlyIsExplicitLimitedLiveness(test *testing.T) {
	configPath := filepath.Join(test.TempDir(), "config.json")
	cfg := config.DefaultConfig()
	cfg.Gateway.Health = fixtureGatewayHealthConfig()
	cfg.Gateway.Health.RequiredDependencies = []string{"scheduler"}
	if err := config.SaveConfig(configPath, cfg); err != nil {
		test.Fatal(err)
	}
	now := time.Now()
	snapshot := fixtureGatewayHealthSnapshot(now)
	snapshot.Dependencies["provider"] = gatewayDependencyUnknown
	snapshot.Dependencies["channel.discord"] = gatewayDependencyUnknown
	snapshot.Jobs.OldestProgressAge = time.Hour
	if err := writeGatewayHealthSnapshot(gatewayHealthSnapshotPath(configPath), snapshot); err != nil {
		test.Fatal(err)
	}
	var output bytes.Buffer
	if code := runGatewayHealth(configPath, now, &output); code != 0 || !strings.Contains(output.String(), "scope=manager-liveness") || !strings.Contains(output.String(), "not job progress") {
		test.Fatalf("limited liveness not explicit: code=%d output=%s", code, &output)
	}
}

func TestGatewayHealthProducerValidatesBeforeWriting(test *testing.T) {
	for _, health := range []*config.GatewayHealthConfig{{}, {Heartbeat: "5s", StaleAfter: "5s", RequiredDependencies: []string{"scheduler"}}} {
		path := filepath.Join(test.TempDir(), "absent", "config.json")
		if _, err := startGatewayHealthProducer(context.Background(), path, health, fakeGatewayHealthSource{}); err == nil {
			test.Fatal("invalid producer settings accepted")
		}
		if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
			test.Fatal("invalid settings changed filesystem")
		}
	}
}

func TestGatewayHealthProducerOptInStopAndWriteFailure(test *testing.T) {
	configPath := filepath.Join(test.TempDir(), "config.json")
	source := fakeGatewayHealthSource{deps: map[string]gatewayDependencyHealth{"scheduler": gatewayDependencyHealthy}}
	stop, err := startGatewayHealthProducer(context.Background(), configPath, fixtureGatewayHealthConfig(), source)
	if err != nil {
		test.Fatal(err)
	}
	stop()
	awaitGatewayHealthStop(test, stop)
	path := gatewayHealthSnapshotPath(configPath)
	snapshot, err := readGatewayHealthSnapshot(path)
	if err != nil || !snapshot.Jobs.Draining {
		test.Fatalf("stopped producer did not leave draining snapshot: %+v %v", snapshot, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runGatewayHealthProducer(ctx, path, source, nil, time.Now, func(gatewayHealthSnapshot) error { return errGatewayHealthUnavailable })
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		test.Fatal("failed publisher left a potentially passing snapshot")
	}
}

func TestGatewayHealthWriterRejectsInsecureDirectory(test *testing.T) {
	for _, symlink := range []bool{false, true} {
		root := test.TempDir()
		directory := filepath.Join(root, "health")
		if symlink {
			target := filepath.Join(root, "target")
			if err := os.Mkdir(target, 0700); err != nil {
				test.Fatal(err)
			}
			if err := os.Symlink(target, directory); err != nil {
				test.Fatal(err)
			}
		} else if err := os.Mkdir(directory, 0755); err != nil {
			test.Fatal(err)
		}
		if err := writeGatewayHealthSnapshot(filepath.Join(directory, "gateway.json"), fixtureGatewayHealthSnapshot(time.Now())); err == nil {
			test.Fatal("writer accepted insecure directory")
		}
	}
}

type blockingGatewayHealthSource struct {
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (source *blockingGatewayHealthSource) SnapshotHealth() (routing.JobHealth, map[string]gatewayDependencyHealth) {
	if source.calls.Add(1) == 2 {
		close(source.entered)
		<-source.release
	}
	return routing.JobHealth{}, map[string]gatewayDependencyHealth{"scheduler": gatewayDependencyHealthy}
}

func TestGatewayHealthClockSampledAfterEvidence(test *testing.T) {
	configPath := filepath.Join(test.TempDir(), "config.json")
	cfg := config.DefaultConfig()
	cfg.Gateway.Health = fixtureGatewayHealthConfig()
	if err := config.SaveConfig(configPath, cfg); err != nil {
		test.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	path := gatewayHealthSnapshotPath(configPath)
	if err := writeGatewayHealthSnapshot(path, fixtureGatewayHealthSnapshot(now)); err != nil {
		test.Fatal(err)
	}
	clock := func() time.Time {
		if err := writeGatewayHealthSnapshot(path, fixtureGatewayHealthSnapshot(now.Add(time.Second))); err != nil {
			test.Fatal(err)
		}
		return now
	}
	var output bytes.Buffer
	if code := runGatewayHealthWithClock(configPath, clock, &output); code != 0 {
		test.Fatalf("clock ran before evidence read: code=%d output=%s", code, &output)
	}
	output.Reset()
	if code := runGatewayHealthWithClock(configPath, func() time.Time { return now }, &output); code != 1 {
		test.Fatal("actual future evidence was accepted")
	}
}

func TestGatewayHealthStopDoesNotBlockApplicationCancellation(test *testing.T) {
	configPath := filepath.Join(test.TempDir(), "config.json")
	source := &blockingGatewayHealthSource{entered: make(chan struct{}), release: make(chan struct{})}
	stop, err := startGatewayHealthProducer(context.Background(), configPath, fixtureGatewayHealthConfig(), source)
	if err != nil {
		test.Fatal(err)
	}
	select {
	case <-source.entered:
	case <-time.After(3 * time.Second):
		test.Fatal("source did not block")
	}
	applicationCtx, applicationCancel := context.WithCancel(context.Background())
	defer applicationCancel()
	returned := make(chan struct{})
	completion := make(chan bool, 1)
	go func() {
		completion <- stop()
		applicationCancel()
		close(returned)
	}()
	select {
	case <-applicationCtx.Done():
	case <-time.After(time.Second):
		close(source.release)
		<-returned
		test.Fatal("health stop blocked application cancellation")
	}
	if <-completion {
		test.Fatal("blocked producer falsely reported clean completion")
	}
	close(source.release)
	<-returned
	awaitGatewayHealthStop(test, stop)
	if calls := source.calls.Load(); calls > 2 {
		test.Fatalf("stop acquired a fresh snapshot: calls=%d", calls)
	}
	snapshot, err := readGatewayHealthSnapshot(gatewayHealthSnapshotPath(configPath))
	if err != nil || !snapshot.Jobs.Draining {
		test.Fatalf("released source published non-draining state: %+v %v", snapshot, err)
	}
}

func awaitGatewayHealthStop(test *testing.T, stop func() bool) {
	test.Helper()
	deadline := time.After(3 * time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for !stop() {
		select {
		case <-deadline:
			test.Fatal("producer completion still pending")
		case <-ticker.C:
		}
	}
}

func TestGatewayHealthBlockedWriteCannotCommitAfterCancellation(test *testing.T) {
	path := gatewayHealthSnapshotPath(filepath.Join(test.TempDir(), "config.json"))
	initial := fixtureGatewayHealthSnapshot(time.Now())
	initial.Jobs.Draining = true
	if err := writeGatewayHealthSnapshot(path, initial); err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- writeGatewayHealthSnapshotContext(ctx, path, fixtureGatewayHealthSnapshot(time.Now()), func() {
			close(entered)
			<-release
		})
	}()
	<-entered
	cancel()
	select {
	case <-done:
		test.Fatal("blocked writer falsely reported completion")
	default:
	}
	close(release)
	if err := <-done; err == nil {
		test.Fatal("canceled writer committed prepared non-draining snapshot")
	}
	snapshot, err := readGatewayHealthSnapshot(path)
	if err != nil || !snapshot.Jobs.Draining {
		test.Fatalf("canceled writer replaced safe state: %+v %v", snapshot, err)
	}
}
