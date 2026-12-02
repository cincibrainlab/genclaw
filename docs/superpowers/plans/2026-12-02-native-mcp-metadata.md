# Native MCP Metadata Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Remove the separate inspection turn when a metadata query finds the required native MCP schema.

**Architecture:** Add one optional query property to the existing native tool. Filter freshly discovered names/descriptions and reuse raw definitions and existing metadata paging; execution and authorization paths remain unchanged.

**Tech Stack:** Go standard library; existing Go tools tests and mock MCP/connector servers.

**Spec:** `docs/superpowers/specs/2026-12-02-native-mcp-metadata-design.md`

## Global Constraints

- **UNSAFE / nonmerge sandbox**, not a production fix; base PR #84 `d460c9c`.
- No persistent cache, hardcoded inventory, new dependency or new write execution.
- Query must omit tool and arguments; reject invalid combinations before side effects.
- Direct metadata ceiling 4,000 bytes; existing 512-byte UTF-8 chunks and SHA-256 continuation.
- No commit, push or publication by Chloe; return work to Max and Rachel.

## Review Focus

- Mixed-case, whitespace and Unicode query inputs follow literal lowercase substring rules.
- Schema-only matches do not expose unrelated definitions as search hits.
- Empty/invalid/combined query inputs cannot reach the connector or MCP.
- Large and changed inventories preserve digest-bound paging with no tools/call.
- Query requests retain personal-DM, endpoint authentication, trust and connector gates.

---

### Task 1: Metadata-only query and regression coverage

**Files:**
- Modify: `pkg/tools/native_mcp_tool.go` (parameters, validation and discovery branch).
- Test: `pkg/tools/native_mcp_tool_test.go` (reuse authenticated mock fixture).
- Modify: `docs/ops/genclaw-native-mcp-prototype.md` (API, limits and nonmerge warning).

**Interfaces:**
- Consumes: `(*nativeMCPPrototype).discover(ctx)` raw definitions and `nativeMCPMetadataPage`.
- Produces: `Execute(ctx, {"query": string, "offset"?: string, "metadata_sha256"?: string})` metadata containing `tools` full definitions and, only on no matches, a helpful `message`.

- [x] Add failing query assertions to the existing fixture: exact full schema under 4KB, case-insensitive name/description matches in discovery order, schema-only/no matches, no tools/call, invalid combinations before admissions, and query-specific gate failures.
- [x] Extend existing large-metadata tests with query reconstruction and digest-change rejection.
- [x] Run `go test ./pkg/tools -run 'TestNativePrototypeToolDiscoversAndCallsWithoutIdentityArguments|TestNativeMetadataQuery' -count=1`; expect query failures because query is unsupported.
- [x] Implement `query` validation and filtering in `Execute`; update `Description` and `Parameters`; preserve existing discovery, calls and pager.
- [x] Rerun the same focused command; expect PASS.
- [x] Update prototype docs with matching/no-match/continuation examples and inherited unsafe/nonmerge status.
- [x] Run `go test ./pkg/tools`, `go test ./...`, `gofmt` check and `git diff --check`; record actual results, limitations and red/green evidence in handoff.
- [x] Self-review complete diff and leave all changes uncommitted for Rachel/Max.

## Execution ledger

- Pre-flight: one task; no shared task interfaces. Exact worktree/base verified clean.
- Ruling: explicit subagent instruction overrides generic plan commit/publish steps and new approval pauses; owner already approved the small approach and said continue.


## Chloe verification / review handoff (2026-12-02)

- Files changed: `pkg/tools/native_mcp_tool.go`, `pkg/tools/native_mcp_tool_test.go`,
  `docs/ops/genclaw-native-mcp-prototype.md`, this plan and its linked spec.
- RED: `go test ./pkg/tools -run 'TestNativePrototypeToolDiscoversAndCallsWithoutIdentityArguments|TestNativeMetadataQuery' -count=1`
  exited 1: six metadata-query subtests reported `unsupported prototype argument`;
  invalid-query assertion also failed. Initial cold compilation exceeded the
  120s command window; rerun completed and demonstrated the expected failure.
- GREEN: same command exited 0 (`pkg/tools`, 0.622s).
- Full tools suite: `go test ./pkg/tools` exited 0 (11.010s).
- Broad suite: `go test ./...` exited 0; all 43 listed package entries passed
  or had no test files (tools reused its successful cached run).
- Mutation check: changed the new name OR description predicate to AND;
  name-only, description-only, order and UTF-8 metadata reconstruction failed.
  Restored exact source and reran
  `go test ./pkg/tools -run 'TestNativePrototypeToolDiscoversAndCallsWithoutIdentityArguments|TestMetadataPageBoundsAndUTF8' -count=1`:
  exited 0 (0.646s).
- `gofmt -l` on both changed Go files and `git diff --check`: no output.
- Self-review: small isolated metadata branch; existing call path, transport,
  discovery bounds and pager untouched. No new dependencies or caches.
  Independent Rachel/Nathan review remains the coordinator's next gate.
- Evidence output is outside the repository in the session temporary directory:
  `native-mcp-metadata-{red,green,tools,all,mutation}.txt`. No secrets or runtime
  logs were added to the repository.
- Limitations: `repo_read` size evidence uses a representative synthetic schema,
  not the live endpoint's current schema; no live benchmark had been run at
  Chloe's handoff. Max's subsequent failed live acceptance is recorded below.
  Large or broad searches can still page. No production-safety claim; PR #84's UNSAFE /
  nonmerge designation and unresolved write/authentication risks remain.
- Ruling: `apply_patch` is unavailable (not exposed and executable search found
  none), so scoped Python text edits were used in the verified worktree.
- Task 1: complete for implementation handoff, uncommitted at `d460c9c` on
  `perf/native-mcp-metadata-20261202`; no push, commit, public post or PR created.

## Max performance acceptance gate

Implementation and independent code/security/pruning reviews passed. The live acceptance test failed both before and after a wording-only clarification. See `docs/ops/native-mcp-metadata-performance-2026-12-02.md`. Publication is an explicitly blocked draft experiment, not completed optimization; issue #85 remains open. Stop further retries or redesign without an owner decision.
