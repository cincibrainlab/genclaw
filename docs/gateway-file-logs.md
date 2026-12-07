# Gateway application file logs

The gateway enables the shared `pkg/logger` JSON sink at
`~/.picoclaw/gateway.log` for manual, SSH, container and service runs.
Application-owned writes rotate before exceeding 10 MB per file, keeping
`gateway.log`, `gateway.log.1` and `gateway.log.2` (30 MB total for newly
managed files). The next rotation removes the oldest generation. Records
larger than 10 MB are not written to the file; the console still receives
the original diagnostic. Files are created with mode 0600; enabling logging
also restricts the existing active file to 0600. The containing directory
remains the gateway/home-directory owner's responsibility.

This is a storage ceiling, not a time-based retention policy or PHI approval.
The ceiling follows stack PR39 / issue31's existing 10 MB × 3 convention
(10,000,000 bytes per file); content retention,
access review and Fluxer issue35 alignment still need the site owner.
Existing oversized files/backups and old backup permissions are not rewritten
at startup: inventory and approved cleanup/migration remain necessary.

Logging, level changes, enable/disable and rotation are serialized within one
process. One gateway process must own this path; this is not multi-process
rotation. File-open errors are returned to the existing gateway warning path.
Marshal/write/rotation failures emit a fixed console warning without echoing
file paths, record contents or filesystem error text, and console diagnostics
continue. No new content filtering is introduced: PR90's call-site shell
redaction and error class/status/duration fields remain unchanged.

## Separate paths and remaining acceptance

Docker's logging driver bounds container stdout/stderr, not arbitrary files.
Linux service stdout/stderr goes to journald; its limits and retention need
host-owner configuration and inventory. On macOS, launchd redirects stdout to
`gateway.log` and stderr to `gateway.err.log` using its own descriptors. Those
external writers are **not** bounded by application rotation and can keep
writing a renamed or unlinked file. Do not count this implementation as a
launchd/journal retention control or as closing issue31. No service definition
or installed service is changed here.

Verification uses disposable temporary files with repetitive synthetic
records, valid JSON checks, latest operational metadata, exact file-count and
size bounds, private permissions, oversized records, rotation/write/open
failures and concurrent lifecycle calls under Go's race detector. The shell
failure regression checks both console and JSON output for absence of
synthetic command/stderr/credential markers. Live release inventory,
disposable container evidence, recreation and alert delivery remain with
Max/site owners; this patch performs no live probes or deployment.
