# WIP processing checkpoint: independent review packet

## Decision and authority

Publish for review only. **Not merge-ready, not PHI-ready, no activation.**
This is an AI-authored/AI-assisted source checkpoint assembled and reviewed by
AI coding agents under explicit user authorization to commit, normally push and
open a draft PR. No human approval, institutional acceptance, merge, deployment,
release or production readiness is implied. Unresolved findings below supersede
any earlier bounded acceptance summary.

- Worktree: `/Users/menzy3/projects/genclaw-34-processing` only.
- Branch: `fix/institutional-34-processing`.
- Requested base: `fix/institutional-runtime-integration` at
  `63310617dac419529241ec20028591641386efb8` (verified remotely before publication).
- Compare the PR exact head against that base; obtain head with `git rev-parse HEAD`
  or the PR head SHA. Publication metadata is recorded on the PR, not inferred
  from this document or an earlier local binary.
- Scope is a cohesive source checkpoint, not a clean-room rewrite or a claim that
  every historical fixture has passed independent acceptance.

## Review boundaries and lineage

The newer bounded slice is `pkg/processing/application.go`, `worker.go`, the
application tests, private agent context/tool/completion handling, the native
Ollama Unix transport, and cleanup-failure finalization. It runs the actual
`AgentLoop.RunJob` in a private subprocess, with a typed task/source claim/commit
interface, a synthetic persisted source fixture and fixed public status. It is
not a real authenticated ingress or institutional source connector.

The earlier checkpoint includes PHI-target admission denial, local-provider/copy
changes, the legacy worker, and `deploy/processing/fixture` topology plus its
Python tests. Those older topology fixtures remain **unaccepted**. Publication
audited their source and limitations; it did not run their Docker acceptance
fixture or certify their topology. Prior slice review acceptance is historical,
not approval of this complete PR. Fresh publication review found open defects.

Required `pkg/workspaceaccess/gate.go` and `gate_test.go` are exact file copies
from the scoped-read lineage, not newly authored here. Their Git blobs are
`8069811f1c22841fb8b6bda2ea8143cacc44a0f0` and
`d2d3bb3edc802b35897964cbae7b88492d6377ba`, present at
`65f805c585391e1bc6d5bbfda25329d2d463991e` and
`d060535774da8157921c31b7fb1e4f84a0a5315b`. Authorize originates at
`08c4764`; scoped ReadFile arrives at `65f805c`. The historical handoff labels
this PR94 inheriting PR80. Local objects verify the code ancestry and exact
copies, not the numbered PR mapping. No merge/cherry-pick of that branch is
implied. `binding_response_test.go` is an additional local regression. These
files are absent from the requested base and are required dependencies here.

Publication inspected all candidate source paths using full-file/diff reads and
independent read-only agents, plus UTF-8/NUL/type, syntax, formatting and narrow
secret-pattern checks. This is not exhaustive secret scanning, security
certification, or an all-source independent acceptance claim. Stage only the
explicit source allowlist; never stage an entire dirty directory.

Excluded and preserved locally: both `deploy/processing/fixture/*.orig` backups,
all `.cache` binaries/logs, Python bytecode and caches. No generated artifacts,
credentials or live data belong in the PR. Other worktrees were not modified.

## Open findings: do not merge on green CI alone

1. **Portability blocker, reproduced:** new untagged `syscall.Stat_t` usage in
   `pkg/providers/ollama_private.go:28` breaks Windows provider compilation;
   `pkg/processing/application.go:57` has the same dependency and synthetic
   tests use Unix flock. Add platform-specific fail-closed implementations
   before claiming supported Windows builds. Linux amd64 cross-build passes.
2. **Private completion gap, static:** `pkg/agent/loop.go:1541` accepts nonempty
   no-tool text without checking finish reason or content provenance. Native
   Ollama can return token-truncated or reasoning-only content. Existing
   completion regressions do not establish rejection of those responses before
   durable commit. This finding reopens the earlier bounded review acceptance.
3. **Policy/copy mismatch, static:** explicit cloud mappings can override a global
   PHI default in resolver/pool paths, while background/default jobs also inspect
   global PHI. Documentation claiming global PHI denies every gateway path is too
   broad. PHI-target denial is tested; do not infer a universal gateway shutdown.
4. **Read-evidence false negative, static:** `./input.txt` is readable by the
   existing tool but does not satisfy the private literal/absolute path check at
   `pkg/agent/loop.go:1691`. Align normalization without weakening containment.
5. **Inherited provider/tool limits:** successful provider bodies use unbounded
   `io.ReadAll` (`pkg/providers/api_error.go:63`); the 4096-byte binary-detection
   sample can split a valid UTF-8 rune (`pkg/tools/filesystem.go:285`). These are
   inherited dependencies of the new path, not completed resource/input proofs.
6. **Older copy/fixture gaps:** `docs/phi-mode.html:1016` and
   `docs/phi-mode.html:1041` retain model-only/privacy-boundary claims despite
   new warnings; the phrase-based copy test misses them. Topology fixture cleanup
   can stop after its first failed removal (`deploy/processing/fixture/run.py:180`).
   Neither is repaired or accepted by publishing this checkpoint.

These are publication-review findings, not new production exploit or sandbox
acceptance claims. Keep repairs separately scoped and regression-first; this
publication does not silently expand into unrelated fixes.

## Non-goals and remaining gates

No real authenticated transport/ingress, production source connector, site policy,
transactional institutional revocation, power-loss durability, OS cross-UID
isolation, arbitrary descendants, shell/subagent/prefetch acceptance, DNS/IPv6 or
forwarding enforcement, live model/service tests, PHI processing, deployment,
activation, or issues30/34 completion. Five-minute/16 KiB limits are experimental
engineering caps, not institutional retention/workload approval. Same-UID private
state and a subprocess are not an OS sandbox. Cleanup failure may leave private
state; a committed source result is not rolled back by failed cleanup.

## Standalone independent-review request

Act as an independent senior engineer reviewing this WIP draft. Read repository
guidance and inspect exact base/head, the complete tracked diff, every new source
file, copied workspaceaccess ancestry, tests, prompt/context assembly, tool
profile, Unix transport, typed source boundary and documentation. Do not trust
this summary or historical AI acceptance as proof. Submit findings as a GitHub
review; do not merge, push fixes, run live providers, deploy or activate PHI.

Verify correctness, readability, architecture, security and performance. In
particular reproduce/resolve the open findings above; verify status-only output,
input/completion/framing limits, cancellation/revocation, source replay semantics,
private history/context, cleanup failure, preserved public behavior and platform
support. Distinguish synthetic evidence from production enforcement. Confirm no
backups/caches/secrets/generated debris. Visual copy/render inspection and Docker
topology acceptance are not supplied by this publication.

Return a verdict, severity and file/line findings, exact commands rerun, unverified
claims and minimal remediation. Use a comment/request-changes verdict while
material findings remain; do not approve based only on passing scoped tests.

## Merge train and next gate

This draft is based directly on the integration branch, not on admission,
observability, file-log or transfer worktrees. It has no authorized merge order
relative to those sibling PRs. Before any merge, reconcile integration conflicts,
resolve material findings, rerun affected tests and obtain independent/human
review plus explicit merge authorization. Release/deploy/activation are separate
later gates and remain unauthorized. See the accompanying verification record
for exact offline checks and CI boundaries.
