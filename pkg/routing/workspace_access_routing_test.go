package routing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

func protectedRoutingFixture(t *testing.T, mode string) *workspaceaccess.Identity {
	t.Helper()
	const key = "GENCLAW_ATOMICQMS_ACCESS_SOCKET"
	t.Setenv(key, "") // Restores the caller's environment even for the unset case.
	switch mode {
	case "scope":
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
		return &workspaceaccess.Identity{SenderID: "77", GuildID: "22", ChannelID: "44", WorkspaceID: "repo-two"}
	case "configured without scope":
		t.Setenv(key, "/not-an-authority/access.sock")
	}
	return nil // An explicitly empty configuration also fails closed.
}

type routingCaptureRunner struct{ received chan bus.InboundMessage }

func (r *routingCaptureRunner) HandleInbound(ctx context.Context, msg bus.InboundMessage) {
	select {
	case r.received <- msg:
	case <-ctx.Done():
	}
}

func (r *routingCaptureRunner) RunJob(ctx context.Context, msg bus.InboundMessage, _ func(string, string)) (string, error) {
	r.HandleInbound(ctx, msg)
	return "", nil
}

func TestProtectedDispatcherSkipsLocalMediaStaging(t *testing.T) {
	for _, mode := range []string{"scope", "configured without scope", "empty configuration"} {
		for _, queued := range []bool{false, true} {
			name := mode + "/pool"
			if queued {
				name = mode + "/jobs"
			}
			t.Run(name, func(t *testing.T) {
				identity := protectedRoutingFixture(t, mode)
				var downloads atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					downloads.Add(1)
					_, _ = w.Write([]byte("attachment bytes"))
				}))
				defer server.Close()
				local := filepath.Join(t.TempDir(), "local-attachment.txt")
				if err := os.WriteFile(local, []byte("local bytes"), 0600); err != nil {
					t.Fatal(err)
				}
				mb := bus.NewMessageBus()
				defer mb.Close()
				runner := &routingCaptureRunner{received: make(chan bus.InboundMessage, 1)}
				pool := NewAgentLoopPoolWithFactory(func(LoopTarget) (inboundHandler, error) { return runner, nil })
				defer pool.Close()
				d := NewDispatcher(mb, nil, pool)
				target := LoopTarget{Workspace: t.TempDir(), Runtime: RuntimeProfile{Mode: config.ModeCloud}}
				var jobs *JobManager
				if queued {
					var err error
					jobs, err = NewJobManager(filepath.Join(t.TempDir(), "jobs.json"), config.JobsConfig{Enabled: true, MaxConcurrent: 1}, mb, nil,
						func(LoopTarget) (JobRunner, error) { return runner, nil })
					if err != nil {
						t.Fatal(err)
					}
					d.SetJobManager(jobs)
				}
				msg := bus.InboundMessage{Channel: "discord", SenderID: "77", ChatID: "44", SessionKey: "discord:44",
					Content: "Already authorized ingress transcript", WorkspaceIdentity: identity,
					Media: []string{server.URL + "/report.txt", local}, Metadata: map[string]string{"message_id": "fixture-message"}}
				d.dispatchResolved(t.Context(), dispatchTask{target: target, decision: Decision{Workspace: target.Workspace}, msg: msg})
				select {
				case got := <-runner.received:
					if got.Content != msg.Content || !slices.Equal(got.Media, msg.Media) || got.WorkspaceIdentity != identity {
						t.Fatalf("routing changed the protected ingress message: %+v", got)
					}
				case <-time.After(time.Second):
					t.Fatal("protected message did not reach the agent boundary")
				}
				if jobs != nil {
					waitForNoActiveJobs(t, jobs, target.key())
				}
				if downloads.Load() != 0 {
					t.Fatal("protected dispatcher downloaded an attachment")
				}
				if _, err := os.Stat(filepath.Join(target.Workspace, ".sciclaw")); !os.IsNotExist(err) {
					t.Fatal("protected dispatcher created local workspace staging", err)
				}
			})
		}
	}
}

func TestProtectedQueueControlsCannotInspectOrMutateLegacyTarget(t *testing.T) {
	for _, mode := range []string{"scope", "configured without scope", "empty configuration"} {
		for _, command := range []string{"status", "cancel", "force"} {
			t.Run(mode+"/"+command, func(t *testing.T) {
				identity := protectedRoutingFixture(t, mode)
				mb := bus.NewMessageBus()
				defer mb.Close()
				jm, err := NewJobManager(filepath.Join(t.TempDir(), "jobs.json"), config.JobsConfig{Enabled: true, MaxConcurrent: 1}, mb, nil,
					func(LoopTarget) (JobRunner, error) {
						t.Error("seeded legacy jobs must not start")
						return nil, context.Canceled
					})
				if err != nil {
					t.Fatal(err)
				}
				target := LoopTarget{Workspace: t.TempDir(), Runtime: RuntimeProfile{Mode: config.ModeCloud}}
				var cancelled atomic.Int32
				old := make([]*activeJob, 3)
				before := make([]JobRecord, 3)
				for i, id := range []string{"AAAAA", "AAAAB", "AAAAC"} {
					state := JobStateQueued
					if i == 0 {
						state = JobStateRunning
					}
					record := JobRecord{ID: "existing-" + id, ShortID: id, State: state, Class: JobClassWrite, Channel: "discord", ChatID: "33",
						Workspace: target.Workspace, TargetKey: target.key(), StatusMessageID: "card-" + id,
						AskSummary: "PRIVATE EXISTING TASK", Detail: "PRIVATE EXISTING DETAIL"}
					before[i] = record
					old[i] = &activeJob{record: record, ctx: t.Context(), target: target, cancel: func() { cancelled.Add(1) }}
					if err := jm.store.Save(record); err != nil {
						t.Fatal(err)
					}
				}
				jm.active[target.key()] = &targetActiveJobs{write: old[0], queuedWrites: []*activeJob{old[1], old[2]}}
				msg := bus.InboundMessage{Channel: "discord", SenderID: "77", ChatID: "44", Content: command + " AAAAC", WorkspaceIdentity: identity,
					Metadata: map[string]string{"has_direct_mention": "true", "reply_message_id": "card-AAAAC"}}
				if parsed := parseJobControl(msg); parsed.Kind == jobControlNone || !parsed.Directed {
					t.Fatal("fixture is not a legacy control")
				}
				if err := jm.Submit(t.Context(), target, msg); err != nil {
					t.Fatal(err)
				}
				active := jm.active[target.key()]
				if active.write != old[0] || len(active.queuedWrites) != 3 || active.queuedWrites[0] != old[1] || active.queuedWrites[1] != old[2] || cancelled.Load() != 0 {
					t.Fatal("protected text changed another binding's legacy job queue")
				}
				for i, job := range old {
					if !reflect.DeepEqual(job.snapshot(), before[i]) {
						t.Fatal("legacy job record changed")
					}
				}
				queued := active.queuedWrites[2].snapshot()
				if queued.Message.Content != msg.Content || queued.Message.WorkspaceIdentity != identity {
					t.Fatal("protected text did not retain ordinary queued scope")
				}
				out := mustNextOutbound(t, mb)
				raw, _ := json.Marshal(out)
				if strings.Contains(string(raw), "PRIVATE EXISTING") || strings.Contains(out.Content, "Reply `status`") || out.WorkspaceIdentity != identity {
					t.Fatal("legacy queue information or unsupported controls reached protected progress", string(raw))
				}
			})
		}
	}
}
