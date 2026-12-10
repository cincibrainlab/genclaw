# GenClaw startup skill paths

This follow-up depends on #35 → #86 → #89. It does not merge that stack or
migrate existing installations automatically.

Docker startup asks `sciclaw paths skills` for the same global skill directory
used by the application. Fresh installations use `~/genclaw/skills`, with config
and machine state under `~/.genclaw`. The existing `SCICLAW_HOME` override remains
supported; environment-variable and executable renaming are outside this change.

When no GenClaw config exists and the existing PicoClaw config is selected,
startup continues using its legacy skill location in place. GenClaw config wins
when both exist. Migration remains explicitly requested through `migrate --unify`.
Path lookup does not load a model, repair configuration, or create directories.

The entrypoint seeds only missing bundled Gitea skill files into that directory.
It preserves customized files, symlinks, non-directory entries, concurrent edits,
and the existing warning behavior. It runs under the container's configured user;
the selected user root must be writable and accessible to that user. It does not
change permissions or fall back to `/root` when permission checks fail.

The image's `/opt/sciclaw/skills` is a bundled read-only resource, not a user-data
root; it remains unchanged for compatibility. Image-build user/state directories
are aligned with `/root/genclaw` and `/root/.genclaw`.

Tests use temporary homes and fake executables, not live containers or user data.
Non-root container runtime acceptance is still required before deploying #109.
