# Issue 35: disabled transfer boundary

This change is a partial implementation, not a usable dataset downloader or PHI authorization.
`RedeemDatasetGrant` accepts only an opaque identifier and always denies admission on every platform.
No tool is registered in normal or PHI agent registries. No configuration boolean enables it.
Existing page fetching and attachment downloading are unchanged.

The private streaming primitives use int64 byte accounting, a fixed 64 KiB buffer,
limit writes before exceeding the approved maximum, and compute SHA-256 over exactly
written bytes. Automatic HTTP decompression is disabled: a future caller must reject
unexpected Content-Encoding or explicitly choose and document a decoded representation.
A separate overall deadline and read-inactivity cancellation close the response body to
interrupt blocked reads. The internal reader must support concurrent Close unblocking
Read (as HTTP response bodies do); it is not a general arbitrary-reader guarantee.
The checked numeric public-address dialer is reused without page-client total timeout,
proxies, cookies, URL credentials, custom TLS dialing, or redirect downgrade.
Transport errors must be converted to fixed messages by the future HTTP entry point;
do not expose net/url errors containing approved source URLs.

## Missing enforcement: admission MUST remain disabled

- Authenticated catalog selection outside the PHI session; principal/workspace/job and
  immutable catalog-version binding, approved exact source/destination/limits/expiry.
- Durable atomic grant claim and revocation check before any side effect, with crash
  replay prevention. Existing Decision.Allowed/internal-channel bypass is not authority.
- A single volume-scoped authority using a protected stable flock inode and durable
  cross-process reservations; unknown length charges its full approved maximum.
- Real kernel/filesystem quotas for all competing writers protecting shared reserve,
  allocation-overhead accounting without double charging, and crash reconciliation
  retaining charges while any writer or partial-file cleanup remains uncertain.
- An isolated transfer service unable to read PHI workspace/prompts/history/model
  outputs, with a trusted one-way import into processing.
- Linux build-tagged openat2 beneath/no-symlinks creation and renameat2 no-replace
  publication under service-owned pinned nonmovable roots/parents, durable cleanup;
  unsupported platforms must deny rather than use pathname fallbacks.
- Catalog checksum/expected-length verification and an HTTP execution entry point.

No synthetic identity, journal, isolation or storage fixture proves production quotas
or isolation. The library fixtures below cover grant races and retained journal charges,
not independent-process disk reservations, complete restart/cleanup reconciliation,
parent swaps during transfer publication or disposable Linux quota/RSS enforcement.
The >4 GiB generated test uses io.Discard, not disk or an operational service.

Preserve the synthetic acceptance fixture separately from production policy:
6 GiB maximum, 512 MiB protected reserve, one transfer, 30-second inactivity,
two-hour overall deadline. These are fixture values only; no production defaults
or institution-approved sources are introduced.

## Continuation checkpoint: authority groundwork

`pkg/workspaceaccess/gate.go` and its tests are reused verbatim from
`origin/nsuer/genclaw-live-access-checks` (PR80/94 integration source). This
worktree does not change the separate PHI implementation worktree.
`pkg/datasettransfer` now uses that concrete gate over its private Unix HTTP
protocol at issue and redemption; a pinned workspace is mandatory. Catalog
entries are copied into authority-owned state; identifiers resolve exact source,
version, destination, maximum and deadlines. Claims are serialized by flock,
fsynced then atomically renamed, and charged at the full approved maximum.
Claimed records survive reopen and are never automatically released; pending
journal records deny further capacity rather than guessing cleanup succeeded.

This is NOT an activated trusted catalog action or complete volume authority:
there is no authenticated outside-PHI action endpoint, free-space-under-lock check,
filesystem allocation accounting, cleanup/reconciliation implementation, Linux
openat2/renameat2 transfer-storage backend, transfer worker or trusted import. The reused
gate's pathname/socket ownership assumptions also require deployment enforcement.
Issue/Claim are library APIs for a future trusted service, not model tools; no
provenance claim can be made from an in-process caller alone.

Earlier Docker inspection found the local volume driver and cached Debian image;
this checkpoint establishes no supported disk-backed kernel quota option. This
review does not inspect, start, remove or otherwise change Docker containers,
including the stopped `issue35-protected-final` container, or alter host quotas,
mounts, devices or capabilities.
Kernel quota/isolation enforcement remains absent, not a site boolean to set.
`RedeemDatasetGrant` therefore continues to deny every request.

## Protected provisioning fixture (latest checkpoint)

The constructor now opens only preprovisioned state. Linux rejects root callers,
non-root-owned or group/world-writable journal ancestors, symlinks, and journals
not owned privately by the authority UID. It retains directory descriptors and
opens the journal through its pinned `/proc/self/fd` descriptor. A root-owned
read-only external lock file in the protected parent is retained; operations
verify its recorded device/inode and use context-aware flock plus an in-process
mutex. The external root-owned binding records storage device/inode and a
provisioning ID; the storage descriptor is retained. Each storage directory must
contain exactly one root-owned `.dataset-transfer-authority` record naming the
canonical journal device/inode, lock device/inode, provisioning ID and policy
digest. Constructors never create or repair this record. A second journal, lock
or policy for the same storage directory identity is denied, even when its own
external binding and journal policy are internally consistent. Reopening the
same canonical authority remains supported across processes.

Lock identity, external binding and canonical storage record are validated before
attempting flock (after acquiring the per-instance mutex), not under flock. The
journal policy digest is checked after flock is acquired on every operation.
This timing depends on trusted root provisioning remaining unchanged while
authorities are open; it does not support concurrent privileged reprovisioning.
The constructor closes all retained protection and journal descriptors on failure
and transfers ownership to `Authority.Close` only after successful validation.

The local synthetic Linux fixture provisions and syncs root-owned ancestry,
separate storage identities for independent test authorities, and deliberately
conflicting records for denial tests. It then drops to UID/GID 10001, clears
effective capabilities and sets no-new-privileges. Its distinct-UID subprocess
checks UID 10002 denial. Fixtures cover independent-process journal transitions
and fresh Unix-HTTP-authorized Claim races, retained charges after reopen,
revocation while waiting, expiry, cancellation, incompatible policies, protected
ancestry/symlink denial, binding/canonical record mismatch and denied lock rename.
Repeated constructor failures check descriptor counts; successful construction
checks usable ownership and descriptor release on Close. The isolated crash
journal starts with a healthy 1024-byte claimed baseline and no pending file;
the child syncs `crash.pending` containing `uncertain`, syncs its directory and
self-signals SIGKILL. The parent requires exact SIGKILL (not any failing exit or
test timeout), the expected pending content, retained baseline claim and denied
capacity accounting after reopen. This is process-kill injection, not power-loss
or transfer-file cleanup proof.

Trust assumptions: root and the mount namespace are trusted. Root provisions
one canonical record per storage device/inode and never replaces or rolls back
journals, locks, bindings or records during service operation. Distinct directory
identities on one filesystem are not a filesystem-wide budget. All competing
writers must ultimately share an enforced storage/quota boundary; bind-mount
aliases and privileged reprovisioning are not solved here. Journal and storage
ancestors must be root-owned and non-group/world-writable with no symlinks.
The non-root authority UID is dedicated to trusted admission code: model tools,
transfer workers and other untrusted processes must never share it, since that
UID can mutate its own journal. No capabilities or alternate writable mount/ACL
access may bypass these assumptions. The access gate also needs its documented
trusted socket/path ownership boundary enforced by deployment.

The initial corrective checkpoint was verified on macOS only; protected positive
tests explicitly skip there, and cross-compilation alone was not runtime proof.
The subsequent revised Linux arm64 fixture was executed successfully on December
8 in a distinct disposable local container using a cached image and synthetic data.
One test-only harness correction permits a precreated `/fixture` only after
`Lstat` verifies an actual nonsymlink root UID/GID-owned directory with mode `0755`.
Unsafe ownership and permissions were separately rejected. Production authority
code was unchanged by this harness correction.

The revised run passed 12 top-level tests and nine subtests. Three helper-only
parent skips are explicitly retained: their UID-denial, concurrent-claim and
SIGKILL paths are exercised through the provisioner or parent assertions, not
counted as standalone parent passes. The exact source/binary/image chain and full
commands/output are published in
[`docs/evidence/issue35-linux-qa-revised-v2/RESULTS.md`](evidence/issue35-linux-qa-revised-v2/RESULTS.md).
The [publication packet](evidence/issue35-publication/README.md) records frozen-document
drift, original-to-published hashes, fresh offline checks, imported helper lineage,
and the independent-review boundary. Ignored local logs are not required to review it.
The static test binary SHA256 is
`f8046c0b96fa881ab4410bd3287aa9fc293edb7da071a380503291daea5f3f7f`;
the source manifest SHA256 is
`30cb2301c21648893bc0e3a1d09e7d1ce042b3b458d7715604f647a248de09d2`;
the cached image ID is
`sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0`.

The container used no network, a read-only root, only the exact binary mounted
read-only, 64 MiB fixture and 16 MiB temporary tmpfs, 256 MiB memory without extra
swap, one CPU and 64 PIDs. All capabilities were dropped except trusted root
provisioning's CHOWN/DAC_OVERRIDE/SETUID/SETGID, followed by UID/GID 10001,
zero effective capabilities and no-new-privileges. The old stopped
`issue35-protected-final` evidence container remained unchanged. This demonstrates
only the revised synthetic tmpfs/process fixture: it is not kernel quota,
protected reserve, power-loss, storage cleanup, Linux race-instrumented, or
production enforcement evidence. Transfer redemption remains disabled.
Offline checks use `GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local`, vendored
dependencies, and worktree-local build-cache and temporary paths. Results:

- `go test -mod=vendor -count=1 -timeout=90s -v ./pkg/datasettransfer`:
  three pass, three explicitly skip; the synthetic pending/charge test runs on macOS.
- `go test -mod=vendor -count=1 -timeout=90s ./pkg/tools -run '^TestDataset'`:
  passes, including disabled admission and the generated >4 GiB discard stream.
- `go test -mod=vendor -race -count=1 -timeout=120s ./pkg/datasettransfer ./pkg/tools -run '^(TestAuthority|TestProductionConstructor|TestDataset)'`:
  passes for runnable host tests; protected tests still skip.
- `go vet -mod=vendor ./pkg/datasettransfer` and its `GOOS=linux GOARCH=amd64`
  variant pass; Linux amd64 and arm64 `go test -mod=vendor -c` both pass.

Mutation-based privileged lock replacement and power-loss tests remain absent.
No kernel workspace quota or protected reserve proof exists. Storage writer,
worker, outside-PHI action and import remain unimplemented; production transfer
redemption stays disabled on every platform.
