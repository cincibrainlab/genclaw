# Native MCP static catalog design

Status: owner-directed design; complete capture approved and implementation
authorized by Max. Base PR #84 `d460c9c`, not the failed #87 approach.
**UNSAFE / nonmerge sandbox**, not a production security fix.

## Intent and approaches

Expose all captured native operation names, descriptions and full input schemas
to the model at registry construction, eliminating runtime discovery/inspection
turns. Owner selected an embedded, versioned JSON catalog with one direct Tool
adapter per remote operation (`atomicqms_` + exact remote name). Dynamic search
retains discovery turns and was rejected; lazy/persistent caching adds stale
state and is excluded. No new dependency, configuration flag, fallback or live
startup request. Full schemas are sent in provider tool definitions; they may
incur recurring input-token billing each model call. Fewer turns is not proof
of lower tokens, latency or cost; measure separately after authorization.

## Source of truth and capture gate

William is capturing full definitions from the authorized endpoint on port
13102 into the session temporary `static-catalog-capture-20261202.json`.
The artifact is approved: 48 definitions, one page, tools digest
`dbdce37f3fe3a0162a54671ba30cd78386b20ebbda7cf86b084b21835669788b`. Do not invent signatures or copy legacy
inventory as authority. Before implementation, Max must confirm capture is
complete (all discovery pages), authorized, attributable to the intended
endpoint/server/version where observable, and safe to embed. Preserve exact
names, descriptions and full inputSchema, including nested constraints; keep
other definition fields in the snapshot. Record available timestamp, source,
operation count and SHA-256 provenance, without claiming an unobserved server
revision. Missing permissions or incomplete provenance remain explicit blockers.
No credentials, personal metadata or runtime logs enter the repository.

## Catalog and registration

Embed `pkg/tools/native_mcp_catalog.json` as a versioned object with
`version: 1`, a non-secret provenance object, and `tools: [full definitions]`.
Parse at native registry construction, not via a process-global cache; do not
read credentials or contact MCP/connector. Reject unsupported versions, malformed
or trailing JSON, empty inventories, invalid/duplicate remote or prefixed names,
missing/invalid descriptions and non-object inputSchema. Require object-shaped
schema definitions (`type: object`); preserve their full contents, do not
normalize away constraints. Validate names against existing provider function
name constraints before registration; do not truncate or silently rename.
Capture violating supported name/schema shape blocks implementation until Max
resolves it, rather than inventing a translation.

Proposed API: `NewNativePrototypeTools(endpoint, socket, controlFile string,
localMode bool) ([]Tool, error)`. Build and validate the entire slice before any
registration. Existing `createToolRegistry` and public AgentLoop constructors
return no error: on catalog failure report one sanitized initialization error,
register **zero native tools**, never legacy fallback, and otherwise preserve
the registry API. This is native-tool unavailability, not process startup
failure. Do not panic, partially register, or quietly substitute a small list.
Both native registration branches use this API. Non-native CLI registration is
unchanged. Non-Unix implementation returns the same signature with a sanitized
unsupported-platform error and no tools.

Each adapter stores an immutable remote name, description and schema bytes.
`Parameters()` returns a fresh deep-decoded map each time; mutation by a caller
or another registry cannot change catalog state or another adapter's schema.
`Execute(ctx, arguments)` accepts the operation's arguments directly, not the
old wrapper envelope. Static catalog membership is checked before side effects;
unknown names fail closed. No client-wide JSON Schema validator exists: full
schema advertisement is not complete client-side validation. Preserve existing
operation-specific validation and server-side runtime validation.

## Shared execution and security boundary

Refactor the current native wrapper into a shared operation executor. Preserve
its guards once, before transport: required tree_sha, project_read block,
nonlocal create_or_update_file block, trusted local endpoint pin, inline-write
required fields and alias/local-upload rejection. Preserve 90s cancellation,
verified personal-DM checks, anonymous-auth rejection, owner-only credential
checks, fresh per-user/per-request connector credentials, initialization,
transport redaction and 4,000-byte result rejection with reconciliation advice.
Execution performs initialization then tools/call, **never tools/list**.
No automatic operation guessing, rediscovery or retry after unknown-tool or
schema errors. Catalog membership cannot prove current server inventory or
behavior. Full preflight drift detection is impossible without a server pin;
no such claim is made. Transport failures preserve conservative unknown-remote-
state reconciliation guidance.

Remove obsolete wrapper metadata/search/inspection/paging from the active native
route, retiring superseded native wrapper constructors/tests rather than leaving
a hidden discovery entry point. Keep low-level MCP discovery needed by protocol
tests/capture work; legacy non-native wrapper and its pagination are unchanged.
Use existing `IsGiteaMCPLogSensitive` at every current callsite, broadened to all
`atomicqms_` names (including rejected names), retaining legacy aliases. Cover
registry logs, hook args/results/errors, provider history and stored tool-result
sanitization; inspect exact-name special cases before deciding whether they
remain legacy-only. Side lanes still exclude every direct native adapter by
existing default-deny capability classification; read-only server annotations
do not relax that classification.

## Scope and evidence

Touch catalog/loader/adapters, native executor and non-Unix stubs; registry
sensitivity helper; two native registration branches; their connected tests;
and prototype/capture documentation. No production config, connector/server,
credential scope, permission model or legacy CLI behavior changes.

Use TDD for loader failures, independent schema maps, zero startup I/O, direct
calls without discovery, unknown-name denial, unchanged guards/cancellation/
redaction/result bounds, both registries, side lanes and prefix redaction.
Reuse existing mock fixtures/security tests, not a duplicate security suite.
Run focused tools/agent tests then `go test ./...`, race tests for changed
packages where practical, and a non-Unix compile check. Independent Rachel/
Nathan review follows implementation; Max retains publish/commit authority.
