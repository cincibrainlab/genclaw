# Native MCP static catalog independent review packet

Date: 2026-12-02. Reviewer: Rachel, independent correctness/architecture reviewer for Max.

## Status and authority

**UNSAFE / nonmerge sandbox. No merge, release or deployment approval.**

Rachel found no actionable correctness or architecture findings in the reviewed
uncommitted implementation. Max accepted that review outcome. This is not a
performance pass, comprehensive security approval, or approval of subsequent
product changes. Chloe may continue product edits; the next reviewer must inspect
the actual final diff rather than treating this packet as approval of later edits.

- Worktree: `/private/var/folders/0h/8zwvzb6s2d5f43zc22x1l4xr0000gq/T/opencode/genclaw-static-catalog-20261202`
- Branch: `perf/native-mcp-static-catalog-20261202`
- Base: `d460c9c` (`d460c9cc2fec9eda02b67a3c394c08a7fb561b84`, PR #84).
- Reviewed state: uncommitted changes on that base, including untracked catalog,
  loader, tests, spec and plan. No implementation head commit or PR is asserted.
- Governing design: `docs/superpowers/specs/2026-12-02-native-mcp-static-catalog-design.md`.
- Execution ledger: `docs/superpowers/plans/2026-12-02-native-mcp-static-catalog.md`.

## Owner-selected goal and snapshot

The owner explicitly selected hardcoded full startup definitions for all 48
captured operations, replacing runtime native discovery and inspection. Each
operation is advertised as `atomicqms_` plus its exact remote name with its full
captured description and input schema. Dynamic search, caching, invented
signatures and legacy fallback are not the selected design.

The embedded version-1 snapshot is `pkg/tools/native_mcp_catalog.json`.
Rachel independently recomputed the compact tools-array digest, retaining
original key order, and verified 48 definitions and 40,507 UTF-8 bytes:

`dbdce37f3fe3a0162a54671ba30cd78386b20ebbda7cf86b084b21835669788b`

Recorded capture provenance (not a fresh live observation by Rachel):

- Endpoint: `http://127.0.0.1:13102/mcp`; one discovery page.
- Capture: `2026-12-02T17:48:40.993Z` through `2026-12-02T17:48:41.148Z`.
- Reported server: `Gitea MCP Server` / `dev`; protocol `2025-03-26`.
- Recorded observed binary SHA-256:
  `61205f658c6fb3800d4a268b020e275ffa771b6011c3e584312815a8f8b55a43`.
- No source revision or source/binary equivalence is established. Server selection
  flags, token scope and grants are not independently verified. Write metadata
  is not an authorization grant. The capture is not proof of current inventory.

## Changed contracts and preserved boundaries

Reviewed production files: `pkg/tools/native_mcp_catalog.go`,
`pkg/tools/native_mcp_catalog.json`, `pkg/tools/native_mcp_tool.go`,
`pkg/tools/native_mcp_unsupported.go`, `pkg/tools/registry.go`, and
`pkg/agent/loop.go`, plus their changed tests and prototype documentation.

- `NewNativePrototypeTools` constructs all adapters before registration. Invalid
  catalog input yields no adapters; registration reports a sanitized error,
  never partial registration or fallback. Non-Unix construction is unsupported.
- Catalog parsing occurs at registry construction without network or credential
  requests. Returned parameter maps are independently deep-decoded. Full nested
  schemas are retained; comprehensive client JSON Schema validation is not claimed.
- Direct adapters accept flat operation arguments. The shared executor binds the
  exact static remote name and rejects nonmembers before transport. Execution
  initializes MCP then calls the operation, without `tools/list`, guessing,
  rediscovery or retry after unknown-operation errors.
- Existing tree reference, project-read block, nonlocal file-write block, inline
  file-write required fields, alias rejection and local-upload checks remain.
- Existing personal-DM provenance checks, local endpoint pin, anonymous-auth
  rejection, private control credential checks, fresh per-request user credentials,
  90-second timeout/cancellation, transport redaction and 4,000-byte result ceiling
  with reconciliation guidance remain in the shared execution path.
- All `atomicqms_` names, including rejected names, use the existing sensitive
  logging/hook/history policy. Side lanes retain default-deny classification for
  every native adapter. Legacy CLI execution and legacy-only response-file and
  pagination handling remain unchanged.
- The active native wrapper discovery/inspection/metadata-paging interface is
  retired. Low-level discovery remains for protocol tests/capture work.

These are preservation findings within an already unsafe prototype, not proof
that the inherited authorization, endpoint identity or disclosure risks are solved.

## Independently run verification

Rachel ran these commands in the designated worktree, without product edits:

```sh
go test ./pkg/tools ./pkg/agent -run 'TestNative|TestLocalDMOnly|TestAtomicQMSHook|TestGiteaNames|TestGiteaArgumentsRedacted|TestGiteaErrorDetails|TestRejectedLegacy' -count=1
go test -race ./pkg/tools ./pkg/agent -run 'TestNative|TestLocalDMOnly|TestAtomicQMSHook|TestGiteaNames|TestGiteaArgumentsRedacted|TestGiteaErrorDetails|TestRejectedLegacy' -count=1
go test ./pkg/tools ./pkg/agent -count=1
go test ./...
git diff --check
```

Results: focused tests PASS (tools 0.570s, agent 0.804s); focused race tests PASS
(tools 1.691s, agent 2.224s); uncached full tools/agent suites PASS (13.372s and
2.287s); repository-wide suite PASS, with some package results cached.
`git diff --check` was clean. `gofmt -l` on the catalog loader/tests, native
executor/tests/stub, agent registration implementation/tests produced no output.

An independent read-only Python check recomputed the approved digest and checked
all 48 descriptions, object schema shapes and prefixed provider name lengths.
It also confirmed `pkg/tools/filesystem.go` and `pkg/tools/filesystem_test.go`
are byte-identical to base.

### Maker-reported checks, not Rachel's independent checks

Chloe reports that the full tools/agent race run failed on filesystem timeout-test
hook cleanup races in `TestFilesystemTool_ReadFile_Timeout` and
`TestFilesystemTool_ListDir_Timeout`; those files are unchanged. Rachel verified
file equivalence, not the full-race failure or its root cause. Do not describe the
full race suite as passing.

Chloe reports successful Windows amd64 tools/agent compile-only checks using
`GOOS=windows GOARCH=amd64 go test -c` with separate temporary outputs. Rachel did
not rerun those cross-compilation checks. No Windows execution is claimed.

## Subsequent coordinator and regression evidence

Nathan's mock regression follow-up verifies that flat `tool`, `arguments` and
`sender` keys cannot override the bound operation or trusted identity. The same
adapter handles two verified users with distinct bearers; revoking one user's
mock access blocks that user while the other continues. Nathan reports focused
and race checks PASS; a mutation replacing the bound name with flat `args[tool]`
failed the routing assertions, then exact product bytes were restored. Rachel
read the follow-up evidence offline; these are Nathan's checks, not new Rachel
executions or proof of live OAuth revocation.

Max reports final tools/agent tests and build PASS. This is coordinator-reported
verification, not Rachel's independent rerun. The owner-selected feature contract
is implemented; the benchmark does not establish a performance improvement.

## Unresolved evidence and safety gates

- Jefferson subsequently ran one parent/static benchmark pair; both end-to-end
  runs failed and the attempt stopped (four upstream requests total). Static's
  first action directly read and verified repository JSON, but the answer failed.
  See `docs/ops/native-mcp-static-catalog-performance-2026-12-02.md` for exact
  measurements, fingerprints and limitations. Rachel checked artifacts offline;
  she made no live calls. No performance pass, speed/token/cost benefit or
  statistical success is claimed. Live wire tools/list was not instrumented;
  passing regression tests, not live wire evidence, establish zero discovery.
- No comprehensive independent security review is complete. Inherited endpoint
  identity, same-UID trust, token handling/disclosure, write confirmation and
  authorization limitations remain; catalog membership is not permission.
- Static drift is intentional and documented: no server pin proves current
  definitions or behavior. Updating the catalog requires a reviewed capture and
  rebuild. Server-side runtime schema validation remains necessary.
- Preserve the inherited **UNSAFE / nonmerge** designation. This packet authorizes
  no public review submission, merge, release, Homebrew change or deployment.

## Standalone prompt for the next independent reviewer

Act as an independent senior engineer reviewing the final SciClaw static native
MCP catalog change. Inspect the exact base and final head (or complete uncommitted
state), including untracked files; do not treat the maker's summary or Rachel's
prior no-findings result as proof. Use the spec and plan linked above.

Verify:

1. The final diff implements the owner's full 48-operation startup catalog without
   unrelated changes, invented signatures or lost nested schema constraints.
   Recompute the exact approved tools-array digest and inspect provenance limits.
2. Catalog failure is atomic, returned schemas do not share mutable state, both
   registration branches perform zero startup I/O, and non-Unix failure has no
   partial registration or CLI fallback.
3. Flat arguments map to the exact remote operation; initialization precedes
   `tools/call`; no active native path performs `tools/list`, discovery, inspection,
   automatic guessing or retry. Unknown static names fail before side effects.
4. Existing operation guards, DM/auth/pin/credential boundaries, cancellation,
   redaction, result bounds and conservative reconciliation advice are preserved.
   Prefix-sensitive logs/hooks/history cover registered and rejected names.
5. Side lanes expose no native adapters, while legacy CLI behavior, pagination,
   response-file handling and packaging remain unchanged where applicable.
6. Tests exercise meaningful negative cases and would catch prior behavior.
   Distinguish independently rerun checks from maker claims, known unchanged race
   limitations, and unmeasured performance/security assertions.
7. No dead paths, duplicate implementations, stale attempt artifacts, secrets or
   generated debris remain. Describe catalog update/rollback implications without
   suggesting that release or deployment has been authorized.

Return a verdict, findings by severity with file/line references, commands and
evidence independently checked, unverified claims, and the smallest remediation
needed for the next review gate. Do not merge, push fixes, post a public review or
make live calls without separate explicit authorization. A no-findings result
still does not remove the sandbox's nonmerge/security restrictions.
