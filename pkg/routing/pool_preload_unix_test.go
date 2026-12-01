//go:build unix

package routing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
	"github.com/sipeed/picoclaw/pkg/providers"
)

type preloadProvider struct{ messages chan []providers.Message }

func (p *preloadProvider) Chat(_ context.Context, messages []providers.Message, _ []providers.ToolDefinition, _ string, _ map[string]interface{}) (*providers.LLMResponse, error) {
	p.messages <- messages
	return &providers.LLMResponse{Content: "ok"}, nil
}
func (*preloadProvider) GetDefaultModel() string { return "test" }

func TestDispatchCancelsWhileRealSessionPreloadBlocked(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SCICLAW_HOME", filepath.Join(home, "user"))
	t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = filepath.Join(home, "workspace")
	dir := filepath.Join(paths.WorkspaceStateDir(cfg.WorkspacePath()), "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "chat.json")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	opened, release, writerDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(writerDone)
		f, err := os.OpenFile(fifo, os.O_WRONLY, 0)
		if err != nil {
			return
		}
		defer f.Close()
		close(opened)
		<-release
		_, _ = f.WriteString(`{"key":"chat","messages":[{"role":"user","content":"old history"}]}`)
	}()
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(func() { unblock(); <-writerDone })
	provider := &preloadProvider{messages: make(chan []providers.Message, 1)}
	pool := NewAgentLoopPoolWithFactory(func(_ LoopTarget) (inboundHandler, error) {
		return agent.NewAgentLoop(cfg, bus.NewMessageBus(), provider), nil
	})
	defer pool.Close()
	target := LoopTarget{Workspace: cfg.WorkspacePath()}
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		first <- pool.Dispatch(ctx, target, bus.InboundMessage{SessionKey: "chat", Content: "cancelled"})
	}()
	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("preload did not start")
	}
	secondCtx, secondCancel := context.WithCancel(context.Background())
	second := make(chan error, 1)
	go func() {
		second <- pool.Dispatch(secondCtx, target, bus.InboundMessage{SessionKey: "chat", Content: "cancelled waiter"})
	}()
	ready := make(chan error, 1)
	go func() {
		ready <- pool.Dispatch(context.Background(), target, bus.InboundMessage{SessionKey: "chat", Content: "new message", Channel: "test", ChatID: "chat"})
	}()
	select {
	case err := <-ready:
		t.Fatalf("dispatch accepted before preload completed: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	secondCancel()
	for _, result := range []<-chan error{first, second} {
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("dispatch: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("dispatch did not unblock on cancellation")
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("session writes during preload: %v %v", entries, err)
	}
	unblock()
	<-writerDone
	select {
	case err := <-ready:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waiting dispatch did not resume")
	}
	select {
	case messages := <-provider.messages:
		found := false
		for _, message := range messages {
			if strings.Contains(message.Content, "old history") {
				found = true
			}
		}
		if !found {
			t.Fatalf("loaded history missing: %#v", messages)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("successful dispatch did not reach provider")
	}
}
