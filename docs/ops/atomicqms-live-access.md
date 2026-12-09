# AtomicQMS live access on the Fluxer gateway

Set `GENCLAW_ATOMICQMS_ACCESS_SOCKET` to the absolute path of the local
workspace verifier socket on a dedicated Fluxer gateway. The socket and its
parent directory must be owner-only. Leave the variable unset for a gateway
without this protection. A configured gateway blocks unverified Discord
turns, including DMs that lack a workspace binding.

The local verifier accepts `POST /v1/authorize` over the socket. The JSON
request carries `sender_id`, `guild_id`, `channel_id`, and, on repeat
checks, `workspace_id`. The gateway gets the first three IDs from Discord
events. The verifier checks the current channel binding and the sender's
current AtomicQMS read access, then returns HTTP 200 with the stable
AtomicQMS repository ID as `workspace_id`. A timeout, denial, or changed
binding stops the operation or send. The gateway makes these requests when
needed and runs no access polling loop.

Protected turns use the current message only by default. A revocation stops
pending output, including the remaining parts of a reply. Messages delivered
before the revocation stay in Fluxer.

This slice is response-only: local tools (including file-based word counting),
shared prompts, stored artifacts, archive recall, background hooks and native
Claude execution bridges are disabled. The only protected slash command is
`/resync`. Typing is disabled. Protected turns do not load or save conversation history. Inbound
media is checked before download and transcription; outbound local-file
attachments remain blocked pending an explicit filesystem binding.

The local acceptance fixture can enable `GENCLAW_WORKSPACE_FILE_READS=1`
to expose one text-read tool. The model supplies only a repository-relative
path. GenClaw sends it with the authenticated sender, guild, channel, and
pinned repository ID to `POST /v1/read-file` on the same verifier socket.
A successful JSON response contains the same `workspace_id` and a `text`
field limited to 16 KiB. GenClaw checks access both before the read and
before the result reaches the provider. It keeps local filesystem tools and
conversation history disabled.

Enable the read option only with the Stack workspace-text verifier and a
compatible AtomicQMS build. The verifier binds the read to the channel's
repository ID and requests the file with the sender's credential. GenClaw
needs only the verifier socket. The credential socket and key belong to the
broker and verifier. Keep this text reader disabled on deployed gateways
until their trust boundary and inference path are verified.

Ordinary queued jobs carry the original gateway identity into scoped progress
and final replies. This identity is deliberately omitted from persisted JSON;
recovered jobs cannot act until they have a new trusted scope. Standalone
unscoped progress or message requests are denied.
Protected routing skips local attachment staging and treats legacy `status`,
`cancel`, and `force` text as ordinary queued messages subject to the agent's
live check; authorized ingress audio transcription remains available.

The protected Discord HTTP transport checks again after DiscordGo's bucket
waits and on every retry. Only scoped message sends/edits and startup metadata
reads are enabled, and redirects are refused. This is a point-in-time check:
an HTTP request already sent cannot be recalled.

`/resync` uses the verified guild interaction sender and returns only
workspace counts in an ephemeral reply. It reports changes since that person's
last successful refresh in this process. Each delivery attempt rechecks the
view. A changed view withholds the stale result. Registration and invocation
require Fluxer's bot slash-command support.

The Stack #12 shared-channel broker supplies the verified account and OAuth
credential to the verifier. A missing or unusable link fails closed. Ordinary
channel turns produce no reply in that case, and a supported `/resync` command
uses its generic ephemeral failure message. Account linking belongs in the
private sign-in flow. Route snapshots expire and use the verifier's on-demand
refresh path.
