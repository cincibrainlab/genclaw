# GenClaw filesystem migration

## Owner-approved revision (supersedes conflicting text below)

- Startup never migrates or copies legacy data. Prefer an existing GenClaw config; otherwise use an existing PicoClaw config and its legacy runtime directories. Fresh installations use GenClaw roots.
- While using PicoClaw, visibly explain the risk of conflicts with PicoClaw and direct the user to `sciclaw migrate --unify`. Keep config, auth, default workspace, and workspace state in the legacy layout; independent root overrides select GenClaw destinations and visible resources without splitting legacy state.
- Ignore SciClaw split roots during startup and manual migration; do not import them or block on their presence.
- Migration is opt-in via `sciclaw migrate --unify`. Preserve PicoClaw originals and retain the existing destination conflict, credential selection, backup, and safety rules.

## Purpose

Upgrade existing PicoClaw-layout installations to the GenClaw filesystem layout without losing configuration, logins, conversations, or user files. Complete PR #34 in coordination with the split filesystem layout in PR #35.

## Layout and scope

- Use `~/genclaw` for user-facing data and `~/.genclaw` for configuration, credentials, sessions, and other machine-managed state. Follow PR #35's classification of profiles, skills, templates, backups, workspaces, logs, caches, and runtime state, using GenClaw names.
- Respect configured home and state directory overrides instead of assuming default destinations. Determine the existing override names and compatibility from the code; CLI renaming is separate.
- Copy existing credentials and session history as well as configuration and user data. Leave the original `~/.picoclaw` files untouched.
- Rewrite recognized configuration paths under `~/.picoclaw` to their corresponding migrated locations, including in an existing destination config. Back up an existing destination config before changing it and preserve unrelated settings and custom paths. Workspace content points under the visible root; managed runtime state points under the state root.
- Document that migration does not support distinguishing a separate PicoClaw installation sharing `~/.picoclaw`.

## Behavior

- Do not migrate on startup. Select an existing GenClaw config first, otherwise use an existing PicoClaw config and legacy runtime paths with an actionable conflict warning; fresh installations use GenClaw.
- Use `sciclaw migrate --unify` to initiate PicoClaw migration. The separate CLI naming work is tracked in issue #79.
- Preserve existing destination files and copy nonconflicting files, except for the explicitly described config-path updates and credentials selection. Report skipped conflicts when migration runs, not on every later launch.
- Exception: when both old and new `auth.json` files exist, use the one with the later modification time. Before replacing the destination, back it up; never modify the source. Modification time is a selection rule, not proof that credentials are valid.
- If a required config file or existing credentials file cannot be copied during manual migration, report the error and allow retry after repair.
- Optional file conflicts, including session-history conflicts, are reported but do not block startup once required configuration is usable.

## Safety and verification

- Do not delete legacy data, silently overwrite destination data, expose secrets in output, or loosen credential permissions. Make interrupted migrations safe to retry.
- Verify startup selection without migration, manual migration, clean installs, customized roots, config path rewriting, preservation of unrelated paths, credentials and session migration, nonconflicting copies, conflict reports, newer-credentials selection and backup, and required-file failures.
- PR #35 is still open and has outstanding review findings. Reconcile the two PRs' layout and merge order without assuming that PR #35 has already merged.

## Separate work

Making `genclaw` the primary CLI and retaining `sciclaw` as a compatibility alias belongs to issue #79 and its own pull request, not this migration PR.
