# In-process operational alerts

The optional `gateway.watchdog` component runs inside the existing gateway,
not as another application. It polls the private local health snapshot without
taking job-manager locks or entering the job/model queue. Its direct Discord
sender uses the existing bot session, a request context, and disabled mentions.
The configured `chat_id` is the numeric ID of an existing approved private alerts
thread; this code does not create threads or verify their privacy/permissions.

Configuration is absent by default. Enabling it requires `gateway.health` and
explicit `chat_id`, `interval`, `stall_after`, `send_timeout`, and `cooldown` values.
All durations must be positive; no production timing or destination is guessed.
Email, SMTP credentials and external monitoring services are not required.

Alerts use fixed text only: health evidence unavailable/stale, running work past
the progress threshold, and recovery. No prompts, file paths, patient details,
user identities, raw errors or model results are included. A lack of progress
is a warning condition, not proof of failure; long healthy operations may need
appropriate thresholds. No jobs are retried or terminated by this component.

Only successful deliveries advance the transition state; duplicate conditions
are suppressed and failed attempts obey the configured cooldown. At most one
sender runs concurrently. A sender that ignores cancellation can remain pending,
but subsequent polls do not spawn more senders. A timed-out network request may
have reached the remote service, so exactly-once delivery is not promised.

Draining observations suppress new operational alerts. The watchdog stops with
gateway-context cancellation and does not delay gateway teardown. It does not
wait in the research-job execution queue, but still shares the process, host,
chat connection, transport resources and API rate limits. Local filesystem calls
can block, and other processes with the same account can affect the snapshot.

Whole-bot outages are NOT covered: process crashes/freezes, host/network failure,
or loss of chat connectivity can prevent detection or delivery. An independent
observer is explicitly deferred, as recorded on stack issue36. Real provider/
channel readiness, queue-wait/disk/backup/TLS alerts and measured capacity remain
separate work. This feature does not close issue36 or establish PHI readiness.

Tests use fake senders, private temporary snapshots and no live Discord traffic.
Real delivery requires the owner to supply and approve a destination and timing
policy. Do not silently use a research channel or administrator's DM as fallback.
