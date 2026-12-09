# Isolated shell jobs on Linux

The opt-in Bubblewrap runner creates a separate mount, PID, IPC and network
namespace for each shell job. The launcher and job start without gateway,
provider or per-tool credentials. The job receives one writable workspace,
bounded temporary space and a read-only system toolchain. Jobs have no network
access. A missing launcher or unavailable namespace stops the job.

## Runtime contract

- Use a non-root Linux gateway and a Bubblewrap-enabled image. Keep Docker's
  capability, privilege and filesystem restrictions. The runner requires a
  host/runtime that supports unprivileged user and network namespaces.
- Set `GENCLAW_EXEC_SANDBOX=bubblewrap` and set
  `GENCLAW_EXEC_SANDBOX_ROOT` to the absolute deployment-managed parent
  directory for routed workspaces. The parent and its ancestors must be owned by
  root and unwritable by the gateway user. Give each routed workspace a distinct direct
  child and grant the gateway user write access to that child only as needed.
- Enable workspace restriction in GenClaw. Confirm the authenticated route
  selects the caller's actual workspace before enabling shared-workspace jobs.
- Keep credentials and sockets outside workspace and toolchain mounts.
  Mount the installed toolchain from a trusted image. Use no nested mounts
  inside a workspace. Keep the Docker socket outside the gateway.
- Leave shared drives out of the job namespace. Install required offline
  scientific tools and runtime assets in the image. Supply document templates
  through the authorized workspace when needed. The isolated runner does not
  inject gateway-side Pandoc defaults or pass through tool API keys.

A disposable Linux staging job should prove that the required scientific tools
work, its output lands only in its own workspace, and sibling paths, injected
credential fixtures and host network services are unavailable. The repository's
Linux fixture can exercise this using a non-writable parent with a writable
`permitted` child and a separate `denied/marker` fixture. The fixture uses Python,
Pandoc and the image's Quarto executable layout. Set
`GENCLAW_TEST_SANDBOX_WORKSPACES` to that parent to opt in to the fixture.

A disposable Debian 12 machine passed the non-root fixture with Bubblewrap
0.8.0, real Python and Pandoc, and a synthetic Quarto installation layout.
The local Docker default security profile denied user namespace creation.
The runner returned the startup error without executing the job.

This isolates shell and cron subprocesses. The gateway deployment still needs
its own non-root user, read-only root, explicit writable state mounts and
dedicated networks. Other tools and live AtomicQMS authorization retain their
separate boundaries. Keep this mode disabled in the live environment until the
deployment and isolated runtime checks pass.

## Dedicated Linux worker

Use `GENCLAW_EXEC_SANDBOX=runner` in the gateway to send shell jobs to the
separate non-root service. The gateway needs a Unix socket at the absolute
path in `GENCLAW_EXEC_RUNNER_SOCKET`. A missing socket, an invalid response
or a rejected job returns an error to the caller. Each socket connection runs
one job and is closed after its response. Cancellation closes the connection
and cancels execution on the worker.

Build the worker from the same revision as the gateway with
`go build ./cmd/genclaw-shell-runner`. The templates in
`deploy/shell-runner/` use socket activation and enforce filesystem socket
permissions. Install the worker binary and scientific toolchain on the Linux
worker host. The template identities have distinct roles.

- `genclaw-gateway` is the only application identity admitted to the socket.
  If the gateway is containerized on the worker host, give it that socket
  group by numeric GID and bind-mount only the socket directory read-only.
  Keep the socket out of all workspaces. The connection stays on the same
  kernel. A separate host would require an approved authenticated transport.
- `genclaw-runner` owns the worker process and holds no gateway secrets.
  The socket accepts only the trusted gateway and relies on it to select the
  workspace through the authenticated route. Keep this route check in force
  for shell, subagent and scheduled jobs.
- The example assumes a root-owned `/workspaces` and matching workspace paths
  in the gateway and worker. Use the `genclaw-workspaces` group for shared
  access to individual workspace directories, with setgid directories and
  group-writable outputs. Keep the top-level directory immutable to both
  service users. Configure socket and workspace groups independently.

Use the repository units as a starting point for the authorized host. Stage
and verify workspace and socket ownership before enabling any gateway.
Transport accepts only shell command, assigned workspace and working
directory. Job input, output and concurrent jobs are bounded. Keep the
approved shell log-redaction changes in the release so gateway diagnostics
do not record raw shell inputs or outputs.

Shell jobs get zero network exceptions. Bake approved tools and dependencies
into the worker's toolchain. Networked research should use a separately
authorized named tool with a defined endpoint and data policy.

## Hardened gateway profile

Apply `deploy/shell-runner/compose.gateway.yml` after the repository's
`docker-compose.yml` using Compose 2.24.4 or later. The profile pins the
container to UID/GID 65532, drops Linux capabilities, blocks privilege
escalation, keeps the default seccomp profile, and makes the root filesystem
read-only. Prepare the state directory for UID 65532. Keep the owner-only
gateway config and credentials in the approved state mount. Allow only the
declared state directory, workspace directories, bounded temporary space, and
the read-only config and runner-socket mounts.

The profile replaces the default network attachment with an internal bridge
in isolated IPv4 gateway mode, so the bridge has no host address. The target
Docker Engine must support that mode. Attach only the service endpoints approved for this gateway. Existing off-host
connections need individually approved routes through those services. An
internal bridge controls reachability outside the bridge. Peers using the same bridge can reach one another. Keep unrelated services off it.

Keep the gateway's default workspace in its private state directory. Only
explicit routes into the provisioned workspace root can run shell jobs through
the worker. Before activation, verify the release includes the trusted per-user
workspace access checks and the approved log redaction. The profile is scoped to
the repository gateway definition. The live deployment must supply its approved
network peers and mounts and pass the same checks before use. Verify the
effective UID, read-only root, capability set, security options, mount targets,
and network peer identities with field-filtered inspection. Test at least one
approved service path and one denied synthetic peer before enabling researchers.

A local container using the real gateway binary started with these restrictions.
An approved synthetic HTTP peer was reachable over the isolated bridge. A
working HTTP peer on another local network was unreachable. A probe directory
owned by the gateway UID remained read-only while state writes succeeded.
The Debian shell-runner fixture separately verified socket activation and job
cancellation. These fixtures use synthetic inputs.

Run the local Compose contract test with
`python3 -B deploy/shell-runner/test_gateway_profile.py`.

### Prepare the site inputs

- Set the reviewed image in `GENCLAW_GATEWAY_IMAGE`. Set the numeric
  `GENCLAW_RUNNER_SOCKET_GID` and `GENCLAW_WORKSPACES_GID` from the actual
  host groups. Use distinct groups and match the socket and host workspace
  ownership. The configured state directory must be writable by UID 65532.
  Keep the config file readable by that UID and mount it read-only.
- Provide the actual same-host `/workspaces` backing directory to the
  gateway and worker under the same path. Verify the root and ancestors
  remain root-owned. The gateway's default context and default-context
  shell cron jobs have no authorized runner workspace. Supply an explicit
  verified workspace route for any job that needs shell execution.
- Declare the approved Fluxer API/gateway peer, the dedicated LiteLLM peer,
  and the trusted per-user AtomicQMS connector on the site integration
  network as required by the selected deployment. Services that need
  off-host HTTPS can provide narrowly configured, TLS-verified proxy
  endpoints inside this bridge. Keep the legacy shared-admin integration
  and unrelated containers outside the gateway path. The reference
  profile ships with zero preapproved peers.
- With site values loaded, validate the repository profile plus the
  approved site override before any start:

  ```sh
  docker compose -f docker-compose.yml -f deploy/shell-runner/compose.gateway.yml \
    -f "${GENCLAW_SITE_COMPOSE}" --profile gateway config --quiet sciclaw-gateway
  ```

Compare the site's resolved network and mount settings to the reference after
all overrides. Confirm both identities can exchange fixture output through
the shared workspace and that an unapproved socket caller is denied. Use
synthetic content for the access and rollback checks.
