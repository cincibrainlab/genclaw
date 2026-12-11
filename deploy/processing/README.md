# Restricted processing — DISABLED / not PHI-ready

Publication is a **WIP source checkpoint**, not acceptance of the older topology
fixtures or approval to merge. Fresh publication review found unresolved
portability, completion and policy/copy gaps; see
[`processing-checkpoint-review.md`](../../docs/notes/processing-checkpoint-review.md)
and the accompanying offline verification record. Earlier bounded review
acceptance does not override those findings.

There is no approved runnable processing profile in this application checkout.
Do not use the shell-runner gateway profile as a PHI processor: its offline
worker isolates shell jobs, not gateway tools, providers, prefetch or chat.
The existing PR93 runner is retained unchanged; it is not sender authorization.

Shared routing denies PHI targets before creating a loop, background job,
side-lane job or cloned runtime. It does not fall back to public execution.
Standalone local inference still works for non-sensitive inputs. Mode selection
is not an OS network boundary. Public room behavior is unchanged.

## Required before enabling processing

- A distinct processor process/account, workspace, sessions, cache and credentials
  from public inference; no mode/room switch reuses PHI state. Neither process
  may mount the other's state. No general chat credentials in the processor.
- Site-approved exact local-model and source-connector service identities. Use a
  separate internal point-to-point network for each peer; not a shared service
  LAN, host network, Docker socket or default internet route. No peer can bridge
  to internet; no ambient HTTP(S)/ALL proxy, external log/metric exporter or
  broadly reachable DNS. Enumerate necessary DNS/service traffic explicitly.
- A trusted narrow source API, not an arbitrary HTTP proxy. Source secrets stay
  only in that connector, not worker environment or model arguments. Retain the
  existing non-root, read-only, drop-all-capabilities offline shell runner.
- Authenticated sender identity from the trusted transport and workspace/source
  authorization rechecked on every use, including revocation and background jobs.
  Model arguments, message metadata and the runner's workspace field cannot grant
  access. Existing routing sender lists alone do not prove this integration.
- A trusted output boundary that emits only non-sensitive status to public chat;
  never raw model text, attachments, paths or opaque references without recheck.
  Until implemented, chat remains in PHI scope and admission stays blocked.
- Separate plan35 scientific transfer/import boundary. PHI prompts, model output
  and workspace contents must not become download URLs, queries or headers.

## Acceptance evidence still required

In a disposable Linux synthetic deployment, record rendered config/image hashes
and prove approved local inference/source success; unrelated-peer and direct-IP,
DNS, IPv6, proxy, shell/subprocess, search/fetch, subagent/prefetch and external
log/metric egress denial. Prove missing site references/runner fail closed,
forged/revoked/cross-workspace senders fail before file access, and public/PHI
processes cannot share workspace/session/cache or credential environment.
Use synthetic data only. Static configuration checks do not prove OS enforcement.
The disposable Linux fixture below supplies only its enumerated synthetic checks; site acceptance remains pending.

No production Compose file is provided intentionally: exact site identities, trusted transport
integration and output boundary remain missing. Adding a permissive placeholder or
an environment mode flag would conceal the missing enforcement, not implement it.

## Runnable synthetic fixture (not production admission)

Max imported the exact PR94 gate and tests, inheriting PR80 Authorize. The fixture
consumes that package without modifying it. Run from this worktree:

```sh
python3 -m unittest discover -s tests -p 'test_phi_processing_fixture.py'
```

Requires Docker Linux and an already cached `python:3.12-alpine` image. It resolves
the cached image ID, cross-builds the real Go gate client with GOPROXY/GOSUMDB off,
never pulls/builds images, and removes only its UUID-named containers/networks.
It allocates unused small fixture subnets; no existing network is changed.

The fixture starts distinct non-root, readonly public/processor containers with
separate state mounts, a networkless trusted verifier with only a synthetic source
mount, and mock model/source peers on separate internal point-to-point networks.
A separate static status service shares only the public network. No production
credentials, host network, Docker socket or published ports enter containers.

Evidence covers real Gate.Authorize/ReadFile via owner-only Unix socket; fresh
revocation, forged identity, pinned cross-workspace read denial, pre-cancelled
contexts and missing socket; HTTP200 wrong-workspace Authorize/ReadFile responses
rejected with no returned text; approved mock HTTP reads; controlled unrelated-peer,
direct-IP/TCP-listener/proxy-port/subprocess denial; distinct state visibility; absent
credential/proxy environment; public status exact match; hardened container config.
The unrelated peer actually listens on TCP 8000, 8443, 8053 and 3128. Positive
controls receive its synthetic marker first. A bounded relaxed-network control
joins the processor to that peer network, reaches all four listeners, then removes
that attachment before every negative probe. Failed controls abort acceptance.
Port 3128 is a listening TCP proxy-port surrogate, not a forwarding HTTP proxy.
Image and inspected-config SHA256 are printed by each run. Input is synthetic.

Limits: the verifier is a trusted synthetic transport, not real sender extraction.
The original gate checks include pre-cancellation; the worker slice below additionally checks active disconnect/revocation. State tests
check mount visibility, not arbitrary kernel compromise. The public status HTTP mock remains disconnected; worker job replies are now separately checked as fixed status only.
The network probes exercise sockets/subprocesses, not actual app search, fetch,
PubMed, weather, subagent, prefetch, telemetry or log implementations. TCP 8053
is a controlled listener, not a DNS service. Controlled UDP echo denial is tested with positive and relaxed-network controls; UDP DNS semantics, Docker resolver forwarding,
actual external routing and IPv6 are NOT acceptance checks or proven denials.
The earlier documentation-address probes were removed because connection failure
without a listening positive control was not enforcement evidence. No real
external destination is contacted. No site identities, model
weights or source services are used. A production profile must explicitly solve
DNS and forwarding-peer enforcement and integrate real trusted transport/output
boundaries. This fixture is reviewable evidence of a limited synthetic topology,
not universal denial or Task2 completion; application PHI admission stays denied.

## Private worker slice (activation still disabled)

`pkg/processing.Server` consumes trusted runtime Identity/task values, never model
arguments or a client-supplied identity body. It binds the workspace through the
real imported gate, reads only `input.txt`, creates a private per-job directory,
launches the fixed worker with minimal environment, polls fresh pinned authority,
rechecks before output, and sends only `complete`/`unavailable` on the connection.
Disconnect or revoked/changed binding cancels the directly supervised worker.
No gateway activation or application tools use this experimental server.

Cleanup runs before final status. A removal failure returns only `unavailable`
as both the error and wire status, without wrapping filesystem errors or exposing
paths or contents. Private job state can remain after this failure and requires
trusted operator recovery in the processor's state root; `unavailable` does not
prove deletion. Source output may already have been stored before cleanup fails;
this finalization does not roll it back or make retries idempotent. Cleanup does
not change permissions or add a new runtime isolation boundary. Admission remains
disabled and this slice is not PHI-ready.

The fixture serves one job via owner-only `/state/admission.sock` in the non-root
processor; identity/task are fixture runtime constants. The minimal worker receives
only trusted source input via stdin, no public workspace/history or credential env.
An HTTP-over-private-Unix source connector independently reauthorizes the pinned
identity/task before storing `SYNTHETIC_SENSITIVE_RESULT`; its response binding is
checked. Success asserts exact fixed status and source-only result. Active cancel
and revoke wait for a started worker, then require bounded termination, no source
result and removal of private job state. Controlled UDP echo tests use the same
reachable-then-disconnected negative control as TCP. No public admission is enabled.

Mandatory gaps: identity is fixture-authenticated runtime data, not a production
transport adapter; the private socket shares the processor UID, not separate
trusted admission service credentials. Worker exec inherits container mounts and
network; no claim of per-process OS isolation from its supervisor. Direct process
cancellation is proven with `exec sleep`, not arbitrary descendant process trees.
The output connector is synthetic, not an institutional source protocol, and does
not prove race-free revocation atomicity at a real service. Its private directory
and socket are fixture-managed; production trust/ownership and task replay controls
are not complete. Docker DNS forwarding, actual DNS packets and IPv6 remain
unverified (not counted as passed). Forwarding peers remain trusted: any allowed
compromised peer can relay data; this fixture does not enforce a non-forwarding
peer appliance. Real app-tool paths and production history isolation remain gated.

## Synthetic private application job (not admission)

`Server.ServeTask` is a trusted typed processor entrypoint, not a gateway adapter.
It accepts the existing `workspaceaccess.Identity`, including an already pinned
workspace, and refreshes the real gate before claim, during execution and before
commit. Identity is never decoded from model arguments or message metadata.
PHI-target resolver, pool and default gateway admission remain denied. There is
no global PHI master lock: explicit cloud targets retain cloud admission even
when the configured default is PHI. Unspecified job targets inherit that default.

`TaskSource` is a connector contract, **not an implemented institutional source
protocol**. The trusted source must independently authorize the sender and atomically
bind its claim and commit to the entire task: ID, workspace, immutable input
revision, operation, destination and validity interval. A claim returns only that
revision's input and a source-owned claim token. Concurrent or unresolved claims
must not execute again. Commit must recheck authority and atomically store once;
an identical retry is idempotent and a changed result/binding is denied. A fresh
authorized claim may report an already committed task without returning its result.
Real source conformance, transactional revocation and recovery are unverified.

The current operation is only `summarize`. Five minutes maximum task lifetime,
16 KiB input/result, four tool iterations and a 30-second model request timeout
are conservative experimental engineering bounds, not site policy or workload
acceptance thresholds. No arbitrary operation, path or destination is model chosen.

The processor launches the same application binary's internal
`private-processing-worker` path with private cwd, HOME, temporary directory,
cache and workspace, without inherited proxy, connector or chat credentials.
It constructs the real `AgentLoop.RunJob`, existing native Ollama provider and
existing `read_file`/`word_count` tools. No cloud selection/fallback is possible.
The exact model peer is an owner-private Unix socket, checked for current UID,
permissions and pinned inode before dialing; redirects and ambient proxies are
disabled. This Unix peer fixture is not a production Ollama deployment adapter.
The configured worker executable and private state root are trusted operator
inputs; the state root must be owner-only and owned by the current processor UID.

The loop gets a fresh private bus/session/state/context, no public/shared/global
skills or bootstrap fallback, no chat callbacks and no summarization background
goroutine. Its private bus final event, not merely its return string, is validated
and sent on bounded private stdout to the source-only commit boundary. Media and
embeds are rejected. Child process logs are suppressed and stderr discarded;
the parent does not mutate the public global logger. Only `complete` or
`unavailable` is written to the public connection, after cleanup.

Private completion requires structured loop evidence of a successful admitted
`input.txt` read and a nonempty model final reply without an iteration-limit or
turn error. Empty-reply placeholders, iteration-limit text and direct replies
without the successful input read cannot become permanent source results.
The final reply must have explicit native `done:true`, `stop` finish reason and native `content`
provenance; missing/truncated reasons and reasoning/thinking-only replies fail
before commit. Generic public completion behavior is unchanged. Successful
private provider bodies are capped at 128 KiB before decoding (enough for the
worst-case escaped 16 KiB result plus framing); public provider limits are not
changed. This is an experimental engineering cap, not workload approval.
Unix ownership checks and the synthetic flock fixture are platform-specific;
unsupported platforms, including Windows, deny private provider/state creation.
Cross-compilation does not establish Windows or Linux runtime acceptance.
The private tool-result budget preserves all admitted 16 KiB, including trailing
input beyond the general local-mode truncation limit. Private request/result
envelopes separately allow worst-case JSON escaping and framing while decoded
input/result remain capped at 16 KiB; the legacy worker output bound is unchanged.

Offline verification uses the real gate over Unix HTTP, a scripted native Ollama
Unix peer, actual application subprocess/loop/tools and a **synthetic source**
whose persisted claim/commit fixture uses file locking and atomic rename. Tests
cover source restart/retry/concurrent claim, mismatched tasks/identities, expiry,
revocation/disconnect/cancellation, private history/context, malformed model
responses and commit-before-cleanup-failure retry without another source write.
Additional regressions check a decisive input suffix beyond 4000 bytes, incomplete
completion denial, exact 16 KiB and escape-heavy input/result roundtrips. The same
tests can exercise an offline-built actual CLI worker with
`PRIVATE_PROCESSING_TEST_BINARY=/absolute/path/to/picoclaw`.
The source fixture is not power-loss durability or institutional conformance
evidence. Unresolved claims stay denied until source-owned recovery; no automatic
retry lease is invented. Successful replay means source commit exists, not that
previous cleanup failures have been repaired; retained state needs trusted cleanup.

Run only the bounded local suite (no external network or model weights):

```sh
GOPROXY=off GOSUMDB=off go test -mod=vendor ./pkg/processing ./pkg/workspaceaccess -count=1 -timeout=40s
GOPROXY=off GOSUMDB=off go test -mod=vendor ./pkg/providers -run '^TestPrivateOllama' -count=1
GOPROXY=off GOSUMDB=off go test -mod=vendor ./pkg/agent -run '^TestPrivateProcessing' -count=1
```

Limits remain: no production transport/source activation, no PHI admission, no
general OS/network isolation from the supervisor, no arbitrary descendant-tree
supervision, and no new shell implementation. PR93 remains unchanged; shell,
subagent, external tools and prefetch are absent from this narrow tool profile,
not proven safe by this slice. Site topology/DNS/IPv6 enforcement and complete
Task30/34 acceptance remain pending. A worker subprocess with private application
state is not a sandbox against compromise of that process or its same-UID peers.
