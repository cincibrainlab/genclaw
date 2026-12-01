package agent

import (
	"testing"

	"github.com/sipeed/picoclaw/pkg/hooks"
)

func TestAgentLoopStopClosesOwnedAuditSink(t *testing.T) {
	sink, err := hooks.NewJSONLAuditSink(t.TempDir())
	if err != nil {
		t.Fatalf("NewJSONLAuditSink: %v", err)
	}
	al := &AgentLoop{auditSink: sink}
	al.Stop()
	al.Stop()
	if err := sink.Write(hooks.AuditEntry{}); err == nil {
		t.Fatal("audit sink accepted a write after AgentLoop.Stop")
	}
}
