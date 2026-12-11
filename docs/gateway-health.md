# Private gateway health snapshot

This opt-in local facility exposes a running gateway's sanitized scheduler counts,
oldest queued/progress ages, draining state, timestamp, and fixed-label dependency
states. It does not expose messages, identities, paths, credentials, or error text.
It adds no listener and performs no model requests or dependency probes.

## Explicit site configuration

An absent or null `gateway.health` preserves legacy gateway behavior: no producer,
timer, directory, or snapshot is created. `gateway health` then exits nonzero.
Enabling health requires all of:

- `gateway.health.heartbeat`: a positive Go duration string.
- `gateway.health.stale_after`: a Go duration strictly greater than `heartbeat`.
- `gateway.health.required_dependencies`: an explicit nonempty, duplicate-free
  array of supported fixed labels.

There are no production heartbeat, staleness, job-stall, or shutdown thresholds.
The reviewed site profile must supply policy. The five-second heartbeat and
fifteen-second staleness values used in tests are disposable fixtures only.
Invalid health configuration is rejected during load and before save writes.

Supported labels are `scheduler`, `provider`, `channel.whatsapp`,
`channel.telegram`, `channel.feishu`, `channel.discord`, `channel.email`,
`channel.maixcam`, `channel.qq`, `channel.dingtalk`, `channel.slack`, and
`channel.line`. Dependency values are `healthy`, `unhealthy`, or `unknown`.
Unknown, missing, or unhealthy **required** dependencies fail closed. Selecting a
disabled channel as required therefore cannot pass.

The live `scheduler` check means only that `JobManager.SnapshotHealth()` returned
counts/ages at the timestamp. A missing manager is unknown. This is manager
responsiveness, not proof dispatch is consuming work or jobs are progressing.
Provider and enabled-channel checks currently report **unknown**: provider
construction and channel `IsRunning()` lifecycle flags do not prove connection
or readiness. No paid request is issued to manufacture a green result. Real
readiness checkers remain future work through the small local source interface.

An explicitly selected scheduler-only requirement can pass, but its output says
`scope=manager-liveness`, not job progress or end-to-end readiness. Required
provider/channel readiness cannot currently pass from the live producer. The
operator must not silently weaken required checks to obtain a successful exit.

## Storage and command behavior

The running gateway writes `health/gateway.json` beside its config, in a directory
owned by its effective user with mode `0700`. Snapshot files are `0600`, written
through a private temporary file, synced, closed, and atomically renamed. An
existing insecure or symlinked health directory is rejected, not repaired.
Publisher failures invalidate the previous snapshot where possible; freshness
still bounds evidence when writes or removal fail.

`sciclaw gateway health` (also `picoclaw gateway health`) reads configuration and
the snapshot only. It bypasses config-repair predispatch and gateway service/PID
actions, provider creation, and startup. It does not create, repair, chmod, or
save anything. Output uses fixed sanitized text; it never echoes parse errors,
paths, unknown labels, or snapshot content. Exit zero means fresh, non-draining
evidence satisfying the explicitly selected checks, **not deployment readiness**.
Nonzero includes missing, malformed, oversized, insecure, stale, future-dated,
draining, unsupported-schema snapshots and unmet required dependencies. Snapshot
freshness and required-dependency failure are distinguished when evidence is valid.
The reader samples its clock after reading the evidence so an intervening
heartbeat is not incorrectly rejected as future-dated; genuinely future evidence
still fails closed.

The producer starts after existing channel startup. At the existing interrupt
shutdown boundary the application context is canceled first; health stop only
requests cancellation and never joins a blocked worker or delays application
teardown. Stop reports completion only when the worker actually exits; otherwise
the gateway reports publisher completion pending. The worker uses its last safe
cached observation for a final draining write, without reacquiring manager state
or advancing the observation timestamp. A source acquisition returning after
cancellation is discarded. Prepared writes check cancellation before replacement.

A blocked manager or filesystem can leave the health worker pending; an OS rename
already executing cannot be forcibly canceled. No claim is made that a pending
stop has completed or that its final draining write is guaranteed before process
exit. Until draining publication or configured staleness, previous evidence may
remain readable. Opt-in startup still waits for the initial manager observation
and private write. SIGINT and SIGTERM now close tracked-job admission, stop
scheduled producers, and wait up to five minutes for jobs with recorded status-card IDs
at shutdown before canceling the gateway context. Unacknowledged work does not
hold shutdown open. Chat remains connected for explicit job controls.
When the grace expires, gateway-context cancellation is requested and normal
teardown continues; this does not retry jobs or guarantee forced termination of
uncooperative code. Email is optional and is not configured by this change.
Internal-only delivery, if added, must use institutional relay restrictions and
approved recipients; no external email fallback is configured. This does not
join untracked direct dispatch, cron/heartbeat callbacks or arbitrary descendants.
External Docker/systemd stop deadlines can still terminate the process; matching
site policy requires separate configuration. Forced termination is detected only
after the configured staleness window. Heartbeats never reset actual job-progress
ages or impose stall policy.

## Why a separate local snapshot

The inspected `status` command reads static config/workspace/provider settings;
`gateway.status.json` contains version/PID/start time for TUI detection, not live
scheduler state. `doctor` checks installation/config/service/tool conditions and
can perform repairs; it has no reference to the running manager. Addon sidecar
health addresses addon processes, not the gateway scheduler. None can currently
expose in-memory scheduler progress without a live producer. This snapshot
reuses `SnapshotHealth()` without adding an HTTP service or monitoring framework.

## Offline evidence and remaining gates

Tests use temporary files, fake sources/ticks and a read-only subprocess CLI with
a synthetic home and stale-PID fixture. They cover atomic inode replacement,
private modes, missing/corrupt/future/stale inputs, strict schema fields, symlinks,
FIFO rejection, dependency unknown/unhealthy states, lifecycle cancellation,
sanitized output, configuration round trips and omitted legacy behavior.
Deterministic regressions also cover clock sampling after evidence, application
cancellation while a source is blocked, no shutdown-time source reacquisition,
and cancellation of a prepared write before atomic replacement.

Focused CLI health/config tests pass under the race detector. Existing scheduler
health/drain tests also pass with the race detector over five repetitions. Full
config/routing tests pass without the race detector. The full routing race run
exposes an unsynchronized read in the existing
`TestJobManagerReplyToCardStatusRefreshesCanonicalCard` test fixture
(`jobs_test.go:939`, concurrent write in `fakeProgressMessenger` at
`jobs_test.go:43`); this slice does not modify that test or claim the full race
suite passes.

Real connection readiness, approved site policy, full-workload drain integration,
stalled-workflow alert thresholds and delivery, capacity evidence, and separately
authorized deployment validation remain outstanding. This slice does not close
issue 36 or establish PHI/deployment readiness.
