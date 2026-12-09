package datasettransfer

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

func TestGrantFreshAuthorizationReplayAndRevoke(t *testing.T) {
	requireProtectedFixture(t)
	directory, err := os.MkdirTemp("", "dt-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(directory) })
	os.Chmod(directory, 0700)
	socket := filepath.Join(directory, "access.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	os.Chmod(socket, 0600)
	var allowed atomic.Bool
	allowed.Store(true)
	var calls atomic.Int32
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		var identity workspaceaccess.Identity
		if request.URL.Path != "/v1/authorize" || json.NewDecoder(request.Body).Decode(&identity) != nil || !allowed.Load() {
			writer.WriteHeader(403)
			return
		}
		json.NewEncoder(writer).Encode(map[string]string{"workspace_id": "workspace-1"})
	})}
	defer server.Close()
	go server.Serve(listener)
	gate, err := workspaceaccess.New(socket)
	if err != nil {
		t.Fatal(err)
	}
	identity := workspaceaccess.Identity{SenderID: "1", GuildID: "2", ChannelID: "3", WorkspaceID: "workspace-1"}
	catalog := map[string]CatalogEntry{"fixture": {Version: "v1", SourceURL: "https://example.org/data", Destination: "dataset.bin", MaxBytes: 1024, Inactivity: time.Second, Overall: time.Minute}}
	state := provisionFixture(t, "grants", catalog, 4096, 512)
	authority, err := NewAuthority(state, gate, catalog, 4096, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer authority.Close()
	grant, err := authority.Issue(context.Background(), identity, "job-1", "fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	processGrant, err := authority.Issue(context.Background(), identity, "job-process", "fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	commands := make([]*exec.Cmd, 2)
	for index := range commands {
		commands[index] = exec.Command(os.Args[0], "-test.run=^TestHTTPClaimChild$")
		commands[index].Env = append(os.Environ(), "DATASET_HTTP_CHILD=1", "DATASET_GATE="+socket, "DATASET_GRANT="+processGrant)
		if err := commands[index].Start(); err != nil {
			t.Fatal(err)
		}
	}
	processWinners := 0
	for _, command := range commands {
		if command.Wait() == nil {
			processWinners++
		}
	}
	if processWinners != 1 {
		t.Fatalf("HTTP Claim process winners %d", processWinners)
	}
	other := identity
	other.SenderID = "9"
	if _, err := authority.Claim(context.Background(), other, "job-1", grant); err == nil {
		t.Fatal("cross-user redemption")
	}
	var winners atomic.Int32
	var wait sync.WaitGroup
	for range 8 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := authority.Claim(context.Background(), identity, "job-1", grant); err == nil {
				winners.Add(1)
			}
		}()
	}
	wait.Wait()
	if winners.Load() != 1 {
		t.Fatalf("claim winners %d", winners.Load())
	}
	reopened, err := NewAuthority(state, gate, catalog, 4096, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err := reopened.Claim(context.Background(), identity, "job-1", grant); err == nil {
		t.Fatal("replay after restart")
	}
	second, err := authority.Issue(context.Background(), identity, "job-2", "fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	allowed.Store(false)
	if _, err := authority.Claim(context.Background(), identity, "job-2", second); err == nil {
		t.Fatal("revoked membership")
	}
	allowed.Store(true)
	if err := authority.Revoke(second); err != nil {
		t.Fatal(err)
	}
	if _, err := authority.Claim(context.Background(), identity, "job-2", second); err == nil {
		t.Fatal("revoked grant")
	}
	if _, err := authority.Claim(context.Background(), identity, "job-1", "forged"); err == nil {
		t.Fatal("forged grant")
	}

	waiting, err := authority.Issue(context.Background(), identity, "job-wait", "fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	held := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	go func() { defer close(finished); authority.locked(func() error { close(held); <-release; return nil }) }()
	<-held
	result := make(chan error, 1)
	go func() { _, err := authority.Claim(context.Background(), identity, "job-wait", waiting); result <- err }()
	time.Sleep(20 * time.Millisecond)
	allowed.Store(false)
	close(release)
	<-finished
	if err := <-result; err == nil {
		t.Fatal("revoked while waiting accepted")
	}
	allowed.Store(true)
	expired, err := authority.Issue(context.Background(), identity, "job-expired", "fixture", time.Nanosecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authority.Claim(context.Background(), identity, "job-expired", expired); err == nil {
		t.Fatal("expired grant")
	}
	if calls.Load() < 4 {
		t.Fatal("authorization was cached")
	}
}

func TestAuthorityCrashPendingAndUnknownLengthReservation(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	authority := &Authority{root: root, ceiling: 4096, reserve: 512}
	id := strings.Repeat("a", 64)
	grant := Grant{Entry: CatalogEntry{MaxBytes: 2048}, State: "claimed"}
	if err := authority.write(id, grant, true); err != nil {
		t.Fatal(err)
	}
	if charged, err := authority.charged(); err != nil || charged != 2048 {
		t.Fatalf("worst-case charge: %d %v", charged, err)
	}
	file, err := root.OpenFile("interrupted.pending", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if _, err := authority.charged(); err == nil {
		t.Fatal("uncertain crashed write released capacity")
	}
}

func TestAuthorityRejectsIncompatiblePolicy(t *testing.T) {
	requireProtectedFixture(t)
	directory := ""
	gate := new(workspaceaccess.Gate)
	catalog := map[string]CatalogEntry{"data": {Version: "v1", SourceURL: "https://example.org/data", Destination: "data", MaxBytes: 10, Inactivity: time.Second, Overall: time.Minute}}
	directory = provisionFixture(t, "policy", catalog, 100, 10)
	authority, err := NewAuthority(directory, gate, catalog, 100, 10)
	if err != nil {
		t.Fatal(err)
	}
	authority.Close()
	for _, change := range []string{"ceiling", "reserve", "catalog"} {
		ceiling, reserve := int64(100), int64(10)
		changed := map[string]CatalogEntry{"data": catalog["data"]}
		switch change {
		case "ceiling":
			ceiling = 101
		case "reserve":
			reserve = 11
		case "catalog":
			delete(changed, "data")
		}
		reopened, err := NewAuthority(directory, gate, changed, ceiling, reserve)
		if err == nil {
			reopened.Close()
			t.Fatalf("accepted incompatible %s", change)
		}
	}
}

func TestAuthorityRejectsUnprovisionedExistingJournal(t *testing.T) {
	directory := t.TempDir()
	authority, err := NewAuthority(directory, new(workspaceaccess.Gate), nil, 100, 10)
	if err == nil {
		authority.Close()
		t.Fatal("recovered empty uncertain journal")
	}
}

func TestAuthorityCancelledLockWait(t *testing.T) {
	requireProtectedFixture(t)
	directory := provisionFixture(t, "cancel", nil, 100, 10)
	authority, err := NewAuthority(directory, new(workspaceaccess.Gate), nil, 100, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer authority.Close()
	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	held := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	go func() { defer close(done); authority.locked(func() error { close(held); <-release; return nil }) }()
	<-held
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	entered := false
	started := time.Now()
	err = authority.lockedContext(ctx, func() error { entered = true; return nil })
	close(release)
	<-done
	if err == nil || entered || time.Since(started) > time.Second {
		t.Fatalf("cancelled waiter entered: %v %v", entered, err)
	}
}

func TestProductionConstructorNeverProvisions(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "absent")
	authority, err := NewAuthority(directory, new(workspaceaccess.Gate), nil, 100, 10)
	if err == nil {
		authority.Close()
		t.Fatal("production constructor created untrusted state")
	}
	if _, err := os.Lstat(directory); !os.IsNotExist(err) {
		t.Fatal("constructor side effect")
	}
}

func requireProtectedFixture(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" || os.Getenv("DATASET_PROTECTED_FIXTURE") != "1" {
		t.Skip("requires disposable Linux root-provisioned fixture; unsupported host is not enforcement proof")
	}
}
