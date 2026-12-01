package hooks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestJSONLAuditSinkWrite(t *testing.T) {
	ws := t.TempDir()
	sink, err := NewJSONLAuditSink(ws)
	if err != nil {
		t.Fatalf("NewJSONLAuditSink: %v", err)
	}
	defer sink.Close()
	entry := AuditEntry{TurnID: "turn-1", Event: EventBeforeTurn, Handler: "h", Status: StatusOK, Timestamp: time.Now()}
	if err := sink.Write(entry); err != nil {
		t.Fatalf("Write: %v", err)
	}

	auditPath := filepath.Join(ws, "hooks", "hook-events.jsonl")
	deadline := time.Now().Add(2 * time.Second)
	for {
		data, err := os.ReadFile(auditPath)
		if err == nil && strings.Contains(string(data), "\"turn_id\":\"turn-1\"") {
			return
		}
		if time.Now().After(deadline) {
			if err != nil {
				t.Fatalf("read audit file after wait: %v", err)
			}
			t.Fatalf("audit content missing turn_id after wait: %s", string(data))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestJSONLAuditSinkCloseDrainsAndRejectsWrites(t *testing.T) {
	ws := t.TempDir()
	sink, err := NewJSONLAuditSink(ws)
	if err != nil {
		t.Fatalf("NewJSONLAuditSink: %v", err)
	}
	entry := AuditEntry{TurnID: "turn-drain", Event: EventAfterTurn, Handler: "h", Status: StatusOK, Timestamp: time.Now()}
	if err := sink.Write(entry); err != nil {
		t.Fatalf("Write before Close: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if err := sink.Write(entry); !errors.Is(err, errAuditSinkClosed) {
		t.Fatalf("Write after Close error = %v, want %v", err, errAuditSinkClosed)
	}
	data, err := os.ReadFile(filepath.Join(ws, "hooks", "hook-events.jsonl"))
	if err != nil {
		t.Fatalf("read drained audit: %v", err)
	}
	if !strings.Contains(string(data), "\"turn_id\":\"turn-drain\"") {
		t.Fatalf("drained audit missing entry: %s", data)
	}
}

func TestJSONLAuditSinkConcurrentWriteClose(t *testing.T) {
	sink, err := NewJSONLAuditSink(t.TempDir())
	if err != nil {
		t.Fatalf("NewJSONLAuditSink: %v", err)
	}
	entry := AuditEntry{TurnID: "turn-concurrent", Event: EventBeforeTurn, Handler: "h", Status: StatusOK, Timestamp: time.Now()}
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = sink.Write(entry)
		}()
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	wg.Wait()
	if err := sink.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if err := sink.Write(entry); !errors.Is(err, errAuditSinkClosed) {
		t.Fatalf("Write after concurrent Close error = %v, want %v", err, errAuditSinkClosed)
	}
}
