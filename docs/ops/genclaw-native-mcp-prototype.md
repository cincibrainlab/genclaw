# GenClaw native MCP prototype

This branch contains an **unregistered transport prototype**, not a safe or
usable GenClaw integration. The existing `atomicqms_mcp` tool still uses the
CLI and its existing credential behavior. Do not deploy this branch as a
per-user or DM-only solution; do not use a shared administrator credential.

The prototype accepts an endpoint and an HTTP client from its caller, performs
MCP initialization, paginated tool discovery, and structured tool calls. An
unregistered per-job bridge can request a credential from the experimental
connector and send it to an MCP server; no production job or tool invokes it.
No endpoint or credential defaults are defined. Do not reuse its session across
users or concurrent jobs.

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
  identity field. The connector's dynamic job control API in stack commit
  `66ef7c5` issues capabilities for an attested user and personal-DM job and
  tombstones cancelled job IDs even when cancellation precedes admission.
  The connector also requires a confidential-client secret for introspection
  and checks the exact stored scope at token release, not throughout the
  lifetime of a released token. Its current allowlist supports `read:user`
  and `read:user read:repository`. Do not mint capabilities in the model, accept
  raw sender IDs as proof, bypass introspection, or assume this is production
  least privilege. The unregistered per-job bridge obtains a token through
  this socket for each MCP HTTP request and supplies it as a bearer token. An
  unregistered launcher can now admit a random job ID using per-job sender/DM
  evidence, a private control key, and a bounded expiry, then cancel it on
  return or cancellation. Cancellation supplies the original expiry and any
  failure is reported as unconfirmed. An unregistered prototype tool reads a
  supplied control-key file from an owner-only directory and owner-only
  regular file. No agent entry point invokes it or selects its configuration.
  The owner accepts same-UID callers as trusted **for the local prototype only**:
  a process with the socket owner's privileges can use or inspect capabilities.
  This is not a production security guarantee. Unconfirmed cancellation may
  leave a binding until expiry; connector restart clears in-memory state.
- Local MCP server source accepts request bearer tokens and disables a static
  token in its OAuth mode. The owner reports a disposable OAuth-only endpoint
  at `http://127.0.0.1:13102/mcp` rejects missing and invalid bearers; that
  observation has not been independently repeated here and successful
  real-user authorization remains unverified. Never use a server that can
  fall back to a shared credential.
  The bridge accepts HTTPS or literal loopback HTTP only, rejects redirects,
  and blocks responses containing the current access token in raw or
  JSON-decoded form. This is not a complete defense against a malicious server
  encoding or transforming a credential. It must not be registered until the
  endpoint's identity, token handling, and response/log redaction are verified.
- The unregistered tool discovers operations and rejects undiscovered calls.
  It deliberately blocks `project_read` and `create_or_update_file` pending
  preservation of pagination and upload safeguards; full #62 coverage remains
  incomplete. Server operators control advertised operations.
- Preserve project-list pagination and incomplete-result protection, bounded
  timeouts/cancellation, safe local uploads, log redaction, and conservative
  reconciliation guidance for all potentially mutating operations. Agent
  after-tool and tool-error hooks redact `atomicqms_mcp` results, but broader
  hook and session exposure still needs review; write confirmation remains an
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
