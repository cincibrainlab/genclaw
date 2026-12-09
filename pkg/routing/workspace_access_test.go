package routing

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type scopedQueueProgress struct{ calls atomic.Int32 }

func (p *scopedQueueProgress) SendOrEditProgress(ctx context.Context, channel, chatID, messageID string, msg bus.OutboundMessage) (string, error) {
	if msg.WorkspaceIdentity == nil || msg.WorkspaceIdentity.WorkspaceID != "repo-one" || msg.WorkspaceIdentity.ChannelID != chatID {
		return "", workspaceaccess.ErrUnavailable
	}
	p.calls.Add(1)
	return "progress", nil
}

type scopedQueueRunner struct {
	starts  chan string
	release chan struct{}
	calls   atomic.Int32
}

func (r *scopedQueueRunner) HandleInbound(ctx context.Context, msg bus.InboundMessage) {
	_, _ = r.RunJob(ctx, msg, nil)
}

func (r *scopedQueueRunner) RunJob(ctx context.Context, msg bus.InboundMessage, progress func(string, string)) (string, error) {
	if msg.WorkspaceIdentity == nil {
		return "", workspaceaccess.ErrUnavailable
	}
	call := r.calls.Add(1)
	r.starts <- msg.Content
	if call == 1 {
		select {
		case <-r.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "done", nil
}

func TestWorkspaceAccessOrdinaryQueuedJobsRetainScope(t *testing.T) {
	mb := bus.NewMessageBus()
	defer mb.Close()
	progress := &scopedQueueProgress{}
	runner := &scopedQueueRunner{starts: make(chan string, 2), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	jm, err := NewJobManager(filepath.Join(t.TempDir(), "jobs.json"), config.JobsConfig{Enabled: true, MaxConcurrent: 1, DiscordAsyncDefault: true, ProgressUpdateSeconds: 1}, mb, progress, func(LoopTarget) (JobRunner, error) { return runner, nil })
	if err != nil {
		t.Fatal(err)
	}
	target := LoopTarget{Workspace: t.TempDir(), Runtime: RuntimeProfile{Mode: config.ModeCloud}}
	msg := bus.InboundMessage{Channel: "discord", SenderID: "11", ChatID: "33", SessionKey: "discord:33", Content: "first normal task",
		WorkspaceIdentity: &workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33", WorkspaceID: "repo-one"}}
	if err := jm.Submit(ctx, target, msg); err != nil {
		t.Fatal(err)
	}
	select {
	case <-runner.starts:
	case <-time.After(time.Second):
		t.Fatal("first job did not run")
	}
	msg.Content = "second ordinary research task"
	if err := jm.Submit(ctx, target, msg); err != nil {
		t.Fatal("scoped queued status rolled back job", err)
	}
	waitForQueuedWrite(t, jm, target.key(), 1)
	close(runner.release)
	select {
	case got := <-runner.starts:
		if got != msg.Content {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("ordinary queued job did not run")
	}
	waitForNoActiveJobs(t, jm, target.key())
	if progress.calls.Load() == 0 {
		t.Fatal("progress lost scope")
	}
	if _, err := progress.SendOrEditProgress(ctx, "discord", "33", "", bus.OutboundMessage{}); !errors.Is(err, workspaceaccess.ErrUnavailable) {
		t.Fatal("unscoped progress authorized", err)
	}
	// Authorization is deliberately not serialized as a restartable capability.
	raw, _ := json.Marshal(JobRecord{Message: msg})
	var recovered JobRecord
	if err := json.Unmarshal(raw, &recovered); err != nil || recovered.Message.WorkspaceIdentity != nil {
		t.Fatal(recovered, err)
	}
	if _, err := runner.RunJob(ctx, recovered.Message, nil); !errors.Is(err, workspaceaccess.ErrUnavailable) {
		t.Fatal("recovered job inherited authority", err)
	}
}
