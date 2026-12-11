# Revised Linux runtime fixture: independent QA result

PASS for the revised synthetic Linux fixture. This closes only the previously
unverified runtime gap for this exact source and binary, not production readiness.

## Authorized change and source freeze

Max routed one minimal test-only correction after the original safe attempt was
blocked: fixture_linux_test.go now accepts a preexisting `/fixture` only after
Lstat confirms an actual nonsymlink root UID/GID-owned 0755 directory. Invalid
permissions or ownership are rejected. No production source changed.

- Original fixture SHA256: `e9de083e65cb79cfe54f1e4fef8af5de5deb1a69fea455faad0585f609ef7a55`.
- Revised fixture SHA256: `52690122c61d0b1f0f11dc384eaa6ca247c17f341ccb54e255a45d92724590ee`.
- Revised source manifest SHA256: `30cb2301c21648893bc0e3a1d09e7d1ce042b3b458d7715604f647a248de09d2`.
- Dependency source hash manifest SHA256: `9357a65e3ca51a427281bd6303d2d8c3f28760d0dfb467abc1ebaa4c15358ec3`.
- Current binary SHA256: `f8046c0b96fa881ab4410bd3287aa9fc293edb7da071a380503291daea5f3f7f`.
- Cached Debian image ID and repo digest:
  `sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0`.
- Architecture: native Linux arm64; local Go 1.26.7 cross-build, CGO disabled,
  vendored dependencies, `GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local`, worktree-local
  caches and temporary files. File inspection confirms statically linked ELF.
- Preexisting worktree/base: `/Users/menzy3/projects/genclaw-35-transfers`,
  `fix/institutional-35-transfers`, HEAD `63310617dac419529241ec20028591641386efb8`.

Full source identities are in `source.sha256`; 2074 selected compiler/library,
vendor and package dependency file hashes are in `dependency-source-sha256.json`.
Source remained unchanged from the revised build through runtime checks.

## Execution and result

Docker context `orbstack`, server 29.4.0, native arm64. Final positive container:
`issue35-revised-linux-qa-1796757295576770000`.
Started `2026-12-08T19:14:55.774979306Z`, finished
`2026-12-08T19:14:55.902761088Z`, exit 0, no OOM or runtime error. Removed after
capturing configuration and state; all negative-test containers also removed.

Test binary arguments:

```
-test.v -test.count=1 -test.timeout=90s -test.parallel=1 -test.run=^Test
```

Exact Docker create/start arguments, environment and image are in
`run-command.json` and `run-command.sh.txt`. Full selected test output is
`selected-tests-full-output.txt`, SHA256
`a7d26b7fc84af9083620e4f3009eed2d993143fadb1df1bd5da38b0d660bac42`.

- 12 top-level tests and 9 subtests PASS.
- Three parent-level helper-only SKIPs are expected and recorded, not claimed
  as standalone parent passes: TestOtherUIDDenied, TestHTTPClaimChild,
  TestCrashJournalChild. TestMain executes UID10002 denial before dropping UID;
  successful helper output is suppressed by existing TestMain. HTTP child Claim
  race assertions require exactly one winner. Crash parent requires exact
  SIGKILL, expected synced pending contents, retained original claim and denied
  uncertain capacity accounting. Parent success therefore exercises helper paths.
- Runtime assertions cover UID10001, zero effective capabilities, failed lock
  replacement, path/symlink/binding/canonical denials, constructor descriptor
  ownership and failure cleanup, cross-process claims and retained charges,
  fresh Unix-HTTP authorization/replay/revocation/expiry, cancellation, and
  exact process-kill uncertainty retention.
- Additional isolated runs mounted `/fixture` mode0777 and separately
  UID/GID10001 mode0755. Both failed provisioning with exact expected message
  and exit 2, verifying the new precreated-root acceptance does not accept
  unsafe permissions or ownership. These are expected rejection results,
  not successful execution of the selected suite. See `negative-results.json`,
  per-case exact commands, full output and exit/state files.

## Safety and enforcement bounds

- No image pull, external network, privileged mode, SYS_ADMIN, host authority,
  deployment, live probe, PHI access, transfer enablement, commit or branch change.
- `--network=none --read-only --security-opt=no-new-privileges=true`.
- Only host bind: the exact static test binary file, read-only. No host directory,
  infrastructure, device, Docker socket or production data mount.
- `/fixture` tmpfs 64 MiB root-owned0755; `/tmp` tmpfs 16 MiB mode1777;
  both nodev/nosuid/noexec. Shared-memory tmpfs explicitly limited to 1 MiB.
- Memory 256 MiB, memory+swap 256 MiB, one CPU, PIDs64, fd256, no core dump,
  no restart. Go test timeout90s and host-side wall bound115s.
- Drop ALL capabilities, add only CHOWN/DAC_OVERRIDE/SETUID/SETGID for trusted
  root provisioning. DAC_OVERRIDE permits fsync reopening after provisioning
  chowns 0600/0700 paths to10001. The fixture then drops supplementary groups,
  GID and UID to10001, clears capabilities and sets no-new-privileges. Its runtime
  test verifies zero effective capabilities. No privileged reprovisioning occurs.
- `issue35-protected-final` was inspected only; old ID, exited status, start/finish
  timestamps and image identity remain identical. No other existing container
  was started, stopped, removed or altered. See protected-container-before/after.

The original unmodified fixture could not run under strict readonly+tmpfs bounds;
its rejected create and exact original hashes are preserved in sibling
`issue35-linux-qa-revised-v1`. This result applies only to the corrected source.

## Explicit limitations

These are synthetic tmpfs/process fixtures, not a transfer implementation or
disk-backed kernel quota/protected-reserve proof. Container memory/tmpfs caps
bound QA resources; they do not enforce a production dataset volume budget.
No power-loss durability, storage writer cleanup, competing production writers,
privileged root mutation, production namespace isolation or deployment readiness
is demonstrated. Static CGO-disabled run is not Linux race instrumentation.
Production transfer redemption remains disabled. Source documentation still
contains its earlier macOS-only checkpoint; this packet supersedes only that
runtime-test limitation for the exact hashes above, without editing that document.
