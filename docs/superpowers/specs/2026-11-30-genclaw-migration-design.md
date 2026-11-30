# GenClaw filesystem migration

## Purpose

Upgrade existing PicoClaw-layout installations to the GenClaw filesystem layout without losing configuration, logins, conversations, or user files. Complete PR #34 in coordination with the split filesystem layout in PR #35.

## Layout and scope

- Use `~/genclaw` for user-facing data and `~/.genclaw` for configuration, credentials, sessions, and other machine-managed state. Follow PR #35's classification of profiles, skills, templates, backups, workspaces, logs, caches, and runtime state, using GenClaw names.
- Respect configured home and state directory overrides instead of assuming default destinations. Determine the existing override names and compatibility from the code; CLI renaming is separate.
- Copy existing credentials and session history as well as configuration and user data. Leave the original `~/.picoclaw` files untouched.
- Rewrite recognized configuration paths under `~/.picoclaw` to their corresponding migrated locations, including in an existing destination config. Back up an existing destination config before changing it and preserve unrelated settings and custom paths. Workspace content points under the visible root; managed runtime state points under the state root.
- Document that migration does not support distinguishing a separate PicoClaw installation sharing `~/.picoclaw`.

## Behavior

- Detect an existing legacy installation on launch and automatically migrate it without a confirmation prompt. Fresh installations must not be mistaken for upgrades.
- Keep `sciclaw migrate --unify` available for manually initiating the same PicoClaw migration. The separate CLI naming work is tracked in issue #79.
- Preserve existing destination files and copy nonconflicting files, except for the explicitly described config-path updates and credentials selection. Report skipped conflicts when migration runs, not on every later launch.
- Exception: when both old and new `auth.json` files exist, use the one with the later modification time. Before replacing the destination, back it up; never modify the source. Modification time is a selection rule, not proof that credentials are valid.
- A usable required configuration is needed before normal startup; `~/genclaw` can be populated later and is not itself a startup requirement. If a required config file or existing credentials file cannot be copied, report the error, ask the user to fix it, and refuse normal startup. Subsequent launches should allow migration to be retried.
- Optional file conflicts, including session-history conflicts, are reported but do not block startup once required configuration is usable.

## Safety and verification

- Do not delete legacy data, silently overwrite destination data, expose secrets in output, or loosen credential permissions. Make interrupted migrations safe to retry.
- Verify automatic and manual migration, clean installs, customized roots, config path rewriting, preservation of unrelated paths, credentials and session migration, nonconflicting copies, conflict reports, newer-credentials selection and backup, and required-file failures.
- PR #35 is still open and has outstanding review findings. Reconcile the two PRs' layout and merge order without assuming that PR #35 has already merged.

## Separate work

Making `genclaw` the primary CLI and retaining `sciclaw` as a compatibility alias belongs to issue #79 and its own pull request, not this migration PR.
