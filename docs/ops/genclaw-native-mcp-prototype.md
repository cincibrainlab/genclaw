# GenClaw native MCP prototype

This branch contains an **opt-in local prototype**, not a production-ready
GenClaw integration. With native mode disabled, the existing `atomicqms_mcp`
tool still uses the CLI and its existing credential behavior. With native mode
enabled, it replaces the CLI tool and never falls back to it, even when
configuration or credentials are missing. Do not deploy this as a per-user or
DM-only production solution; do not use a shared administrator credential.

The prototype accepts an endpoint and an HTTP client from its caller, performs
MCP initialization and structured tool calls through an embedded static catalog. A
per-execution bridge can request a credential from the experimental connector and
send it to an MCP server when explicitly enabled.
No endpoint or credential defaults are defined. Do not reuse its session across
users or concurrent jobs.

Every prototype HTTP request now requires a matching per-job `discord` sender
and destination, a non-bot/non-webhook message, and a fresh channel lookup using
a supplied Discord bot session. The lookup must return a type-1 personal DM
with no guild and exactly the initiating user as the other recipient. Missing,
group, guild, mismatched, or failed evidence blocks the MCP request. The gate
uses in-memory event evidence supplied by the Discord adapter, replaced by the
agent at each job boundary.
Evidence is deliberately not serialized; resumed jobs, slash commands, edits,
and synthetic jobs have none and fail closed. It does not establish that the
configured session points to the intended Fluxer instance or that its gateway
is authenticated as expected; those remain integration prerequisites. The gate
does not change normal bot message delivery or verify connector credentials.

## Static catalog snapshot (2026-12-02)

**UNSAFE / nonmerge sandbox:** inherited PR #84 limitations remain. This is not
a production security fix, permission change or deployment recommendation.

The version-1 embedded `pkg/tools/native_mcp_catalog.json` preserves the full
48 definitions captured in one page from the running
`http://127.0.0.1:13102/mcp` between `2026-12-02T17:48:40.993Z` and
`2026-12-02T17:48:41.148Z`. Server identity reported `Gitea MCP Server` / `dev`,
protocol `2025-03-26`. Capture tools SHA-256 (compact JSON array, original key
order): `dbdce37f3fe3a0162a54671ba30cd78386b20ebbda7cf86b084b21835669788b`.
Observed binary SHA-256:
`61205f658c6fb3800d4a268b020e275ffa771b6011c3e584312815a8f8b55a43`.
No source revision or source/binary equivalence is established. Server selection
flags and token scope remain unverified; metadata advertises writes despite the
requested existing read-only grant. Inventory is **not** an authorization grant.
The captured `create_or_update_file` schema has no `encoding` field; none was
added. No credentials or runtime logs are embedded.

Each adapter is named `atomicqms_` plus its exact remote name. Its Parameters
map is independently decoded, preserving all captured nested schema fields.
There is no general client JSON Schema validator: the existing operation guards
remain, and the server validates runtime operation arguments. Catalog loading
rejects malformed, empty, unsupported or duplicate definitions atomically;
on failure native tools are disabled with a sanitized diagnostic, never partial
registration or CLI fallback. Non-Unix systems disable native tools. Side lanes
still exclude all native operations, even those with read-only annotations.

Static definitions are ingested at registry construction, without dynamic
inventory discovery, caching or refresh. Catalog drift can produce unknown-tool
or schema errors; execution does not guess names, retry, rediscover, or silently
fall back. Reconcile remote state before retrying potentially mutating requests.
No server pin establishes current inventory, so full preflight drift detection
is not provided. A catalog update requires another reviewed authoritative
capture and rebuild.

Full schemas are included in model tool definitions and may incur recurring
input-token billing on every model call. Jefferson's subsequent benchmark ran
one parent/static pair; both final answers failed, then the attempt stopped.
Static directly read verified repository JSON on its first action, but no
speed, token, cost or statistical success claim follows. Static schema bytes
were 56,213 versus 19,542 parent; first prompt tokens were 15,214 versus 9,010.
Failed-request usage is unknown. Live tools/list was not instrumented; regression
tests establish zero discovery. See
`docs/ops/native-mcp-static-catalog-performance-2026-12-02.md` for the failed-pair
measurements, fingerprints and limits. Feature goal implemented; performance
unproven; UNSAFE/nonmerge remains.

## Local-only configuration

Configure an existing SciClaw JSON configuration file with the following
non-secret paths (replace the example paths with actual private local paths):

```json
{
  "tools": {
    "native_mcp": {
      "enabled": true,
      "endpoint": "http://127.0.0.1:13102/mcp",
      "connector_socket": "/private/owner-only/connector.sock",
      "control_key_file": "/private/owner-only/control-key"
    }
  }
}
```

The connector must run the matching direct authenticated sender interface with
an independently generated control key, configured introspection and an
explicitly linked test user. The control-key file must
contain the same key, be owner-only and regular, and live in an owner-only
directory; the socket and its directory must also be owner-only. Do not put the
key in configuration, model prompts, command arguments or logs. An existing
config file is required for environment overrides to be parsed by `LoadConfig`.
Equivalent optional environment variables are
`PICOCLAW_TOOLS_NATIVE_MCP_ENABLED`, `PICOCLAW_TOOLS_NATIVE_MCP_ENDPOINT`,
`PICOCLAW_TOOLS_NATIVE_MCP_CONNECTOR_SOCKET`, and
`PICOCLAW_TOOLS_NATIVE_MCP_CONTROL_KEY_FILE`; none contains a secret value.
For local mode, create an owner-only regular file named by appending
`.mcp-endpoint` to `control_key_file`, containing the exact operator-trusted
loopback MCP URL. Missing or mismatched pins fail closed. This pins an address,
not the identity of its listening process; same-UID and listener impersonation
remain unresolved. A 401 probe does not prove server identity or absence of
static-token fallback. Use only the disposable OAuth-only MCP endpoint.

For a separate non-admin test bot, add the following to the same config using
the operator-confirmed Fluxer compatibility origin and a single test user:

```json
{
  "channels": {
    "discord": {
      "enabled": true,
      "local_dm_only": true,
      "local_user_id": "<linked-test-user-id>",
      "local_bot_id": "<separate-test-bot-id>",
      "api_endpoint": "https://<confirmed-fluxer-host>/discord-compat/",
      "gateway_url": "wss://<confirmed-fluxer-host>/discord-compat/gateway"
    }
  }
}
```

Provide the **separate test bot token** privately via
`PICOCLAW_CHANNELS_DISCORD_TOKEN`, not in the config or chat. This mode rejects
the identified shared-admin bot ID, verifies the token's bot ID and an empty
guild list before opening the gateway, disables other channels and slash commands, and accepts or sends
only a verified one-to-one DM with the configured user. Interactions and edited
messages are ignored; typing, history, attachments, progress and replies are
guarded. The model-facing registry contains only the native MCP tool, and has
no shell, file, subagent, or arbitrary web tools. The test bot must not be in
any guild, and must not be the running production bot. Test-mode endpoint
rewriting is scoped to its session; the confirmed API and gateway must share an
origin and use HTTPS/WSS, except literal loopback HTTP/WS for mock tests.

No live connection or message was made by this change. After the owner
authorizes a test connection and confirms the separate bot and endpoint,
only a one-to-one DM with the configured user is permitted.
After that gate, an authenticated personal bot DM can invoke a direct operation
such as `atomicqms_get_repository_tree` with `owner`, `repo` and `tree_sha`
arguments directly (no wrapper `tool`/`arguments` envelope). Native registry
construction advertises all 48 captured operation names, descriptions and full
input schemas; it performs no network or credential requests. Each execution
initializes MCP and calls the exact static operation without `tools/list`.
The old native discovery/inspection/search/metadata-paging wrapper is retired.
The legacy non-native CLI tool remains unchanged. Operation results over
4,000 bytes are rejected rather than truncated.
`project_read` and local file uploads are blocked; inline file writes are
enabled in local mode. Other captured operations remain available subject to server authorization. Unknown tools,
missing identity, non-DMs, unavailable keys, and connector errors fail closed.
Responses larger than 4,000 bytes are rejected without returning partial data;
future work must integrate safe response-file handling for larger results.

## Remaining blockers and limitations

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
  `POST /v1/access-token` with a private caller key and the trusted execution's
  sender ID and personal-DM assertion. It does not independently authenticate
  the sender; only the trusted launcher may select it.
  The connector also requires a confidential-client secret for introspection
  and checks the exact stored scope at token release, not throughout the
  lifetime of a released token. Non-local bindings allow `read:user` or
  `read:user read:repository`; manual loopback-only bindings additionally
  allow `read:user write:repository` across the linked user's accessible
  repositories, not just one repository. Do not accept model-selected sender IDs as
  proof, bypass introspection, or assume this is production least privilege.
  The per-execution bridge obtains a token through
  this socket for each MCP HTTP request and supplies it as a bearer token.
  A changed token invalidates that MCP session before the new token is sent;
  a later execution starts a fresh session. Request cancellation propagates to
  connector introspection. The tool reads a
  supplied control-key file from an owner-only directory and owner-only
  regular file.
  The owner accepts same-UID callers as trusted **for the local prototype only**:
  a process with the socket owner's privileges can use or inspect credentials.
  This is not a production security guarantee. A token already delivered or
  buffered cannot be recalled through request cancellation.
- Local MCP server source accepts request bearer tokens and disables a static
  token in its OAuth mode. The owner reports a disposable OAuth-only endpoint
  at `http://127.0.0.1:13102/mcp` rejects missing and invalid bearers; that
  anonymous 401 was independently repeated here, but successful real-user
  authorization remains unverified. Never use a server that can
  fall back to a shared credential.
  The bridge accepts HTTPS or literal loopback HTTP only, rejects redirects,
  and blocks responses containing the current access token in raw or
  JSON-decoded form. This is not a complete defense against a malicious server
  encoding or transforming a credential or echoing a token learned during an
  earlier session. Endpoint identity, token handling,
  and complete response/log redaction remain unverified.
- The prototype uses an embedded static catalog and rejects operations outside
  it before network access. It blocks `project_read` and local uploads; local
  inline writes and other captured operations remain available. Captured metadata
  is not permission to execute, nor proof of current server inventory.
- Preserve project-list pagination and incomplete-result protection, bounded
  timeouts/cancellation, safe local uploads, log redaction, and conservative
  reconciliation guidance for all potentially mutating operations. Agent
  after-tool and tool-error hooks redact all `atomicqms_` results (and legacy aliases), but broader
  hook and session exposure still needs review; write confirmation remains an
  unresolved separate concern. The prototype does not implement these gates.
- Confirm MCP protocol version and transport with the actual connector. The
  prototype accepts JSON and bounded SSE responses for version 2025-03-26; it
  stops at the first matching SSE response and does not support resumability
  or session shutdown. It is not concurrency-safe and requires a timeout.
- Verify the Fluxer identity boundary, two-user isolation and permissions,
  credential failure cases, DM-only disclosure, and a disposable local
  AtomicQMS end-to-end flow before deployment. Only an unauthenticated local
  MCP probe was run; no live Fluxer messages were sent.

Retain the CLI and its packaging until the integrated native path preserves
required functionality and stack consumers are coordinated.
