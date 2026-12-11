# User-confirmed workspace downloads

Owner-selected behavior: ordinary-language requests may propose a download, but
the requesting user must confirm the exact source, filename and byte budget
before any network request starts. Files belong in the user's normal workspace.
Only download-specific limits are promised, not a filesystem-wide hard quota.

`DatasetConfirmations` provides the core proposal/confirmation and bounded file
transfer. A proposal binds a fresh pinned workspace identity, workspace inode,
public HTTPS URL, basename destination, optional checksum/length and expiry.
Confirmation requires the same freshly authorized identity and a single-use
random token. No network request occurs during proposal creation.

The trusted caller MUST obtain the identity from authenticated transport and bind
the workspace path to the resolver's authorized mapping. The access gate checks
the workspace ID, not arbitrary local paths. Never accept identity, workspace,
mode or approval flags from model-generated arguments or untrusted metadata.
Only trusted user-confirmation ingress may call `Confirm`; do not register it as
a model tool. A model proposal is not user authorization. PHI-connected behavior
remains undecided in issue112; this code does not activate that workflow.

The manager requires explicit positive byte/concurrency/expiry/inactivity/overall
limits and a nonnegative disk reserve. It streams with constant memory, checks
available space before and during writes, verifies supplied checksum/length,
uses private exclusive partial files, never replaces an existing destination,
and attempts partial cleanup on every exit. Cleanup failure returns unavailable.
Final publication may already exist when cleanup fails: inspect workspace state
before retrying rather than assuming no file was created.

Tokens are memory-only and expire. Restart invalidates pending confirmations;
there is no automatic replay or resumed transfer. A consumed token requires a
fresh proposal/confirmation after failure. URL credentials, ambient cookies,
environment proxies and private destinations are not enabled. Normal redirect
rules still apply, and errors do not echo URLs or filesystem details.

Reservations/concurrency are shared only within this manager instance. Other
processes and workspace tools can consume disk space; free-space checks are
best-effort and race with those writers. There is no host/filesystem quota,
cross-process reservation guarantee, power-loss durability, or same-UID isolation.
Partial/final files are not imported into a separate PHI boundary by this code.

Current status: core and synthetic tests only. Chat proposal presentation,
authenticated confirmation ingress, explicit configuration/UI and job/status
integration remain to be wired and independently tested before user availability.
The old `RedeemDatasetGrant` path remains disabled and no new tool is registered.
