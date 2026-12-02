# Native MCP metadata query design

Status: owner-approved approach, recorded by Chloe for Max; issue #85.
Base: PR #84 `d460c9c`. **UNSAFE / nonmerge sandbox**, not a production fix.

## Intent and scope

The reported benchmark took four model calls, 37,767 tokens and 10.610s on
native versus two calls, 18,904 tokens and 6.963s on the tagged release.
Native tool work was 807ms; names → inspection → read → answer adds a model
turn. Return relevant schemas during discovery to make inspection optional.
These are reported baseline measurements, not a measured improvement.

## Approaches

- Selected and authorized: optional metadata-only `query` on the existing tool,
  returning matching full advertised definitions in the same bounded response.
- Names-only search retains the extra inspection turn, so does not solve this.
- Persistent caching, hardcoded inventory and automatic execution are excluded:
  they add stale metadata, authorization or mutation risk without being needed.

## Interface and matching

`{"query":"repository"}` must omit both `tool` and `arguments`. `query` must
be a nonempty string after trimming surrounding whitespace. Builder choice:
case-insensitive literal substring matching (Go `strings.ToLower`/`Contains`)
on either operation name or advertised description, not on schema contents;
no tokenization, ranking, regex, or fuzzy matching. Preserve discovery order.
Return a JSON object with `tools` (full raw definitions including `inputSchema`)
and a `message` explaining no matches only when `tools` is empty. No matches
are successful metadata, not permission to execute a guessed operation.
Reject query/type/combination errors before DM checks, network or connector
side effects. No-query discovery, explicit inspection and operation calls
retain their current behavior. No new write execution is introduced.

## Bounds and security

Discover dynamically for each request through the existing authenticated,
verified-personal-DM connector path. Never bypass trust pins, auth probes,
unknown-operation denial, cancellation or transport redaction. No persistent
cache or dependency. Metadata up to 4,000 bytes returns directly; larger
metadata uses the existing 512-byte UTF-8 chunks and SHA-256 continuation.
Repeat the same query with `offset` and `metadata_sha256` for continuation;
changed result bytes fail closed. A representative `repo_read` schema must fit
in one response. Many or large matches may still need paging and model turns.

## Verification and non-goals

Test dynamic name/description matching, full schemas, stable order, no matches,
no schema-content matches, invalid inputs before side effects, no tool calls,
DM/auth/trust/connector failures, and large/changed query metadata paging.
Run focused and full tools tests, then the broadest practical Go suite.
No live benchmark, production safety claim, external publication, commit,
push, merge, deployment, or unrelated fix is authorized for Chloe's task.
