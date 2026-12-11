//go:build unix

package processing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

func TestMain(tests *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "private-processing-worker" {
		log.SetOutput(io.Discard)
		logger.SetLevel(logger.FATAL)
		if RunApplicationWorker(context.Background(), os.Stdin, os.Stdout) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(tests.Run())
}

type syntheticSource struct {
	mu       sync.Mutex
	gate     *workspaceaccess.Gate
	path     string
	task     Task
	claims   int
	onCommit func()
	input    string
}

type syntheticRecord struct {
	Task      Task
	Identity  workspaceaccess.Identity
	Claimed   bool
	Committed bool
	Result    string
	Writes    int
}

func (source *syntheticSource) record() syntheticRecord {
	record, _ := source.load()
	return record
}

func (source *syntheticSource) load() (syntheticRecord, error) {
	var record syntheticRecord
	data, err := os.ReadFile(source.path)
	if os.IsNotExist(err) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	err = json.Unmarshal(data, &record)
	return record, err
}

func (source *syntheticSource) save(record syntheticRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := os.WriteFile(source.path+".pending", data, 0600); err != nil {
		return err
	}
	return os.Rename(source.path+".pending", source.path)
}

func (source *syntheticSource) lock() (func(), error) {
	file, err := os.OpenFile(source.path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(file.Fd()), syscall.LOCK_UN); file.Close() }, nil
}

func (source *syntheticSource) allowed(ctx context.Context, identity workspaceaccess.Identity, task Task) bool {
	bound, err := source.gate.Authorize(ctx, identity)
	return err == nil && bound == identity && task.equal(source.task) && task.WorkspaceID == bound.WorkspaceID && time.Now().Before(task.ExpiresAt)
}

func (source *syntheticSource) Claim(ctx context.Context, identity workspaceaccess.Identity, task Task) (Claim, error) {
	source.mu.Lock()
	defer source.mu.Unlock()
	unlock, err := source.lock()
	if err != nil {
		return Claim{}, err
	}
	defer unlock()
	if !source.allowed(ctx, identity, task) {
		return Claim{}, workspaceaccess.ErrUnavailable
	}
	record, err := source.load()
	if err != nil {
		return Claim{}, err
	}
	if record.Claimed && (!record.Task.equal(task) || record.Identity != identity) {
		return Claim{}, workspaceaccess.ErrUnavailable
	}
	if record.Committed {
		return Claim{Task: task, Committed: true}, nil
	}
	if record.Claimed {
		return Claim{}, workspaceaccess.ErrUnavailable
	}
	record.Claimed = true
	record.Task = task
	record.Identity = identity
	if err := source.save(record); err != nil {
		return Claim{}, err
	}
	source.claims++
	input := source.input
	if input == "" {
		input = "SYNTHETIC_PRIVATE_INPUT alpha beta"
	}
	return Claim{Task: task, Token: "synthetic-source-owned-claim", Input: input}, nil
}

func (source *syntheticSource) Commit(ctx context.Context, identity workspaceaccess.Identity, task Task, token, result string) error {
	source.mu.Lock()
	defer source.mu.Unlock()
	unlock, err := source.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if !source.allowed(ctx, identity, task) || token != "synthetic-source-owned-claim" {
		return workspaceaccess.ErrUnavailable
	}
	record, err := source.load()
	if err != nil {
		return err
	}
	if !record.Claimed || !record.Task.equal(task) || record.Identity != identity {
		return workspaceaccess.ErrUnavailable
	}
	if record.Committed {
		if record.Result == result {
			return nil
		}
		return workspaceaccess.ErrUnavailable
	}
	record.Committed = true
	record.Result = result
	record.Writes++
	if err := source.save(record); err != nil {
		return err
	}
	if source.onCommit != nil {
		source.onCommit()
	}
	return nil
}

func privateHTTP(test *testing.T, handler http.Handler) string {
	test.Helper()
	directory, err := os.MkdirTemp(filepath.Join("..", ".."), ".processing-peer-")
	if err != nil {
		test.Fatal(err)
	}
	directory, err = filepath.Abs(directory)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { os.RemoveAll(directory) })
	path := filepath.Join(directory, "peer.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		test.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		test.Fatal(err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	go server.Serve(listener)
	test.Cleanup(func() { server.Close() })
	return path
}

type applicationFixture struct {
	server     Server
	source     *syntheticSource
	identity   workspaceaccess.Identity
	task       Task
	mu         sync.Mutex
	revoked    bool
	requests   int
	toolResult bool
	started    chan struct{}
	release    chan struct{}
	modelReply string
	finalReply string
	readPath   string
	toolInput  string
}

func newApplicationFixture(test *testing.T) *applicationFixture {
	test.Helper()
	fixture := &applicationFixture{identity: workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33", WorkspaceID: "repository-123"}, started: make(chan struct{}, 10)}
	gatePath := privateHTTP(test, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var identity workspaceaccess.Identity
		json.NewDecoder(request.Body).Decode(&identity)
		fixture.mu.Lock()
		denied := fixture.revoked || identity.SenderID != "11" || identity.GuildID != "22" || identity.ChannelID != "33" || (identity.WorkspaceID != "" && identity.WorkspaceID != "repository-123")
		fixture.mu.Unlock()
		if denied {
			writer.WriteHeader(http.StatusForbidden)
			return
		}
		io.WriteString(writer, `{"workspace_id":"repository-123"}`)
	}))
	gate, err := workspaceaccess.New(gatePath)
	if err != nil {
		test.Fatal(err)
	}
	fixture.task = Task{ID: "task-1", WorkspaceID: "repository-123", InputRevision: "revision-1", Operation: "summarize", Destination: "source-result-1", NotBefore: time.Now().Add(-time.Second).UTC(), ExpiresAt: time.Now().Add(time.Minute).UTC()}
	fixture.source = &syntheticSource{gate: gate, path: filepath.Join(test.TempDir(), "source.json"), task: fixture.task}
	modelPath := privateHTTP(test, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, _ := io.ReadAll(request.Body)
		fixture.mu.Lock()
		fixture.requests++
		requestNumber := fixture.requests
		var modelRequest struct {
			Messages []struct {
				Role    string
				Content string
			}
		}
		json.Unmarshal(data, &modelRequest)
		for _, message := range modelRequest.Messages {
			if message.Role == "tool" {
				fixture.toolInput = message.Content
			}
		}
		if strings.Contains(string(data), `"role":"tool"`) && strings.Contains(string(data), "SYNTHETIC_PRIVATE_INPUT") {
			fixture.toolResult = true
		}
		release := fixture.release
		fixture.mu.Unlock()
		if request.URL.Path != "/api/chat" || request.Header.Get("Authorization") != "" || strings.Contains(string(data), "PUBLIC_HISTORY_SENTINEL") || strings.Contains(string(data), "PUBLIC_CHAT_CREDENTIAL") {
			test.Error("private provider crossed public boundary")
		}
		fixture.started <- struct{}{}
		if release != nil {
			select {
			case <-release:
			case <-request.Context().Done():
				return
			}
		}
		writer.Header().Set("Content-Type", "application/json")
		if fixture.modelReply != "" {
			io.WriteString(writer, fixture.modelReply)
			return
		}
		if requestNumber == 1 {
			if fixture.readPath != "" {
				json.NewEncoder(writer).Encode(map[string]any{"message": map[string]any{"tool_calls": []any{map[string]any{"function": map[string]any{"name": "read_file", "arguments": map[string]any{"path": fixture.readPath}}}}}, "done": true})
				return
			}
			io.WriteString(writer, `{"message":{"role":"assistant","content":"","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"input.txt"}}}]},"done":true}`)
			return
		}
		if fixture.finalReply != "" {
			io.WriteString(writer, fixture.finalReply)
			return
		}
		io.WriteString(writer, `{"message":{"role":"assistant","content":"SYNTHETIC_PRIVATE_RESULT"},"done_reason":"stop","done":true}`)
	}))
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	if binary := os.Getenv("PRIVATE_PROCESSING_TEST_BINARY"); binary != "" {
		executable = binary
	}
	fixture.server = Server{Access: gate, Source: fixture.source, Worker: executable, StateRoot: test.TempDir(), Poll: 5 * time.Millisecond, ModelSocket: modelPath, Model: "synthetic-local"}
	if err := os.Chmod(fixture.server.StateRoot, 0700); err != nil {
		test.Fatal(err)
	}
	return fixture
}

func serveApplication(test *testing.T, fixture *applicationFixture, identity workspaceaccess.Identity, task Task) (string, error) {
	test.Helper()
	client, peer := net.Pipe()
	defer client.Close()
	client.SetReadDeadline(time.Now().Add(5 * time.Second))
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fixture.server.ServeTask(ctx, peer, identity, task) }()
	reply, err := io.ReadAll(client)
	if err != nil {
		test.Fatal(err)
	}
	return string(reply), <-done
}

func TestApplicationJobRealLoopSourceOnly(test *testing.T) {
	fixture := newApplicationFixture(test)
	public := test.TempDir()
	publicHistory := filepath.Join(public, "history.json")
	if err := os.WriteFile(publicHistory, []byte("PUBLIC_HISTORY_SENTINEL"), 0600); err != nil {
		test.Fatal(err)
	}
	test.Setenv("HOME", public)
	test.Setenv("PICOCLAW_AGENTS_DEFAULTS_WORKSPACE", public)
	test.Setenv("HTTP_PROXY", "http://must-not-be-used.invalid")
	test.Setenv("HTTPS_PROXY", "http://must-not-be-used.invalid")
	test.Setenv("DISCORD_TOKEN", "PUBLIC_CHAT_CREDENTIAL")
	publicBus := bus.NewMessageBus()
	defer publicBus.Close()
	publicBus.PublishOutbound(context.Background(), bus.OutboundMessage{Content: "PUBLIC_STATUS_SENTINEL"})
	var publicLogs bytes.Buffer
	previousLogs := log.Writer()
	log.SetOutput(&publicLogs)
	defer log.SetOutput(previousLogs)
	reply, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err != nil || reply != "complete\n" {
		test.Fatalf("application job: status=%q err=%v requests=%d claims=%d tool=%v", reply, err, fixture.requests, fixture.source.claims, fixture.toolResult)
	}
	record := fixture.source.record()
	if record.Result != "SYNTHETIC_PRIVATE_RESULT" || record.Writes != 1 || !fixture.toolResult || fixture.requests != 2 {
		test.Fatal("real application/model/tool/source path incomplete")
	}
	entries, err := os.ReadDir(fixture.server.StateRoot)
	if err != nil || len(entries) != 0 {
		test.Fatal("private application state retained")
	}
	data, err := os.ReadFile(publicHistory)
	if err != nil || string(data) != "PUBLIC_HISTORY_SENTINEL" {
		test.Fatal("public history changed")
	}
	publicEntries, _ := os.ReadDir(public)
	if len(publicEntries) != 1 {
		test.Fatal("private state escaped to public home")
	}
	publicEvent, ok := publicBus.SubscribeOutbound(context.Background())
	if !ok || publicEvent.Content != "PUBLIC_STATUS_SENTINEL" || strings.Contains(publicLogs.String(), "SYNTHETIC_PRIVATE") {
		test.Fatal("private event or logs reached public output")
	}
	fixture.server.Source = &syntheticSource{gate: fixture.source.gate, path: fixture.source.path, task: fixture.task}
	reply, err = serveApplication(test, fixture, fixture.identity, fixture.task)
	if err != nil || reply != "complete\n" || fixture.requests != 2 || fixture.source.record().Writes != 1 {
		test.Fatal("source restart/retry duplicated execution or commit")
	}
}

func TestApplicationJobDeniesUntrustedTaskOrIdentity(test *testing.T) {
	for _, name := range []string{"sender", "pinned_workspace", "revision", "destination", "operation", "expired", "future", "id", "state_permissions", "oversized_input"} {
		test.Run(name, func(test *testing.T) {
			fixture := newApplicationFixture(test)
			identity, task := fixture.identity, fixture.task
			switch name {
			case "sender":
				identity.SenderID = "99"
			case "pinned_workspace":
				identity.WorkspaceID = "different-workspace"
			case "revision":
				task.InputRevision = "stale-revision"
			case "destination":
				task.Destination = "different-destination"
			case "operation":
				task.Operation = "export"
			case "expired":
				task.ExpiresAt = time.Now().Add(-time.Second)
			case "future":
				task.NotBefore = time.Now().Add(time.Second)
			case "id":
				task.ID = "other-task"
			case "state_permissions":
				if os.Chmod(fixture.server.StateRoot, 0755) != nil {
					test.Fatal("chmod failed")
				}
			case "oversized_input":
				fixture.source.input = strings.Repeat("a", 16385)
			}
			reply, err := serveApplication(test, fixture, identity, task)
			if err == nil || err.Error() != "unavailable" || errors.Unwrap(err) != nil || reply != "unavailable\n" || fixture.requests != 0 || fixture.source.record().Writes != 0 {
				test.Fatal("unauthorized application path ran or disclosed content")
			}
		})
	}
}

func TestApplicationJobRevocationAndDisconnect(test *testing.T) {
	for _, name := range []string{"revoked", "disconnect", "cancelled"} {
		test.Run(name, func(test *testing.T) {
			fixture := newApplicationFixture(test)
			fixture.release = make(chan struct{})
			defer close(fixture.release)
			client, peer := net.Pipe()
			defer client.Close()
			client.SetReadDeadline(time.Now().Add(4 * time.Second))
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- fixture.server.ServeTask(ctx, peer, fixture.identity, fixture.task) }()
			select {
			case <-fixture.started:
			case <-ctx.Done():
				test.Fatal("actual worker never reached local model")
			}
			switch name {
			case "revoked":
				fixture.mu.Lock()
				fixture.revoked = true
				fixture.mu.Unlock()
			case "disconnect":
				client.Close()
			case "cancelled":
				cancel()
			}
			if name != "disconnect" {
				reply, err := io.ReadAll(client)
				if err != nil || string(reply) != "unavailable\n" {
					test.Fatal("cancelled worker returned unsafe status")
				}
			}
			select {
			case err := <-done:
				if err == nil {
					test.Fatal("cancelled application succeeded")
				}
			case <-time.After(4 * time.Second):
				test.Fatal("worker termination unbounded")
			}
			entries, err := os.ReadDir(fixture.server.StateRoot)
			if err != nil || len(entries) != 0 || fixture.source.record().Writes != 0 {
				test.Fatal("cancelled private state/output retained")
			}
		})
	}
}

func TestApplicationJobSourceConcurrentClaimAndRestart(test *testing.T) {
	fixture := newApplicationFixture(test)
	fixture.release = make(chan struct{})
	client, peer := net.Pipe()
	defer client.Close()
	client.SetReadDeadline(time.Now().Add(5 * time.Second))
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fixture.server.ServeTask(ctx, peer, fixture.identity, fixture.task) }()
	select {
	case <-fixture.started:
	case <-ctx.Done():
		test.Fatal("worker did not start")
	}
	restarted := &syntheticSource{gate: fixture.source.gate, path: fixture.source.path, task: fixture.task}
	if _, err := restarted.Claim(ctx, fixture.identity, fixture.task); err == nil {
		test.Fatal("source admitted concurrent or restarted active claim")
	}
	close(fixture.release)
	reply, err := io.ReadAll(client)
	if err != nil || string(reply) != "complete\n" || <-done != nil {
		test.Fatal("first claim did not finish")
	}
	if err := restarted.Commit(ctx, fixture.identity, fixture.task, "synthetic-source-owned-claim", "SYNTHETIC_PRIVATE_RESULT"); err != nil {
		test.Fatal("idempotent commit rejected")
	}
	if err := restarted.Commit(ctx, fixture.identity, fixture.task, "synthetic-source-owned-claim", "different-result"); err == nil {
		test.Fatal("source overwrote committed result")
	}
	if restarted.record().Writes != 1 {
		test.Fatal("source committed more than once")
	}
}

func TestApplicationJobCleanupFailureRetryIsSourceIdempotent(test *testing.T) {
	if os.Geteuid() == 0 {
		test.Skip("requires non-root permission enforcement")
	}
	fixture := newApplicationFixture(test)
	fixture.source.onCommit = func() {
		entries, err := os.ReadDir(fixture.server.StateRoot)
		if err != nil || len(entries) != 1 {
			test.Error("private state absent at commit")
			return
		}
		if os.Chmod(filepath.Join(fixture.server.StateRoot, entries[0].Name(), "workspace"), 0500) != nil {
			test.Error("could not prepare cleanup failure")
		}
	}
	test.Cleanup(func() {
		entries, _ := os.ReadDir(fixture.server.StateRoot)
		for _, entry := range entries {
			os.Chmod(filepath.Join(fixture.server.StateRoot, entry.Name(), "workspace"), 0700)
		}
	})
	reply, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err == nil || err.Error() != "unavailable" || reply != "unavailable\n" || fixture.source.record().Writes != 1 {
		test.Fatal("cleanup failure lost source commit or leaked details")
	}
	fixture.server.Source = &syntheticSource{gate: fixture.source.gate, path: fixture.source.path, task: fixture.task}
	reply, err = serveApplication(test, fixture, fixture.identity, fixture.task)
	if err != nil || reply != "complete\n" || fixture.requests != 2 || fixture.source.record().Writes != 1 {
		test.Fatal("cleanup failure retry duplicated model/source work")
	}
}

func TestApplicationJobProviderFailureIsPrivate(test *testing.T) {
	fixture := newApplicationFixture(test)
	fixture.modelReply = `{"message":{"content":"SYNTHETIC_PRIVATE_RESULT"},"broken":`
	reply, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err == nil || err.Error() != "unavailable" || reply != "unavailable\n" || fixture.source.record().Writes != 0 {
		test.Fatal("provider failure escaped private boundary")
	}
}

func TestApplicationJobFullAdmittedInput(test *testing.T) {
	fixture := newApplicationFixture(test)
	fixture.source.input = strings.Repeat("a", 16384-len("DECISIVE_SUFFIX")) + "DECISIVE_SUFFIX"
	reply, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err != nil || reply != "complete\n" || fixture.toolInput != fixture.source.input {
		test.Fatal("admitted input was not fully presented to the actual model")
	}
}

func TestApplicationJobRejectsIncompleteCompletion(test *testing.T) {
	for _, name := range []string{"empty", "limit", "no_read", "failed_read"} {
		test.Run(name, func(test *testing.T) {
			fixture := newApplicationFixture(test)
			switch name {
			case "empty":
				fixture.finalReply = `{"message":{"content":""},"done":true}`
			case "limit":
				fixture.modelReply = `{"message":{"tool_calls":[{"function":{"name":"read_file","arguments":{"path":"input.txt"}}}]},"done":true}`
			case "no_read":
				fixture.modelReply = `{"message":{"content":"synthetic direct answer"},"done":true}`
			case "failed_read":
				fixture.modelReply = `{"message":{"tool_calls":[{"function":{"name":"read_file","arguments":{"path":"absent.txt"}}}]},"done":true}`
			}
			reply, err := serveApplication(test, fixture, fixture.identity, fixture.task)
			if err == nil || reply != "unavailable\n" || fixture.source.record().Writes != 0 {
				test.Fatal("incomplete private application turn committed permanently")
			}
		})
	}
}

func TestApplicationJobEncodedBoundaryRoundTrip(test *testing.T) {
	for _, text := range []string{strings.Repeat("a", 16384), strings.Repeat("<", 16384), "\n" + strings.Repeat("<", 16382) + "\t"} {
		fixture := newApplicationFixture(test)
		fixture.source.input = text
		response, err := json.Marshal(map[string]any{"message": map[string]any{"content": text}, "done_reason": "stop", "done": true})
		if err != nil {
			test.Fatal(err)
		}
		fixture.finalReply = string(response)
		reply, err := serveApplication(test, fixture, fixture.identity, fixture.task)
		if err != nil || reply != "complete\n" || fixture.toolInput != text || fixture.source.record().Result != text {
			test.Fatal("exact admitted encoded request/result did not roundtrip")
		}
	}
}

func TestApplicationJobRejectsOversizedDecodedResult(test *testing.T) {
	fixture := newApplicationFixture(test)
	response, err := json.Marshal(map[string]any{"message": map[string]any{"content": strings.Repeat("a", 16385)}, "done_reason": "stop", "done": true})
	if err != nil {
		test.Fatal(err)
	}
	fixture.finalReply = string(response)
	reply, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err == nil || reply != "unavailable\n" || fixture.source.record().Writes != 0 {
		test.Fatal("oversized decoded private result committed")
	}
}

func TestApplicationJobRejectsSynthesizedAsyncFallback(test *testing.T) {
	fixture := newApplicationFixture(test)
	fixture.finalReply = `{"message":{"content":"I launched a background subagent and will post results later."},"done_reason":"stop","done":true}`
	reply, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err == nil || reply != "unavailable\n" || fixture.source.record().Writes != 0 || !fixture.toolResult || fixture.requests != 3 {
		test.Fatal("synthesized async fallback was accepted after successful input read")
	}
}

func TestApplicationJobCompletionProvenance(test *testing.T) {
	for _, reply := range []string{
		`{"message":{"content":"missing terminal"},"done_reason":"stop"}`,
		`{"message":{"content":"nonterminal"},"done_reason":"stop","done":false}`,
		`{"message":{"content":"null terminal"},"done_reason":"stop","done":null}`,
		`{"message":{"content":"missing reason"},"done":true}`,
		`{"message":{"content":"partial"},"done_reason":"length","done":true}`,
		`{"message":{"thinking":"internal reasoning"},"done_reason":"stop","done":true}`,
		`{"message":{"reasoning":"internal reasoning"},"done_reason":"stop","done":true}`,
	} {
		test.Run(reply, func(test *testing.T) {
			fixture := newApplicationFixture(test)
			fixture.finalReply = reply
			status, err := serveApplication(test, fixture, fixture.identity, fixture.task)
			if err == nil || status != "unavailable\n" || fixture.source.record().Writes != 0 || !fixture.toolResult {
				test.Fatal("untrusted completion committed")
			}
		})
	}
}

func TestApplicationJobNormalizedInputRead(test *testing.T) {
	fixture := newApplicationFixture(test)
	fixture.readPath = "./input.txt"
	status, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err != nil || status != "complete\n" || fixture.source.record().Writes != 1 {
		test.Fatal("equivalent contained input read rejected")
	}
}

func TestApplicationJobUTF8SampleBoundary(test *testing.T) {
	fixture := newApplicationFixture(test)
	fixture.source.input = strings.Repeat("a", 4095) + "🌍tail"
	status, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err != nil || status != "complete\n" || fixture.toolInput != fixture.source.input {
		test.Fatal("valid admitted UTF-8 input rejected or altered")
	}
}

func TestApplicationJobOversizedProviderBody(test *testing.T) {
	fixture := newApplicationFixture(test)
	fixture.finalReply = `{"message":{"content":"small"},"padding":"` + strings.Repeat("a", 128<<10) + `","done_reason":"stop","done":true}`
	status, err := serveApplication(test, fixture, fixture.identity, fixture.task)
	if err == nil || status != "unavailable\n" || fixture.source.record().Writes != 0 {
		test.Fatal("oversized provider body committed")
	}
}
