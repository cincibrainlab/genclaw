package routing

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
)

func TestRealAgentPoolPropagatesSessionLoadError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SCICLAW_HOME", filepath.Join(home, "user"))
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = filepath.Join(home, "workspace")
	cfg.Agents.Defaults.Provider = "vllm"
	cfg.Agents.Defaults.Model = "test"
	cfg.Providers.VLLM.APIBase = "http://127.0.0.1:1"
	cfg.Providers.VLLM.APIKey = "test-key"
	dir := filepath.Join(paths.WorkspaceStateDir(cfg.WorkspacePath()), "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "chat.json")
	if err := os.WriteFile(name, []byte("invalid history"), 0600); err != nil {
		t.Fatal(err)
	}
	pool := NewAgentLoopPool(cfg, bus.NewMessageBus())
	defer pool.Close()
	err := pool.Dispatch(context.Background(), LoopTarget{Workspace: cfg.WorkspacePath()}, bus.InboundMessage{SessionKey: "chat"})
	if err == nil || !strings.Contains(err.Error(), "session initialization") {
		t.Fatalf("expected session initialization error, got %v", err)
	}
	data, err := os.ReadFile(name)
	if err != nil || string(data) != "invalid history" {
		t.Fatalf("history overwritten: %q, %v", data, err)
	}
}

func TestRealAgentPoolReportsSessionInitializationFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SCICLAW_HOME", filepath.Join(home, "visible"))
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Model = "gpt-4o"
	cfg.Providers.OpenAI.APIKey = "test"
	workspace := filepath.Join(home, "external")
	dir := paths.WorkspaceStateDir(workspace)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions"), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	pool := NewAgentLoopPool(cfg, bus.NewMessageBus())
	defer pool.Close()
	target := LoopTarget{Workspace: workspace}
	if _, err := pool.ResolveJobHandler(context.Background(), target); err == nil || !strings.Contains(err.Error(), "session initialization") {
		t.Fatalf("route failed silently: %v", err)
	}
	if _, err := pool.ResolveSideLaneJobHandler(context.Background(), target); err == nil || !strings.Contains(err.Error(), "session initialization") {
		t.Fatalf("side lane failed silently: %v", err)
	}
}

type fakeHandler struct {
	received chan bus.InboundMessage
}

type stoppableRunner struct{ stopped chan struct{} }

func (*stoppableRunner) HandleInbound(context.Context, bus.InboundMessage) {}
func (*stoppableRunner) RunJob(context.Context, bus.InboundMessage, func(string, string)) (string, error) {
	return "", nil
}
func (r *stoppableRunner) Stop() { close(r.stopped) }

func TestAbandonedFactoriesDisposeTheirRunners(t *testing.T) {
	for _, side := range []bool{false, true} {
		t.Run(fmt.Sprint(side), func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			runner := &stoppableRunner{stopped: make(chan struct{})}
			factory := func(LoopTarget) (JobRunner, error) {
				close(started)
				<-release
				return runner, nil
			}
			pool := NewAgentLoopPoolWithFactories(func(t LoopTarget) (inboundHandler, error) { return factory(t) }, factory)
			defer pool.Close()
			ctx, cancel := context.WithCancel(context.Background())
			result := make(chan error, 1)
			go func() {
				if side {
					_, err := pool.ResolveBTWJobHandler(ctx, LoopTarget{Workspace: "/tmp/discard"})
					result <- err
				} else {
					_, err := pool.ResolveJobHandler(ctx, LoopTarget{Workspace: "/tmp/discard"})
					result <- err
				}
			}()
			<-started
			cancel()
			<-result
			close(release)
			select {
			case <-runner.stopped:
			case <-time.After(time.Second):
				t.Fatal("abandoned runner not stopped")
			}
			if pool.Size() != 0 {
				t.Fatal("abandoned runner registered")
			}
		})
	}
}

func TestPoolCloseReleasesCreationWaiters(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		close(started)
		<-release
		return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
	})
	defer close(release)
	result := make(chan error, 1)
	target := LoopTarget{Workspace: t.TempDir()}
	go func() {
		result <- pool.Dispatch(context.Background(), target, bus.InboundMessage{})
	}()
	<-started
	pool.Close()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("closed pool accepted dispatch")
		}
	case <-time.After(time.Second):
		t.Fatal("pool close did not release creation waiter")
	}
}

func TestPoolDoesNotRegisterAbandonedCreation(t *testing.T) {
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		close(started)
		<-release
		defer close(finished)
		return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
	})
	defer pool.Close()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 2)
	target := LoopTarget{Workspace: t.TempDir()}
	go func() { result <- pool.Dispatch(ctx, target, bus.InboundMessage{}) }()
	<-started
	go func() { result <- pool.Dispatch(ctx, target, bus.InboundMessage{}) }()
	deadline := time.After(time.Second)
	for {
		pool.mu.Lock()
		waiters := len(pool.creating[target.key()].waiters)
		pool.mu.Unlock()
		if waiters == 2 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("second waiter did not join")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	cancel()
	<-result
	<-result
	close(release)
	<-finished
	deadline = time.After(time.Second)
	for {
		pool.mu.Lock()
		creating := len(pool.creating)
		pool.mu.Unlock()
		if creating == 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("creation did not finish")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	if got := pool.Size(); got != 0 {
		t.Fatalf("abandoned creation registered %d loops", got)
	}
}

func (h *fakeHandler) HandleInbound(_ context.Context, msg bus.InboundMessage) {
	h.received <- msg
}

// cancelAfterGetOrCreateCtx cancels at Dispatch's post-getOrCreate ctx.Err check.
type cancelAfterGetOrCreateCtx struct {
	context.Context
	cancel      context.CancelFunc
	mu          sync.Mutex
	calls       int
	cancelOnErr int
}

func (c *cancelAfterGetOrCreateCtx) Err() error {
	c.mu.Lock()
	c.calls++
	calls := c.calls
	c.mu.Unlock()
	if calls >= c.cancelOnErr {
		c.cancel()
		return context.Canceled
	}
	return nil
}

func TestDispatchCancellationBeforeEnqueueReleasesUnusedLoop(t *testing.T) {
	pool := NewAgentLoopPoolWithFactory(func(LoopTarget) (inboundHandler, error) {
		return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
	})
	defer pool.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wrapped := &cancelAfterGetOrCreateCtx{Context: ctx, cancel: cancel, cancelOnErr: 4}
	target := LoopTarget{Workspace: t.TempDir()}
	err := pool.Dispatch(wrapped, target, bus.InboundMessage{})
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if got := pool.Size(); got != 0 {
		t.Fatalf("cancellation before enqueue retained %d unused loops", got)
	}
}

func TestFreshCallerDoesNotInheritAbandonedCancellation(t *testing.T) {
	pool := NewAgentLoopPoolWithFactory(func(LoopTarget) (inboundHandler, error) {
		return &stoppableRunner{stopped: make(chan struct{})}, nil
	})
	defer pool.Close()
	target := LoopTarget{Workspace: t.TempDir()}
	target = target.normalized()
	key := target.key()
	oldCtx, oldCancel := context.WithCancel(context.Background())
	oldCancel()
	inflight := &inflightCreation{done: make(chan struct{}), waiters: make(map[*creationWaiter]struct{})}
	inflight.waiters[&creationWaiter{ctx: oldCtx}] = struct{}{}
	pool.mu.Lock()
	pool.creating[key] = inflight
	pool.mu.Unlock()

	// Complete abandoned creation; leave the canceled waiter registered before it drains.
	pool.create(target, key, inflight)
	if inflight.err != context.Canceled {
		t.Fatalf("expected abandoned creation to be canceled, got %v", inflight.err)
	}
	if _, err := pool.ResolveJobHandler(context.Background(), target); err != nil {
		t.Fatalf("fresh live caller inherited abandoned cancellation: %v", err)
	}
}

func TestPoolBorrowersRetainOnlyAcceptedUse(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		t.Run(fmt.Sprint(accepted), func(t *testing.T) {
			runner := &stoppableRunner{stopped: make(chan struct{})}
			pool := NewAgentLoopPoolWithFactory(func(LoopTarget) (inboundHandler, error) { return runner, nil })
			defer pool.Close()
			target := LoopTarget{Workspace: t.TempDir()}
			first, err := pool.getOrCreate(context.Background(), target)
			if err != nil {
				t.Fatal(err)
			}
			second, err := pool.getOrCreate(context.Background(), target)
			if err != nil {
				t.Fatal(err)
			}
			pool.finishUse(target.key(), first, false)
			if pool.Size() != 1 {
				t.Fatal("canceled borrower disposed competing borrower")
			}
			select {
			case <-runner.stopped:
				t.Fatal("handler stopped with live borrower")
			default:
			}
			pool.finishUse(target.key(), second, accepted)
			if accepted {
				if pool.Size() != 1 {
					t.Fatal("accepted use was not retained")
				}
				select {
				case <-runner.stopped:
					t.Fatal("accepted handler stopped")
				default:
				}
			} else {
				if pool.Size() != 0 {
					t.Fatal("unused handler retained")
				}
				select {
				case <-runner.stopped:
				default:
					t.Fatal("unused handler not stopped")
				}
			}
		})
	}
}

func TestUnsupportedJobResolutionReleasesUnusedLoop(t *testing.T) {
	pool := NewAgentLoopPoolWithFactory(func(LoopTarget) (inboundHandler, error) {
		return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
	})
	defer pool.Close()
	if _, err := pool.ResolveJobHandler(context.Background(), LoopTarget{Workspace: t.TempDir()}); err == nil {
		t.Fatal("unsupported job handler accepted")
	}
	if pool.Size() != 0 {
		t.Fatal("unsupported job handler retained")
	}
}

type blockingJobHandler struct {
	inboundStarted chan struct{}
	jobStarted     chan struct{}
	release        chan struct{}
}

func (h *blockingJobHandler) HandleInbound(_ context.Context, _ bus.InboundMessage) {
	close(h.inboundStarted)
	<-h.release
}

func (h *blockingJobHandler) RunJob(_ context.Context, _ bus.InboundMessage, _ func(phase, detail string)) (string, error) {
	close(h.jobStarted)
	return "done", nil
}

func TestAgentLoopPool_ReusesWorkspaceHandler(t *testing.T) {
	created := 0
	handlers := map[string]*fakeHandler{}

	pool := NewAgentLoopPoolWithFactory(func(target LoopTarget) (inboundHandler, error) {
		created++
		h := &fakeHandler{received: make(chan bus.InboundMessage, 8)}
		handlers[target.key()] = h
		return h, nil
	})
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	msg1 := bus.InboundMessage{Channel: "discord", ChatID: "1", SessionKey: "s1"}
	msg2 := bus.InboundMessage{Channel: "discord", ChatID: "1", SessionKey: "s2"}
	target := LoopTarget{Workspace: "/tmp/ws-a"}
	if err := pool.Dispatch(ctx, target, msg1); err != nil {
		t.Fatalf("dispatch msg1: %v", err)
	}
	if err := pool.Dispatch(ctx, target, msg2); err != nil {
		t.Fatalf("dispatch msg2: %v", err)
	}

	h := handlers[target.key()]
	if h == nil {
		t.Fatal("expected handler for workspace")
	}

	select {
	case <-h.received:
	case <-ctx.Done():
		t.Fatal("timed out waiting for first message")
	}
	select {
	case <-h.received:
	case <-ctx.Done():
		t.Fatal("timed out waiting for second message")
	}

	if created != 1 {
		t.Fatalf("expected 1 handler creation, got %d", created)
	}
	if pool.Size() != 1 {
		t.Fatalf("expected pool size 1, got %d", pool.Size())
	}
}

func TestAgentLoopPool_CreatesDistinctWorkspaceHandlers(t *testing.T) {
	created := 0
	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		created++
		return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
	})
	defer pool.Close()

	ctx := context.Background()
	if err := pool.Dispatch(ctx, LoopTarget{Workspace: "/tmp/ws-a"}, bus.InboundMessage{}); err != nil {
		t.Fatalf("dispatch ws-a: %v", err)
	}
	if err := pool.Dispatch(ctx, LoopTarget{Workspace: "/tmp/ws-b"}, bus.InboundMessage{}); err != nil {
		t.Fatalf("dispatch ws-b: %v", err)
	}

	if created != 2 {
		t.Fatalf("expected 2 handler creations, got %d", created)
	}
	if pool.Size() != 2 {
		t.Fatalf("expected pool size 2, got %d", pool.Size())
	}
}

func TestAgentLoopPool_ClosePreventsDispatch(t *testing.T) {
	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
	})
	pool.Close()

	err := pool.Dispatch(context.Background(), LoopTarget{Workspace: "/tmp/ws-a"}, bus.InboundMessage{})
	if err == nil {
		t.Fatal("expected error after pool close")
	}
}

func TestAgentLoopPool_SameWorkspaceDifferentRuntimeCreatesDistinctHandlers(t *testing.T) {
	created := 0
	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		created++
		return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
	})
	defer pool.Close()

	ctx := context.Background()
	cloud := LoopTarget{Workspace: "/tmp/ws-a", Runtime: RuntimeProfile{Mode: "cloud"}}
	phi := LoopTarget{
		Workspace: "/tmp/ws-a",
		Runtime: RuntimeProfile{
			Mode:         "phi",
			LocalBackend: "ollama",
			LocalModel:   "qwen3.5:4b",
		},
	}
	if err := pool.Dispatch(ctx, cloud, bus.InboundMessage{}); err != nil {
		t.Fatalf("dispatch cloud target: %v", err)
	}
	if err := pool.Dispatch(ctx, phi, bus.InboundMessage{}); err != nil {
		t.Fatalf("dispatch phi target: %v", err)
	}

	if created != 2 {
		t.Fatalf("expected 2 handler creations, got %d", created)
	}
	if pool.Size() != 2 {
		t.Fatalf("expected pool size 2, got %d", pool.Size())
	}
}

func TestAgentLoopPool_SlowFactoryDoesNotHoldMutex(t *testing.T) {
	var (
		createdMu sync.Mutex
		created   int
		startOnce sync.Once
	)
	factoryStarted := make(chan struct{})
	releaseFactory := make(chan struct{})

	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		createdMu.Lock()
		created++
		createdMu.Unlock()
		startOnce.Do(func() { close(factoryStarted) })
		<-releaseFactory
		return &fakeHandler{received: make(chan bus.InboundMessage, 8)}, nil
	})
	defer pool.Close()

	target := LoopTarget{Workspace: "/tmp/ws-a"}
	errCh := make(chan error, 2)
	go func() {
		errCh <- pool.Dispatch(context.Background(), target, bus.InboundMessage{SessionKey: "s1"})
	}()
	go func() {
		errCh <- pool.Dispatch(context.Background(), target, bus.InboundMessage{SessionKey: "s2"})
	}()

	select {
	case <-factoryStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for factory start")
	}

	sizeDone := make(chan struct{})
	go func() {
		_ = pool.Size()
		close(sizeDone)
	}()
	select {
	case <-sizeDone:
	case <-time.After(time.Second):
		t.Fatal("pool mutex is blocked while factory is in progress")
	}

	close(releaseFactory)
	for i := 0; i < 2; i++ {
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("dispatch %d failed: %v", i+1, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for dispatch %d", i+1)
		}
	}

	createdMu.Lock()
	gotCreated := created
	createdMu.Unlock()
	if gotCreated != 1 {
		t.Fatalf("expected exactly 1 handler creation, got %d", gotCreated)
	}
	if pool.Size() != 1 {
		t.Fatalf("expected pool size 1, got %d", pool.Size())
	}
}

func TestAgentLoopPool_FactoryPanicDoesNotLeakInflight(t *testing.T) {
	var (
		mu    sync.Mutex
		calls int
	)

	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		mu.Lock()
		calls++
		call := calls
		mu.Unlock()
		if call == 1 {
			panic("factory boom")
		}
		return &fakeHandler{received: make(chan bus.InboundMessage, 8)}, nil
	})
	defer pool.Close()

	target := LoopTarget{Workspace: "/tmp/ws-panic"}
	panicDone := make(chan struct{})
	go func() {
		defer close(panicDone)
		defer func() {
			_ = recover()
		}()
		_ = pool.Dispatch(context.Background(), target, bus.InboundMessage{SessionKey: "panic"})
	}()

	select {
	case <-panicDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for panic dispatch to return")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := pool.Dispatch(ctx, target, bus.InboundMessage{SessionKey: "ok"}); err != nil {
		t.Fatalf("dispatch after panic failed: %v", err)
	}

	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls < 2 {
		t.Fatalf("expected factory to be retried after panic, got %d calls", gotCalls)
	}
	if pool.Size() != 1 {
		t.Fatalf("expected pool size 1 after retry, got %d", pool.Size())
	}
}

func TestAgentLoopPool_SerializesDispatchAndRunJobOnSameHandler(t *testing.T) {
	handler := &blockingJobHandler{
		inboundStarted: make(chan struct{}),
		jobStarted:     make(chan struct{}),
		release:        make(chan struct{}),
	}
	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		return handler, nil
	})
	defer pool.Close()

	target := LoopTarget{Workspace: "/tmp/ws-serial"}
	if err := pool.Dispatch(context.Background(), target, bus.InboundMessage{SessionKey: "queued"}); err != nil {
		t.Fatalf("dispatch queued message: %v", err)
	}

	select {
	case <-handler.inboundStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for queued dispatch to start")
	}

	runner, err := pool.ResolveJobHandler(context.Background(), target)
	if err != nil {
		t.Fatalf("ResolveJobHandler: %v", err)
	}

	jobDone := make(chan error, 1)
	go func() {
		_, runErr := runner.RunJob(context.Background(), bus.InboundMessage{SessionKey: "job"}, nil)
		jobDone <- runErr
	}()

	select {
	case <-handler.jobStarted:
		t.Fatal("background job started before queued dispatch released the shared handler")
	case <-time.After(150 * time.Millisecond):
	}

	close(handler.release)

	select {
	case <-handler.jobStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for background job to start after release")
	}

	select {
	case err := <-jobDone:
		if err != nil {
			t.Fatalf("RunJob: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for background job to finish")
	}
}

func TestAgentLoopPool_ResolveSideLaneJobHandlerUsesConfiguredFactory(t *testing.T) {
	expected := &blockingJobHandler{
		inboundStarted: make(chan struct{}),
		jobStarted:     make(chan struct{}),
		release:        make(chan struct{}),
	}
	target := LoopTarget{Workspace: "/tmp/ws-side-lane"}
	pool := NewAgentLoopPoolWithFactories(
		func(_ LoopTarget) (inboundHandler, error) {
			return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
		},
		func(got LoopTarget) (JobRunner, error) {
			if got.normalized() != target.normalized() {
				t.Fatalf("unexpected target: %#v", got)
			}
			return expected, nil
		},
	)
	defer pool.Close()

	runner, err := pool.ResolveSideLaneJobHandler(context.Background(), target)
	if err != nil {
		t.Fatalf("ResolveSideLaneJobHandler: %v", err)
	}
	if runner != expected {
		t.Fatalf("expected configured side-lane runner, got %T", runner)
	}
}

func TestAgentLoopPool_ResolveBTWJobHandlerDelegatesToSideLane(t *testing.T) {
	expected := &blockingJobHandler{
		inboundStarted: make(chan struct{}),
		jobStarted:     make(chan struct{}),
		release:        make(chan struct{}),
	}
	pool := NewAgentLoopPoolWithFactories(
		func(_ LoopTarget) (inboundHandler, error) {
			return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
		},
		func(_ LoopTarget) (JobRunner, error) {
			return expected, nil
		},
	)
	defer pool.Close()

	runner, err := pool.ResolveBTWJobHandler(context.Background(), LoopTarget{Workspace: "/tmp/ws-btw"})
	if err != nil {
		t.Fatalf("ResolveBTWJobHandler: %v", err)
	}
	if runner != expected {
		t.Fatalf("expected /btw resolver to delegate to side-lane runner, got %T", runner)
	}
}

func TestAgentLoopPool_ResolveExternalReadOnlyJobHandlerLegacyAliasDelegatesToBTW(t *testing.T) {
	expected := &blockingJobHandler{
		inboundStarted: make(chan struct{}),
		jobStarted:     make(chan struct{}),
		release:        make(chan struct{}),
	}
	pool := NewAgentLoopPoolWithFactories(
		func(_ LoopTarget) (inboundHandler, error) {
			return &fakeHandler{received: make(chan bus.InboundMessage, 1)}, nil
		},
		func(_ LoopTarget) (JobRunner, error) {
			return expected, nil
		},
	)
	defer pool.Close()

	runner, err := pool.ResolveExternalReadOnlyJobHandler(context.Background(), LoopTarget{Workspace: "/tmp/ws-legacy"})
	if err != nil {
		t.Fatalf("ResolveExternalReadOnlyJobHandler: %v", err)
	}
	if runner != expected {
		t.Fatalf("expected legacy resolver to delegate to /btw side-lane runner, got %T", runner)
	}
}
