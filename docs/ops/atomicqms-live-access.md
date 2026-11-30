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
`workspace_id`. A timeout, denial, or changed binding stops the operation
or send. The gateway makes these requests when needed and runs no access
polling loop.

Protected turns use the current message only. Workspace files, conversation
history, and tools require a verified local workspace binding before they can
be used. A revocation stops pending output, including the remaining parts of
a reply. Messages delivered before the revocation stay in Fluxer.

The Stack verifier needs a trusted lookup for each sender's verified
AtomicQMS account and OAuth credential. The socket grants no repository
write access and sends no token to GenClaw. Provisioning that identity and
credential bridge remains separate from this local integration.
