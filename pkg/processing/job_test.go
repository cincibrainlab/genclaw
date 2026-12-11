package processing

import (
	"context"
	"errors"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type authority struct {
	mu      sync.Mutex
	revoked bool
	output  string
	started chan struct{}
}

func (a *authority) Authorize(ctx context.Context, id workspaceaccess.Identity) (workspaceaccess.Identity, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.revoked || ctx.Err() != nil {
		return workspaceaccess.Identity{}, errors.New("denied")
	}
	id.WorkspaceID = "repository-123"
	return id, nil
}
func (a *authority) ReadFile(ctx context.Context, id workspaceaccess.Identity, path string) (string, error) {
	if id.WorkspaceID != "repository-123" {
		return "", errors.New("binding")
	}
	return "SYNTHETIC_INPUT", nil
}
func (a *authority) Store(ctx context.Context, id workspaceaccess.Identity, task, result string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.revoked || ctx.Err() != nil {
		return errors.New("denied")
	}
	a.output = result
	return nil
}
func TestPrivateJobFixedStatusAndSourceOnlyOutput(t *testing.T) {
	a := &authority{}
	worker := filepath.Join(t.TempDir(), "worker")
	if err := os.WriteFile(worker, []byte("#!/bin/sh\ncat >/dev/null\nprintf SYNTHETIC_SENSITIVE_RESULT"), 0700); err != nil {
		t.Fatal(err)
	}
	server := Server{Access: a, Output: a, Worker: worker, StateRoot: t.TempDir(), Poll: 10 * time.Millisecond}
	client, peer := net.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(context.Background(), peer, workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33"}, "task-1")
	}()
	reply, err := io.ReadAll(client)
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if string(reply) != "complete\n" || strings.Contains(string(reply), "SENSITIVE") {
		t.Fatalf("unsafe reply %q", reply)
	}
	if a.output != "SYNTHETIC_SENSITIVE_RESULT" {
		t.Fatal("source output missing")
	}
	entries, err := os.ReadDir(server.StateRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("private job state retained")
	}
}

func TestPrivateJobCleanupPermissionFailure(test *testing.T) {
	if os.Geteuid() == 0 {
		test.Skip("requires non-root filesystem permission enforcement")
	}
	for _, testCase := range []struct {
		name   string
		finish string
		cancel bool
	}{
		{name: "success", finish: "printf SYNTHETIC_SENSITIVE_RESULT"},
		{name: "worker_failure", finish: "exit 1"},
		{name: "cancelled", finish: "printf ready > ready\nexec sleep 30", cancel: true},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			access := &authority{}
			stateRoot := test.TempDir()
			test.Cleanup(func() {
				entries, err := os.ReadDir(stateRoot)
				if err != nil {
					test.Fatal("could not inspect synthetic retained state")
				}
				for _, entry := range entries {
					if err := os.Chmod(filepath.Join(stateRoot, entry.Name(), "retained"), 0700); err != nil {
						test.Error("could not restore synthetic retained state permissions")
					}
				}
			})
			worker := filepath.Join(test.TempDir(), "worker")
			script := "#!/bin/sh\nset -e\nmkdir retained\ncat > retained/input.txt\nchmod 0500 retained\n" + testCase.finish + "\n"
			if err := os.WriteFile(worker, []byte(script), 0700); err != nil {
				test.Fatal(err)
			}
			server := Server{Access: access, Output: access, Worker: worker, StateRoot: stateRoot, Poll: 10 * time.Millisecond}
			client, peer := net.Pipe()
			defer client.Close()
			if err := client.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				test.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				done <- server.Serve(ctx, peer, workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33"}, "task-cleanup")
			}()
			if testCase.cancel {
				for {
					entries, err := os.ReadDir(stateRoot)
					if err != nil {
						test.Fatal(err)
					}
					if len(entries) == 1 {
						if _, err := os.Stat(filepath.Join(stateRoot, entries[0].Name(), "ready")); err == nil {
							break
						}
					}
					select {
					case <-ctx.Done():
						test.Fatal("worker never prepared synthetic retained state")
					case <-time.After(time.Millisecond):
					}
				}
				cancel()
			}
			reply, err := io.ReadAll(client)
			if err != nil {
				test.Fatal(err)
			}
			failure := <-done
			entries, err := os.ReadDir(stateRoot)
			if err != nil || len(entries) != 1 {
				test.Fatal("expected one retained private job directory")
			}
			retained := filepath.Join(stateRoot, entries[0].Name(), "retained", "input.txt")
			data, err := os.ReadFile(retained)
			if err != nil || string(data) != "SYNTHETIC_INPUT" {
				test.Fatal("permission failure did not retain synthetic private input")
			}
			if err := os.RemoveAll(filepath.Join(stateRoot, entries[0].Name())); !os.IsPermission(err) {
				test.Fatal("expected real permission-denied removal of synthetic retained state")
			}
			if failure == nil || failure.Error() != "unavailable" || errors.Unwrap(failure) != nil || string(reply) != "unavailable\n" {
				test.Errorf("cleanup failure must return only unavailable: error=%v reply=%q", failure, reply)
			}
			if testCase.name == "success" {
				if access.output != "SYNTHETIC_SENSITIVE_RESULT" {
					test.Error("source output missing before cleanup failure")
				}
			} else if access.output != "" {
				test.Error("failed or cancelled output escaped")
			}
		})
	}
}

func TestActiveRevokeTerminatesWorker(t *testing.T) {
	a := &authority{}
	root := t.TempDir()
	started := filepath.Join(root, "started")
	worker := filepath.Join(root, "worker")
	script := "#!/bin/sh\ntouch '" + started + "'\nexec sleep 30\n"
	if err := os.WriteFile(worker, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	server := Server{Access: a, Output: a, Worker: worker, StateRoot: t.TempDir(), Poll: 10 * time.Millisecond}
	client, peer := net.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(ctx, peer, workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33"}, "task-2")
	}()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("worker never started")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	a.mu.Lock()
	a.revoked = true
	a.mu.Unlock()
	reply, _ := io.ReadAll(client)
	client.Close()
	if err := <-done; err == nil {
		t.Fatal("revoked job succeeded")
	}
	if string(reply) != "unavailable\n" || a.output != "" {
		t.Fatal("revoked output escaped")
	}
	entries, err := os.ReadDir(server.StateRoot)
	if err != nil || len(entries) != 0 {
		t.Fatal("revoked private job state retained")
	}
}

func TestActiveDisconnectTerminatesWorker(t *testing.T) {
	a := &authority{}
	root := t.TempDir()
	started := filepath.Join(root, "started")
	worker := filepath.Join(root, "worker")
	if err := os.WriteFile(worker, []byte("#!/bin/sh\ntouch '"+started+"'\nexec sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	server := Server{Access: a, Output: a, Worker: worker, StateRoot: t.TempDir(), Poll: 10 * time.Millisecond}
	client, peer := net.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(ctx, peer, workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33"}, "task-cancel")
	}()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("worker never started")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	client.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("disconnected job succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("active worker not cancelled")
	}
	if a.output != "" {
		t.Fatal("cancelled output escaped")
	}
	entries, err := os.ReadDir(server.StateRoot)
	if err != nil || len(entries) != 0 {
		t.Fatal("cancelled private job state retained")
	}
}
