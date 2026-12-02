# Native MCP Static Catalog Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Register captured full native operation signatures directly, with no startup network or runtime discovery.

**Architecture:** Embed a versioned catalog, construct independent direct adapters, and reuse one guarded native executor. Integrate both registry branches and existing sensitivity policy without changing public registry construction signatures.

**Tech Stack:** Go standard library (`embed`, `encoding/json`), existing Tool registry and authenticated mock fixtures.

**Spec:** `docs/superpowers/specs/2026-12-02-native-mcp-static-catalog-design.md`

## Global Constraints

- Base `d460c9c`; **UNSAFE / nonmerge sandbox**; no failed #87 changes.
- Product implementation waits for authoritative complete capture and Max's proceed signal.
- No invented signatures, runtime tools/list, startup network/credential calls, cache, new dependency, flag or fallback.
- All existing DM/auth/pin/fresh credentials/operation guards/cancellation/redaction and 4,000-byte result ceiling remain.
- No comprehensive client JSON Schema validation claim; server validates runtime schemas.
- No commit, push or live calls by Chloe without Max's signal.

## Review Focus

- Partial/malformed capture must never lead to partial catalog registration.
- Returned schema maps must not share mutable nested state across calls/registries.
- Unknown or renamed operations must fail without discovery, guessing or retry.
- Direct prefix names must remain sensitive through every log/hook/history path.
- Non-Unix builds and side lanes must fail closed without legacy fallback.

---

### Task 1: Validated embedded catalog and direct adapter definitions

**Files:**
- Create: `pkg/tools/native_mcp_catalog.json` (authoritative definitions and provenance).
- Create: `pkg/tools/native_mcp_catalog.go`, `pkg/tools/native_mcp_catalog_test.go`.
- Modify: `pkg/tools/native_mcp_tool.go`, `pkg/tools/native_mcp_unsupported.go`.

**Interfaces:**
- Consumes: Max-approved complete capture; existing `Tool` interface.
- Produces: `NewNativePrototypeTools(endpoint, socket, controlFile string, localMode bool) ([]Tool, error)`;
  internal `parseNativeMCPCatalog(data []byte) ([]nativeMCPCatalogDefinition, error)`;
  definitions hold exact remote name/description and immutable schema bytes.

- [x] Inspect capture completeness/provenance, secret-safety and name/schema compatibility; stop on unavailable grants/incomplete pages/unsupported names. Record actual count/digest/version; never guess missing values.
- [x] Write `TestNativeMCPCatalogRejectsInvalid` table: malformed/trailing JSON, unsupported version, empty tools, duplicate/missing/invalid names, invalid descriptions, missing/non-object schemas all return error and zero usable definitions.
- [x] Write `TestNativeMCPCatalogFullSchemasIndependent`: exact captured definitions load; prefixed names map exactly; nested schema constraints survive; mutate one Parameters result and assert subsequent and separate-registry results unchanged. Add zero-startup-I/O assertions using existing counters/unavailable endpoint and credential paths.
- [x] Run `go test ./pkg/tools -run TestNativeMCPCatalog -count=1`; observe RED for missing loader/adapters.
- [x] Implement version-1 object loader, atomic construction, independent Parameters maps, embedded snapshot and platform-matched constructor. Use existing provider name restrictions; do not add a schema validator.
- [x] Rerun focused tests; expect PASS. Do not commit.

### Task 2: Shared guarded execution without discovery

**Files:**
- Modify: `pkg/tools/native_mcp_tool.go`, `pkg/tools/native_mcp_tool_test.go`, `pkg/tools/native_mcp_direct_integration_test.go`.
- Inspect/reuse: `pkg/tools/native_mcp_job_test.go`, `pkg/tools/native_mcp_prototype_test.go`, `pkg/tools/native_mcp_direct_test.go`.

**Interfaces:**
- Consumes: Task 1 catalog membership and adapter definitions.
- Produces: direct `Tool.Execute(ctx, operationArguments)` forwarding through a shared guarded native executor with exact static remote name and no tools/list.

- [x] Convert existing fixture to direct adapters. Add `TestNativeMCPStaticCallWithoutDiscovery`: tools/list is a hard test failure; initialization + exact remote tools/call with unwrapped arguments succeeds; no startup requests; unknown catalog member denied before network; unknown server operation yields error with no retry/discovery.
- [x] Preserve current validation tests for tree_sha, blocked project_read/nonlocal create, invalid write aliases/required fields/uploads. Adapt provenance/auth/pin/credential/cancellation/redaction/oversize assertions to direct calls; reuse transport suites unchanged where possible.
- [x] Run `go test ./pkg/tools -run 'TestNativeMCP|TestNativeTree' -count=1`; observe RED for remaining wrapper/discovery behavior.
- [x] Refactor existing executor, retaining guard ordering and per-job transport. Remove active native wrapper inspection/names/paging and superseded public wrapper constructors; keep low-level protocol discovery and legacy non-native behavior.
- [x] Rerun focused tests; expect PASS. Do not commit.

### Task 3: Registration, sensitivity and platform verification

**Files:**
- Modify: `pkg/agent/loop.go`, `pkg/agent/gitea_registration_test.go`.
- Modify: `pkg/tools/registry.go`, `pkg/tools/registry_test.go`.
- Modify: `pkg/agent/native_mcp_hook_test.go`, connected sensitivity/history tests in `pkg/agent/loop_test.go`.
- Modify: `docs/ops/genclaw-native-mcp-prototype.md` and this plan's evidence ledger.

**Interfaces:**
- Consumes: Task 1 constructor and Task 2 shared executor.
- Produces: both native registry modes contain direct adapters only; all atomicqms_ names satisfy `IsGiteaMCPLogSensitive`; legacy non-native route unchanged.

- [x] Write registry tests for full catalog/default/local mode, absent old wrapper, unchanged non-native CLI, zero startup I/O and zero direct adapters in side lane. Test malformed catalog returns no tools; verify registration handles constructor error without partial registration or fallback using a proportionate internal helper if injection is needed.
- [x] Extend existing sensitivity table/history/hook tests with registered and rejected `atomicqms_` names, arguments, success/error results and Function aliases. Assert unrelated names are not newly redacted.
- [x] Run `go test ./pkg/tools ./pkg/agent -count=1`; observe RED for registration/prefix gaps.
- [x] Replace both native registration branches with atomic constructor iteration and sanitized failure reporting; broaden existing sensitivity helper, preserving exact legacy aliases. Audit every caller and exact-name special case; do not alter default capability classification.
- [x] Rerun focused tests; expect PASS. Update docs with actual capture provenance, direct usage, drift limitations, recurring schema billing and inherited unsafe/nonmerge status.
- [x] Run `go test ./pkg/tools ./pkg/agent -count=1`, `go test ./...`, and practical `go test -race ./pkg/tools ./pkg/agent`; record any environment limitation rather than masking failures.
- [x] Compile non-Unix tools/agent with `GOOS=windows GOARCH=amd64 go test -c` and explicit separate `-o` files in approved temporary storage (compile, do not execute); run gofmt and `git diff --check`.
- [x] Review complete diff and hand off to Rachel/Nathan and Max with RED/GREEN command evidence, limitations and exact changed files. No publish/commit in this task.

## Execution ledger / blockers

- Planning checkout verified clean: branch `perf/native-mcp-static-catalog-20261202`, exact HEAD `d460c9cc2fec9eda02b67a3c394c08a7fb561b84`.
- Capture was absent during planning; Max subsequently approved the complete 48-tool capture and explicitly signaled IMPLEMENT. Implementation is now complete for independent review.
- Task dependency scan: Task 2 consumes catalog definition membership from Task 1; Task 3 consumes constructor and direct Execute from Tasks 1/2; signatures agree.
- Ruling: preserve existing no-error AgentLoop/registry APIs; constructor errors disable all native tools with a sanitized diagnostic, not process startup failure. No fallback/partial catalog.
- Capture and names verified: 48 full definitions; compact tools array 40,507 bytes, SHA-256 `dbdce37f3fe3a0162a54671ba30cd78386b20ebbda7cf86b084b21835669788b`; no encoding property invented. Safe provenance retained; transient binary path and request timing log omitted.


## Implementation evidence and independent-review handoff

- RED 1: `go test ./pkg/tools -run TestNativeMCPCatalog -count=1` exited 1:
  missing loader, embedded catalog and plural constructor. GREEN 1 exited 0.
- RED 2: `go test ./pkg/tools -run 'TestNativeMCPStaticCallWithoutDiscovery|TestNativeTree' -count=1`
  exited 1: static fixture caught runtime tools/list. GREEN 2:
  `go test ./pkg/tools -run 'TestNativeMCP|TestNativeTree' -count=1` exited 0.
- RED 3: focused tools/agent command exited 1: missing retired-constructor
  registration updates and `unredacted atomicqms_get_me`. GREEN 3 exited 0.
- Final `go test ./pkg/tools ./pkg/agent -count=1`: tools 10.818s, agent 1.567s,
  both PASS. Final `go test ./...`: PASS (all packages; some cached).
- Initial broad run failed `TestInspectCtxclawBinaryRecognizesCompatibleVersion`
  with `signal: killed` at its 3s timeout under simultaneous cross/race builds;
  rerun and final full suite passed. No unrelated code changed.
- Full `go test -race ./pkg/tools ./pkg/agent`: agent PASS; tools FAIL due to
  races in `TestFilesystemTool_ReadFile_Timeout` and
  `TestFilesystemTool_ListDir_Timeout` (cleanup writes filesystem test hooks
  while timed-out goroutines read them). These files are unchanged from base.
  This is a known verification limitation, not a clean full-race claim.
- Targeted race run: `go test -race ./pkg/tools ./pkg/agent -run 'TestNative|TestLocalDMOnly|TestAtomicQMSHook|TestGiteaNames|TestGiteaArgumentsRedacted|TestGiteaErrorDetails|TestRejectedLegacy' -count=1`:
  tools 1.864s, agent 2.391s, both PASS.
- Windows amd64 `go test -c` for tools and agent with separate temporary
  executable outputs: both exit 0. No cross-built executable was run.
- Mutation: narrowed atomicqms_ sensitivity to atomicqms_mcp; registry prefix,
  saved-history registered/rejected names, and after-tool hook redaction tests
  failed. Restored source, final focused/race/full checks passed.
- `gofmt -l` for all changed Go files and `git diff --check`: no output.
- Snapshot JSON was re-parsed and its 48-tool compact-array hash independently
  rechecked after embedding; full captured definitions are unmodified.
- Execution uses a registry-local immutable membership map, not a persistent
  cache; per-call connector/auth/cancellation/redaction logic is unchanged.
- Self-review complete; Rachel's independent correctness/architecture review
  returned no actionable findings and Max accepted it. Nathan's subsequent mock
  auth-boundary regression work is recorded below. Max owns commit/publish stages.
- Ruling: preserve no-error AgentLoop API; failed catalog construction emits a
  sanitized diagnostic and returns no adapters, with no fallback. Loader tests
  prove all-or-nothing construction; registration returns immediately on error.
- Ruling: `apply_patch` tool/executable unavailable; used scoped Python edits in
  the designated worktree. No external publication, commit, push or live calls.
- Test command output is outside the repository in session temporary storage:
  `static-catalog-{red1,green1,red2,green2,red3,green3,focused,all,race,all-rerun,race-focused,mutation,final-all,final-race,final-focused,windows-tools,windows-agent}.txt`.
- Limitations: one subsequent failed benchmark pair is recorded below; no full
  server drift preflight or performance benefit is established. Recurring schema
  billing is possible. Scope/config flags/source equivalence remain unverified.
  Snapshot write advertisements are not permissions. UNSAFE/nonmerge remains.


## Coordinator closeout and subsequent evidence (2026-12-02)

- [x] Rachel independently reviewed tracked and untracked implementation, verified
  the exact 48-tool digest, and ran focused/race/tools-agent/broad checks; no
  actionable correctness or architecture findings. Max accepted the outcome.
  Packet: `docs/ops/native-mcp-static-catalog-independent-review.md`.
- [x] Nathan completed mock flat-argument/identity isolation and revocation
  regressions in the existing fixture: flat tool/arguments/sender stay operation
  data; trusted context selects identity; one revoked user is blocked while the
  second continues with its own bearer. No tools/list is allowed.
- [x] Nathan's bound-operation mutation (allow flat args[tool] to select remote
  operation) failed routing assertions; exact source restored. Focused native
  tests and focused race check passed. Evidence:
  `static-catalog-auth-regression-evidence.md` and associated green, focused,
  mutation and race output in session temporary storage. These mock checks do not
  establish live OAuth revocation or production authorization safety.
- [x] Max reports final tools/agent test and build PASS. This coordinator report
  is distinct from Rachel's earlier independent checks and Chloe's Windows compile.
  Full-race filesystem timeout-hook races remain the documented unchanged limit;
  no clean full-race result is claimed.
- [x] Jefferson benchmark evidence captured: `scbench-8lb1jfrq`, exactly one pair,
  both end-to-end attempts failed, then stopped. Four upstream requests spent
  103,559ms rounded process time / 102,457ms RunJob wall time / 24,289 known tokens
  plus unknown failed-request usage. Static directly read verified repository JSON
  before its answer failure. No live tools/list instrumentation; zero-discovery
  tests passed. No further trials, performance pass or statistical success.
- [x] Docs-only evidence update records benchmark facts/fingerprints/limitations:
  `docs/ops/native-mcp-static-catalog-performance-2026-12-02.md`; guide and review
  packet updated. No product edits or new live calls in this documentation step.
- Owner feature goal implemented: full captured 48-operation startup definitions
  replace runtime native discovery. Performance remains unproven; comprehensive
  security review and inherited risks remain unresolved. Ready for Max's evidence
  publication gate only; **UNSAFE / nonmerge; no merge or deployment**.
