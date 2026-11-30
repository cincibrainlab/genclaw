# GenClaw native MCP prototype

This branch contains an **opt-in local prototype**, not a production-ready
GenClaw integration. With native mode disabled, the existing `atomicqms_mcp`
tool still uses the CLI and its existing credential behavior. With native mode
enabled, it replaces the CLI tool and never falls back to it, even when
configuration or credentials are missing. Do not deploy this as a per-user or
DM-only production solution; do not use a shared administrator credential.

The prototype accepts an endpoint and an HTTP client from its caller, performs
MCP initialization and paginated tool discovery. All native operation calls,
including reads, are blocked until the server's behavior can be verified. An
per-job bridge can request a credential from the experimental connector and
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

The connector must already be running from stack #13 at `66ef7c5` or later with
dynamic admission enabled, an independently generated control key, configured
introspection and an explicitly linked test user. The control-key file must
contain the same key, be owner-only and regular, and live in an owner-only
directory; the socket and its directory must also be owner-only. Do not put the
key in configuration, model prompts, command arguments or logs. An existing
config file is required for environment overrides to be parsed by `LoadConfig`.
Equivalent optional environment variables are
`PICOCLAW_TOOLS_NATIVE_MCP_ENABLED`, `PICOCLAW_TOOLS_NATIVE_MCP_ENDPOINT`,
`PICOCLAW_TOOLS_NATIVE_MCP_CONNECTOR_SOCKET`, and
`PICOCLAW_TOOLS_NATIVE_MCP_CONTROL_KEY_FILE`; none contains a secret value.
Use only the disposable, OAuth-only, no-static-token MCP endpoint. The tool
probes for a 401 without credentials before admission, which is necessary but
does not prove the server cannot fall back to a static credential.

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
After that gate, an authenticated personal bot DM can invoke the tool; omit
`tool` to discover names. Supplying any operation is blocked; discovery does
not authorize execution. Unknown tools,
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
  `POST /v1/access-token` with an opaque per-job bearer capability and no
  identity field. The connector's dynamic job control API in stack commit
  `66ef7c5` issues capabilities for an attested user and personal-DM job and
  tombstones cancelled job IDs even when cancellation precedes admission.
  The connector also requires a confidential-client secret for introspection
  and checks the exact stored scope at token release, not throughout the
  lifetime of a released token. Its current allowlist supports `read:user`
  and `read:user read:repository`. Do not mint capabilities in the model, accept
  raw sender IDs as proof, bypass introspection, or assume this is production
  least privilege. The per-job bridge obtains a token through
  this socket for each MCP HTTP request and supplies it as a bearer token. An
  launcher admits a random job ID using per-job sender/DM
  evidence, a private control key, and a bounded expiry, then cancel it on
  return or cancellation. Cancellation supplies the original expiry and any
  failure is reported as unconfirmed. The prototype tool reads a
  supplied control-key file from an owner-only directory and owner-only
  regular file.
  The owner accepts same-UID callers as trusted **for the local prototype only**:
  a process with the socket owner's privileges can use or inspect capabilities.
  This is not a production security guarantee. Unconfirmed cancellation may
  leave a binding until expiry; connector restart clears in-memory state.
- Local MCP server source accepts request bearer tokens and disables a static
  token in its OAuth mode. The owner reports a disposable OAuth-only endpoint
  at `http://127.0.0.1:13102/mcp` rejects missing and invalid bearers; that
  anonymous 401 was independently repeated here, but successful real-user
  authorization remains unverified. Never use a server that can
  fall back to a shared credential.
  The bridge accepts HTTPS or literal loopback HTTP only, rejects redirects,
  and blocks responses containing the current access token in raw or
  JSON-decoded form. This is not a complete defense against a malicious server
  encoding or transforming a credential. Endpoint identity, token handling,
  and complete response/log redaction remain unverified.
- The prototype discovers operations but blocks all operation calls, including
  reads. An operation name or server-supplied annotation cannot establish
  that the configured server runs reviewed code. Full #62 coverage remains
  incomplete. The separate legacy CLI path does not enforce this native gate.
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
  AtomicQMS end-to-end flow before deployment. Only an unauthenticated local
  MCP probe was run; no live Fluxer messages were sent.

Retain the CLI and its packaging until the integrated native path preserves
required functionality and stack consumers are coordinated.
