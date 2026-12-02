package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/phi"
	"github.com/sipeed/picoclaw/pkg/providers"
)

type inboundHandler interface {
	HandleInbound(context.Context, bus.InboundMessage)
}

type JobRunner interface {
	inboundHandler
	RunJob(context.Context, bus.InboundMessage, func(phase, detail string)) (string, error)
}

type LoopTarget struct {
	Workspace string
	Runtime   RuntimeProfile
}

func (t LoopTarget) normalized() LoopTarget {
	return LoopTarget{
		Workspace: filepath.Clean(strings.TrimSpace(t.Workspace)),
		Runtime:   t.Runtime.normalized(),
	}
}

func (t LoopTarget) key() string {
	n := t.normalized()
	return n.Workspace + "\x00" + n.Runtime.Key()
}

type loopFactory func(target LoopTarget) (inboundHandler, error)
type jobRunnerFactory func(target LoopTarget) (JobRunner, error)

type loopEntry struct {
	handler   inboundHandler
	inbound   chan bus.InboundMessage
	cancel    context.CancelFunc
	runMu     sync.Mutex
	borrowers int
	accepted  bool
}

type inflightCreation struct {
	done    chan struct{}
	entry   *loopEntry
	err     error
	waiters map[*creationWaiter]struct{}
}

type creationWaiter struct{ ctx context.Context }

// AgentLoopPool keeps one agent loop per workspace and reuses it.
type AgentLoopPool struct {
	mu                 sync.Mutex
	loops              map[string]*loopEntry
	creating           map[string]*inflightCreation
	closed             bool
	done               chan struct{}
	wg                 sync.WaitGroup
	factory            loopFactory
	sideLaneJobFactory jobRunnerFactory
}

// LoopSetupFunc is an optional callback invoked on each new AgentLoop created by the pool.
type LoopSetupFunc func(al *agent.AgentLoop)

func NewAgentLoopPool(cfg *config.Config, msgBus *bus.MessageBus, setup ...LoopSetupFunc) *AgentLoopPool {
	return NewAgentLoopPoolWithFactories(
		func(target LoopTarget) (inboundHandler, error) {
			cloned, err := cloneConfigForTarget(cfg, target)
			if err != nil {
				return nil, err
			}
			loopProvider, err := providers.CreateProvider(cloned)
			if err != nil {
				return nil, fmt.Errorf("creating provider for route target: %w", err)
			}
			al := agent.NewAgentLoop(cloned, msgBus, loopProvider)
			if err := al.InitializationError(); err != nil {
				al.Stop()
				return nil, err
			}
			for _, fn := range setup {
				fn(al)
			}
			return al, nil
		},
		func(target LoopTarget) (JobRunner, error) {
			cloned, err := cloneConfigForTarget(cfg, target)
			if err != nil {
				return nil, err
			}
			loopProvider, err := providers.CreateProvider(cloned)
			if err != nil {
				return nil, fmt.Errorf("creating provider for route target: %w", err)
			}
			al := agent.NewAgentLoopWithOptions(cloned, msgBus, loopProvider, agent.LoopOptions{
				ToolProfile: agent.ToolProfileSideLane,
			})
			if err := al.InitializationError(); err != nil {
				al.Stop()
				return nil, err
			}
			for _, fn := range setup {
				fn(al)
			}
			return al, nil
		},
	)
}

func NewAgentLoopPoolWithFactory(factory loopFactory) *AgentLoopPool {
	return NewAgentLoopPoolWithFactories(factory, nil)
}

func NewAgentLoopPoolWithFactories(factory loopFactory, sideLane jobRunnerFactory) *AgentLoopPool {
	return &AgentLoopPool{
		loops:              map[string]*loopEntry{},
		creating:           map[string]*inflightCreation{},
		done:               make(chan struct{}),
		factory:            factory,
		sideLaneJobFactory: sideLane,
	}
}

func (p *AgentLoopPool) Dispatch(ctx context.Context, target LoopTarget, msg bus.InboundMessage) error {
	target = target.normalized()
	key := target.key()
	entry, err := p.getOrCreate(ctx, target)
	if err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		p.finishUse(key, entry, false)
		return err
	}
	select {
	case entry.inbound <- msg:
		p.finishUse(key, entry, true)
		return nil
	case <-ctx.Done():
		p.finishUse(key, entry, false)
		return ctx.Err()
	}
}

func (p *AgentLoopPool) Size() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.loops)
}

func (p *AgentLoopPool) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	close(p.done)

	entries := make([]*loopEntry, 0, len(p.loops))
	for _, e := range p.loops {
		entries = append(entries, e)
	}
	p.mu.Unlock()

	for _, e := range entries {
		e.cancel()
	}
	p.wg.Wait()
}

func (p *AgentLoopPool) ResolveJobHandler(ctx context.Context, target LoopTarget) (JobRunner, error) {
	target = target.normalized()
	key := target.key()
	entry, err := p.getOrCreate(ctx, target)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		p.finishUse(key, entry, false)
		return nil, err
	}
	if _, ok := entry.handler.(JobRunner); !ok {
		p.finishUse(key, entry, false)
		return nil, fmt.Errorf("agent loop for %s does not support background jobs", target.Workspace)
	}
	p.finishUse(key, entry, true)
	return entry, nil
}

func (p *AgentLoopPool) ResolveSideLaneJobHandler(ctx context.Context, target LoopTarget) (JobRunner, error) {
	if p.sideLaneJobFactory == nil {
		return nil, fmt.Errorf("side-lane job runner is not configured")
	}
	return ResolveJobRunner(ctx, p.done, func() (JobRunner, error) { return p.sideLaneJobFactory(target.normalized()) })
}

// ResolveJobRunner allows a caller to abandon a blocking factory without leaking its eventual result.
func ResolveJobRunner(ctx context.Context, shutdown <-chan struct{}, factory func() (JobRunner, error)) (JobRunner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-shutdown:
		return nil, fmt.Errorf("agent loop pool is closed")
	default:
	}
	type result struct {
		runner JobRunner
		err    error
	}
	results := make(chan result)
	go func() {
		var runner JobRunner
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("job runner factory panicked: %v", r)
				}
			}()
			runner, err = factory()
		}()
		select {
		case results <- result{runner, err}:
		case <-ctx.Done():
			if stopper, ok := runner.(interface{ Stop() }); ok {
				stopper.Stop()
			}
		case <-shutdown:
			if stopper, ok := runner.(interface{ Stop() }); ok {
				stopper.Stop()
			}
		}
	}()
	select {
	case r := <-results:
		if err := ctx.Err(); err != nil {
			if stopper, ok := r.runner.(interface{ Stop() }); ok {
				stopper.Stop()
			}
			return nil, err
		}
		select {
		case <-shutdown:
			if stopper, ok := r.runner.(interface{ Stop() }); ok {
				stopper.Stop()
			}
			return nil, fmt.Errorf("agent loop pool is closed")
		default:
		}
		if r.err != nil {
			if stopper, ok := r.runner.(interface{ Stop() }); ok {
				stopper.Stop()
			}
			return nil, r.err
		}
		return r.runner, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-shutdown:
		return nil, fmt.Errorf("agent loop pool is closed")
	}
}

// ResolveBTWJobHandler is the explicit /btw side-lane resolver.
func (p *AgentLoopPool) ResolveBTWJobHandler(ctx context.Context, target LoopTarget) (JobRunner, error) {
	return p.ResolveSideLaneJobHandler(ctx, target)
}

// ResolveExternalReadOnlyJobHandler is a legacy alias for the pre-queue
// scheduler naming. New call sites should resolve the explicit /btw side lane.
func (p *AgentLoopPool) ResolveExternalReadOnlyJobHandler(ctx context.Context, target LoopTarget) (JobRunner, error) {
	return p.ResolveBTWJobHandler(ctx, target)
}

func (e *loopEntry) HandleInbound(ctx context.Context, msg bus.InboundMessage) {
	e.runMu.Lock()
	defer e.runMu.Unlock()
	e.handler.HandleInbound(ctx, msg)
}

func (e *loopEntry) RunJob(ctx context.Context, msg bus.InboundMessage, onProgress func(phase, detail string)) (string, error) {
	runner, ok := e.handler.(JobRunner)
	if !ok {
		return "", fmt.Errorf("agent loop does not support background jobs")
	}
	e.runMu.Lock()
	defer e.runMu.Unlock()
	return runner.RunJob(ctx, msg, onProgress)
}

func (p *AgentLoopPool) getOrCreate(ctx context.Context, target LoopTarget) (*loopEntry, error) {
	target = target.normalized()
	key := target.key()

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return nil, fmt.Errorf("agent loop pool is closed")
		}
		if e, ok := p.loops[key]; ok {
			e.borrowers++
			p.mu.Unlock()
			return e, nil
		}
		inflight, ok := p.creating[key]
		if !ok {
			inflight = &inflightCreation{done: make(chan struct{}), waiters: make(map[*creationWaiter]struct{})}
			p.creating[key] = inflight
			go p.create(target, key, inflight)
		}
		waiter := &creationWaiter{ctx: ctx}
		inflight.waiters[waiter] = struct{}{}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-p.done:
		case <-inflight.done:
		}
		p.mu.Lock()
		delete(inflight.waiters, waiter)
		err := ctx.Err()
		if err == nil && p.closed {
			err = fmt.Errorf("agent loop pool is closed")
		}
		if err == nil {
			err = inflight.err
		}
		entry := inflight.entry
		if err == nil && entry != nil {
			entry.borrowers++
		}
		var abandoned *loopEntry
		if len(inflight.waiters) == 0 && p.creating[key] == inflight {
			select {
			case <-inflight.done:
				delete(p.creating, key)
				if entry != nil && !entry.accepted && entry.borrowers == 0 && p.loops[key] == entry {
					delete(p.loops, key)
					entry.cancel()
					abandoned = entry
				}
			default:
			}
		}
		p.mu.Unlock()
		if abandoned != nil {
			if stopper, ok := abandoned.handler.(interface{ Stop() }); ok {
				stopper.Stop()
			}
		}
		if err != nil {
			return nil, err
		}
		if entry != nil {
			return entry, nil
		}
	}
}

func (p *AgentLoopPool) finishUse(key string, entry *loopEntry, accepted bool) {
	p.mu.Lock()
	entry.borrowers--
	entry.accepted = entry.accepted || accepted
	inflight := p.creating[key]
	waiting := inflight != nil && inflight.entry == entry && len(inflight.waiters) != 0
	abandoned := p.loops[key] == entry && !entry.accepted && entry.borrowers == 0 && !waiting
	if abandoned {
		delete(p.loops, key)
		entry.cancel()
	}
	p.mu.Unlock()
	if abandoned {
		if stopper, ok := entry.handler.(interface{ Stop() }); ok {
			stopper.Stop()
		}
	}
}

func (p *AgentLoopPool) create(target LoopTarget, key string, inflight *inflightCreation) {
	var (
		handler    inboundHandler
		factoryErr error
	)
	func() {
		defer func() {
			if r := recover(); r != nil {
				factoryErr = fmt.Errorf("agent loop factory panicked: %v", r)
			}
		}()
		handler, factoryErr = p.factory(target)
	}()
	var (
		entry       *loopEntry
		workerCtx   context.Context
		startWorker bool
	)
	if factoryErr == nil {
		var cancel context.CancelFunc
		workerCtx, cancel = context.WithCancel(context.Background())
		entry = &loopEntry{
			handler: handler,
			inbound: make(chan bus.InboundMessage, 64),
			cancel:  cancel,
		}
	}

	p.mu.Lock()
	abandoned := false
	if factoryErr == nil && p.closed {
		factoryErr = fmt.Errorf("agent loop pool is closed")
	}
	if factoryErr == nil {
		interested := false
		for waiter := range inflight.waiters {
			if waiter.ctx.Err() == nil {
				interested = true
				break
			}
		}
		if !interested {
			factoryErr = context.Canceled
			abandoned = true
		}
	}
	if factoryErr == nil {
		p.loops[key] = entry
		p.wg.Add(1)
		inflight.entry = entry
		startWorker = true
	} else {
		inflight.err = factoryErr
		if entry != nil {
			entry.cancel()
		}
	}
	close(inflight.done)
	if p.creating[key] == inflight && (len(inflight.waiters) == 0 || abandoned) {
		delete(p.creating, key)
	}
	p.mu.Unlock()

	if factoryErr != nil {
		if stopper, ok := handler.(interface{ Stop() }); ok {
			stopper.Stop()
		}
	}
	if startWorker {
		go func() {
			defer p.wg.Done()
			for {
				select {
				case <-workerCtx.Done():
					return
				case msg := <-entry.inbound:
					entry.HandleInbound(workerCtx, msg)
				}
			}
		}()
	}
}

func CloneConfigForTarget(cfg *config.Config, target LoopTarget) (*config.Config, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config is nil")
	}
	target = target.normalized()
	payload, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("marshal config: %w", err)
	}
	cloned := config.DefaultConfig()
	if err := json.Unmarshal(payload, cloned); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	cloned.Agents.Defaults.Workspace = target.Workspace
	cloned.Agents.Defaults.Mode = target.Runtime.Mode
	cloned.Agents.Defaults.LocalBackend = target.Runtime.LocalBackend
	cloned.Agents.Defaults.LocalModel = target.Runtime.LocalModel
	cloned.Agents.Defaults.LocalPreset = target.Runtime.LocalPreset

	if err := validateLocalRouteRuntime(cloned); err != nil {
		return nil, err
	}
	return cloned, nil
}

func cloneConfigForTarget(cfg *config.Config, target LoopTarget) (*config.Config, error) {
	return CloneConfigForTarget(cfg, target)
}

func validateLocalRouteRuntime(cfg *config.Config) error {
	if cfg.EffectiveMode() != config.ModePhi {
		return nil
	}

	backend := strings.TrimSpace(strings.ToLower(cfg.Agents.Defaults.LocalBackend))
	model := strings.TrimSpace(cfg.Agents.Defaults.LocalModel)
	if backend == "" || model == "" {
		return fmt.Errorf("local PHI route requires local_backend and local_model")
	}

	status := phi.CheckBackend(backend)
	if !status.Installed || !status.Running {
		detail := strings.TrimSpace(status.Error)
		if detail == "" {
			detail = "backend is not available"
		}
		return fmt.Errorf("local backend %q unavailable: %s", backend, detail)
	}

	if backend == config.BackendOllama && !phi.CheckModelReady(model) {
		return fmt.Errorf("local model %q is not available in Ollama", model)
	}
	return nil
}
