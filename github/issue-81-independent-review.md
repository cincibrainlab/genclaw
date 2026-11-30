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

Cricket Linux focused hooks/agent/pool race suites passed 20 repetitions on Go 1.25.7 linux/amd64 using image digest `sha256:564e366a28ad1d70f460a2b97d1d299a562f08707eb0ecb24b659e5bd6c108e1`. Affected ordinary hooks/agent/routing/cmd/tui tests, vet, build, and diff checks passed. The full Linux `go test ./...` run failed only in unrelated `addons/TestLifecycle_UpgradeStoreSetFailureRollsBackWorkingTree` and `tools/TestShellTool_TimeoutKillsChildProcess`; global Linux green is not claimed. No live services or credentials were used. No merge or deployment operation is included.

## Independent review request

Review the exact base `be2609ae29f4c03e83eeb9bd087742fdf32ac5c4` and head `e50c272e77c40149cf66fb213922c5fb20e3effa`. Verify audit Write/Close drain and rejection semantics, concurrent teardown, AgentLoop idempotent ownership, gateway dispatch joining, pooled-entry admission and active-handler drain ordering, side-lane cleanup, test cleanup, and the separate Issue #73 race limitation. Do not merge or deploy.
