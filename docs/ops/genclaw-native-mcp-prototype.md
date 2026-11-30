# GenClaw native MCP prototype

This branch contains an **unregistered transport prototype**, not a safe or
usable GenClaw integration. The existing `atomicqms_mcp` tool still uses the
CLI and its existing credential behavior. Do not deploy this branch as a
per-user or DM-only solution; do not use a shared administrator credential.

The prototype accepts an endpoint and an HTTP client from its caller, performs
MCP initialization, paginated tool discovery, and structured tool calls. It
does not choose an authentication scheme, source credentials, or connect to
Fluxer or AtomicQMS. Its HTTP client must eventually come from a trusted
per-job connector. No endpoint or credential defaults are defined. Do not
reuse its session across users or concurrent jobs.

Every prototype HTTP request now requires a matching per-job `discord` sender
and destination, a non-bot/non-webhook message, and a fresh channel lookup using
a supplied Discord bot session. The lookup must return a type-1 personal DM
with no guild and exactly the initiating user as the other recipient. Missing,
group, guild, mismatched, or failed evidence blocks the MCP request. The gate
is disconnected from a registered MCP tool: the Discord adapter now supplies
in-memory event evidence and the agent replaces it at each job boundary.
Evidence is deliberately not serialized; resumed jobs, slash commands, edits,
and synthetic jobs have none and fail closed. It does not establish that the
configured session points to the intended Fluxer instance or that its gateway
is authenticated as expected; those remain integration prerequisites. The gate
does not change normal bot message delivery or verify connector credentials.

## Blockers before wiring to the agent

- Establish trusted adapter-to-job Fluxer provenance. PR #77
  carries an **unverified** sender, not proof of a DM or authentication. Block
  all execution when DM status is absent, uncertain, or represents a guild.
  Replace inherited destination context on every job and clear it for synthetic
  jobs; revalidate restored jobs and test concurrency. Do not send live
  messages until the coordinator confirms safety.
- Agree with the connector implementation on endpoint configuration, caller
  authentication, identity integrity, per-user credential lookup/refresh,
  missing and revoked credentials, and transport security. No shared fallback.
  Confirm how the connector provides an authenticated HTTP client without
  exposing tokens to model context, process arguments, hooks, or logs.
- The experimental connector provides owner-only Unix socket
  `POST /v1/access-token` with an opaque per-job bearer capability and no
  identity field. It requires a trusted launcher to attest the Fluxer identity
  and personal DM and bind a random capability before startup; that launcher
  and its trusted handoff do not exist. Bindings are immutable until restart.
  The connector also requires a confidential-client secret for introspection
  and checks the exact stored scope at token release, not throughout the
  lifetime of a released token. Its current allowlist supports `read:user`
  and `read:user read:repository`. Do not mint capabilities in the model, accept
  raw sender IDs as proof, bypass introspection, or assume this is production
  least privilege. The unregistered Unix-socket client only exercises this
  protocol; no trusted capability launcher or MCP credential handoff is wired.
  The model-accessible shell and connector must not share a UID: a process with
  the socket owner's privileges can potentially use or inspect capabilities.
  The connector's startup-only bindings cannot admit independently arriving
  concurrent jobs without a trusted dynamic provisioning mechanism.
- Integrate discovery and enforce that calls match discovered operations.
  Every advertised operation, including writes, becomes available; server
  operators control the advertised inventory and must understand this risk.
- Preserve project-list pagination and incomplete-result protection, bounded
  timeouts/cancellation, safe local uploads, log redaction, and conservative
  reconciliation guidance for all potentially mutating operations. Hooks
  currently may receive unredacted tool data; write confirmation remains an
  unresolved separate concern. The prototype does not implement these gates.
- Confirm MCP protocol version and transport with the actual connector. The
  prototype only accepts JSON responses for protocol version 2025-03-26; it
  does not support SSE responses, resumability, or session shutdown. It is not
  concurrency-safe and requires a per-job timeout supplied by the caller.
- Verify the Fluxer identity boundary, two-user isolation and permissions,
  credential failure cases, DM-only disclosure, and a disposable local
  AtomicQMS end-to-end flow before deployment. No live service was contacted.

Retain the CLI and its packaging until the integrated native path preserves
required functionality and stack consumers are coordinated.
