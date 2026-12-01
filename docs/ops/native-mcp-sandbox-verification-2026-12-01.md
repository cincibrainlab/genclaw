# Native MCP local sandbox verification — 2026-12-01

## Purpose and policy boundary

This is a nonmerge, disposable local-demo snapshot, not an integration or
replacement for [GenClaw PR78](https://github.com/cincibrainlab/genclaw/pull/78).
The sandbox starts at `53795f993022bbc73b531e90da4b04c5610971c3` on branch
`sandbox/native-mcp-direct-discovery-20261201-rachel`. The proposed draft base
is PR78's `feature/genclaw-native-mcp-prototype` at
`5144f30c3dd65595b77c5df10b7795da268fc410`; that existing branch remains untouched.

**Sandbox exception, not safety fulfillment:** PR78 blocks all native operation
calls. This snapshot instead permits advertised operations, including writes,
for trusted disposable testing. It does not enforce the approved execution-layer
confirmation, slash-command, target-consistency or conditional-mutation gates.
Do not merge, deploy, or infer production readiness from successful tests.
Retain `docs/superpowers/plans/2026-11-30-mcp-write-safety.md` verbatim from
`5144f30` as the integration policy; the sandbox does not supersede it.
The two commits differ in only that plan, the native tool and its test, and the
prototype operations document. The other three paths intentionally retain the
sandbox snapshot, not the discovery-only implementation.

Paired connector: [GenClaw Stack](https://github.com/cincibrainlab/genclaw-stack),
branch `publish/direct-connector-read-scopes-20261201`, based on
`2a21a58169f203089769d7220bf570b7b2e61500`, published at `27cefe0` in
[sandbox draft PR24](https://github.com/cincibrainlab/genclaw-stack/pull/24).
Its direct authenticated sender
interface replaces admission/cancellation capabilities; use the matching client
and connector together. Existing [Stack PR13](https://github.com/cincibrainlab/genclaw-stack/pull/13)
is not replaced by this sandbox publication.

## Snapshot scope

Twenty-one transferred paths cover direct sender transport, credential-change
invalidation, bounded JSON/SSE and discovery, schema inspection/recovery,
metadata paging, local endpoint pinning, local inline-file support, and Fluxer
compatibility. Source bytes and deletions match the reviewed candidate exactly.
Both `pkg/providers/codex_provider.go` and its test remain unchanged from
`53795f9`: the unrelated optional provider-header experiment is excluded.
No other behavior changes were made during preparation.

Trust is explicitly same-UID and local-only. Sender/DM provenance comes from
the trusted adapter; the connector trusts its caller's assertion. Endpoint pins
identify an address, not the listening process. Introspection is point-in-time;
already released tokens cannot be recalled. Newly advertised operations are not
authorization-approved merely because the server advertises them. Errors remain
opaque; all writes require separate verification and production safeguards.

## Fresh verification of the pruned publication copy

The following commands completed with exit 0 after excluding the provider
experiment:

```sh
go test -p 1 ./...
go build ./...
go test -race ./pkg/tools -run '^(TestNative|TestDirectConnector|TestMetadataPage)' -count=1 -timeout 90s
GENCLAW_TEST_CONNECTOR_BINARY=<fresh prepared Stack connector binary> go test -race ./pkg/tools -run '^TestDirectConnectorProcessReadOnly$' -count=1 -v -timeout 45s
```

The process test reported `TestDirectConnectorProcessReadOnly` PASS against the
freshly built paired publication connector. It uses synthetic OAuth/MCP servers,
not live services, human identity acceptance, or a real read-only grant.
These checks validate the pruned source copy; no current live acceptance is
claimed. Final patch hygiene and source-equivalence checks accompany handoff.

## Historical isolated evidence and limits

An earlier isolated read-matrix run reported 23 successful operations out of 25.
`project_read` was blocked by the pagination safeguard; `wiki_read` failed and
its direct wiki-list API returned HTTP 404, with cause unestablished. Eleven
successful responses were only 41 bytes and several fixtures were empty;
success does not establish populated-list behavior. A separate earlier isolated
Luna DM first requested unadvertised `get_file`, followed discovery/schema
guidance to `get_file_contents`, and returned the complete actual file.
These are historical observations from local evidence, not independently
reproducible public service results or current-demo readiness.

All 20 advertised write-hint operations, other untested submethods, real local
uploads, and two-user production isolation remain unverified. Project calls and
local-path uploads are blocked. Local inline writes remain enabled but are not
proved safe by successful reads or synthetic tests.

A later fresh human DM `1577403112644149248` on 2026-12-01 failed at the first
provider call with zero tool invocations. It did not exercise discovery or file
recovery. Before/after snapshots retained the same 445-byte file, SHA-256
`1f38b148591b024f56cd04fa661758d758dd31d855a225c4645126e76be72f32`, blob
`789114fa1dd4ac612f911ac2ad7030e7fce16724`, and main commit
`77c70258556940af8828f234f4304edc1b5c1657`. That preservation is not proof of
absence of every possible external or off-branch mutation. Current acceptance
remains blocked; the underlying provider failure is not diagnosed here.

Historical demo binary SHA-256
`be2529b01ed3e16535eafd17f283b234d522038e607e1c347cfee84ed596196b`
belongs to the pre-exclusion candidate. It is not a binary hash for this pruned
publication source. No credential, raw local log, encrypted store, executable,
or demo runtime artifact is included in this packet.

## Standalone independent review request

Review this exact sandbox diff against both its `53795f9` snapshot ancestry and
proposed `5144f30` draft base. Use repository code/tests and the public PR/issue
policy, not this narrative alone. In particular inspect:

- Preservation of PR78 and its published safety plan, prominent disclosure that
  this sandbox removes operation blocking, and absence of merge/deployment or
  confirmation-fulfillment claims. Compare Nathan's requirement in
  [issue62](https://github.com/cincibrainlab/genclaw/issues/62#issuecomment-7281774062).
- Authenticated sender and personal-DM checks, missing/forged provenance,
  endpoint/key/socket ownership, redirect rejection, no credential fallback,
  introspection/scope checks, token rotation and cancellation limits.
- Direct client/connector compatibility; bounded JSON/SSE, token-echo rejection,
  discovery cursor/aggregate bounds, metadata digest/UTF-8 continuation,
  unknown-name guidance and proof unknown operations do not invoke tools.
- Write exposure and lack of execution-layer approval, project/upload blocks,
  result limits, concurrency/session isolation and opaque error limitations.
- Fluxer vendor/default-Discord compatibility, removed launcher coverage,
  provider-experiment exclusion, and lack of secrets/generated debris.
- Run relevant tests and the paired synthetic process test independently.
  Distinguish historical local assertions from public/reproducible evidence;
  do not call failed live acceptance or untested writes successful.

Return findings by severity with file/line evidence, commands and outcomes,
unverified claims and minimal remediation. Do not merge, deploy, push fixes, or
interpret approval for disposable testing as production approval.
