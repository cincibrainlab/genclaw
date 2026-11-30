# Independent review packet: #81

## Review scope

Issue #81 repairs the JSONL audit writer lifecycle and its ownership through AgentLoop, routed loops, side-lane jobs, and direct CLI shutdown. No merge or deployment is authorized by the issue.

## Intended semantics

- `Write` preserves the existing bounded queue and drop-oldest-on-saturation behavior.
- `Close` rejects later writes, closes the queue once, drains currently queued records, and waits for the writer goroutine to exit.
- Repeated and concurrent `Close` calls are safe.
- AgentLoop `Stop` is idempotent and closes its owned audit sink.
- AgentLoopPool serializes loop Stop after active pooled handlers finish; ephemeral side-lane job handlers are stopped after each job.
- The gateway waits for its default-dispatch goroutine to exit before stopping the root AgentLoop.

## Changes under review

- `pkg/hooks/audit_jsonl.go`: mutex-protected close state, drain/join completion, and post-close write rejection.
- `pkg/agent/loop.go`: audit sink ownership and idempotent Stop.
- `pkg/routing/pool.go`: joined pooled handler teardown.
- `pkg/routing/jobs.go`: cleanup of ephemeral Stop-capable side-lane handlers.
- `cmd/picoclaw/main.go`: joined default gateway dispatch and direct-agent cleanup.
- Tests cover drain/reject, repeated Close, concurrent Write/Close, AgentLoop Stop ownership, and the original artifact regression.

## Verification

Focused hook and agent tests passed repeatedly. Relevant hooks/agent race tests passed. Full ordinary tests, vet, and build passed. The full routing race suite still reports the pre-existing Issue #73 fake-progress slice race at `pkg/routing/jobs_test.go:939`; that unrelated routing harness repair is intentionally excluded from this branch.

## Limitations

Linux-specific execution and live services were not available in this local environment. No credentials, external service, merge, or deployment operation was used.
