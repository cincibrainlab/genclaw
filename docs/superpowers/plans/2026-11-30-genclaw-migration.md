# GenClaw Filesystem Migration Implementation Plan

## Owner-approved revision (supersedes conflicting steps below)

1. Trace all configuration, authentication, workspace and state consumers; implement legacy runtime selection without startup migration, honoring independent overrides.
2. Add regression-first coverage for GenClaw precedence, legacy runtime paths and notice, fresh installs, overrides, and ignoring SciClaw split roots. Remove the obsolete split-root guard and regression.
3. Keep `migrate --unify` opt-in and restricted to PicoClaw; retain existing copy, conflict, authentication and backup guarantees. Update user documentation.
4. Run focused and full verification, review the diff without changing `pkg/session`, and commit. Do not push.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Run existing PicoClaw installations in place unless the user explicitly migrates them to the split GenClaw layout with `sciclaw migrate --unify`.

**Architecture:** Startup selects GenClaw when its config exists, otherwise PicoClaw if its config exists, otherwise fresh GenClaw. Only the explicit command invokes the existing safe copy engine. Ignore SciClaw split roots. The earlier task descriptions below document the superseded implementation plan.

**Tech Stack:** Go, standard library filesystem and JSON packages, existing `pkg/paths`, `pkg/config`, and `pkg/migrate`.

**Spec:** `docs/superpowers/specs/2026-11-30-genclaw-migration-design.md`

## Global Constraints

- Default visible root `~/genclaw`; default state root `~/.genclaw`; honor independently configured roots and preserve existing override compatibility.
- Keep originals untouched; never create a legacy-directory symlink or delete the legacy directory.
- Existing destination files win except newer `auth.json` with a destination backup, and explicit old-path rewrites in a backed-up destination config.
- Required config and existing credentials copy failures are reported during manual migration; optional conflicts are also reported there.
- Retain CLI command compatibility; the primary executable rename is separate issue #79.
- Do not merge, deploy, or publish a release without separate authorization.

## Review Focus

- Two simultaneous launches must not overwrite each other's files or falsely mark a partial migration complete.
- A symlink or overlapping root must not redirect migration into legacy data or outside the intended roots.
- A crash during config or credential replacement must leave recoverable originals and not commit completion.
- A malformed config, unreadable credentials, or unwritable destination must fail with actionable output and allow retry.
- An unrelated config string or custom workspace must not be rewritten merely because it contains `.picoclaw`.

---

### Task 1: Integrate split roots and preserve the old layout

**Files:** Modify `pkg/paths/paths.go`, `pkg/paths/paths_test.go`, `pkg/config/config.go`, `pkg/config/config_test.go`; inspect `README.md` and PR #35's consumers.

**Interfaces:** Existing `paths.UserHome()`, `paths.StateHome()`, `paths.DefaultWorkspace()`, and `paths.WorkspaceStateDir(string)` remain canonical. Existing `SCICLAW_HOME` and `SCICLAW_STATE_HOME` remain supported.

- [ ] **Step 1:** Identify PR #35's current head and its base, confirm PR #34's head and remote permissions, and prepare an isolated integration branch based on PR #35's head. Preserve the approved design commit. Arrange PR #34 as the migration follow-up to PR #35 rather than duplicating its full changes; do not change PR metadata until the integration is verified.
- [ ] **Step 2:** Add tests `TestGenClawRootDefaults` and `TestGenClawRootOverrides` asserting defaults `<home>/genclaw`, `<home>/.genclaw`, and `<visible>/workspaces/default`, plus independent `SCICLAW_HOME`/`SCICLAW_STATE_HOME` overrides. Add an assertion that config defaults use the resolved default workspace.
- [ ] **Step 3:** Run `go test ./pkg/paths ./pkg/config` and confirm the new default-name assertions fail on PR #35's SciClaw defaults.
- [ ] **Step 4:** Change the canonical default roots and config default workspace to the approved names, preserving root validation and override behavior. Do not add the separately scoped CLI alias.
- [ ] **Step 5:** Run `go test ./pkg/paths ./pkg/config` and confirm success; commit the intended change.

### Task 2: Safe migration engine

**Files:** Create `pkg/migrate/unify.go` and `pkg/migrate/unify_test.go`; modify `pkg/migrate/migrate.go` only to expose the shared result or existing options as needed.

**Interfaces:** Implement `migrate.Unify(legacyRoot, userRoot, stateRoot string, dryRun bool) (*migrate.Result, error)`. Both entry points resolve roots with `paths` and call this function. Use existing `migrate.Result` warnings/errors and do not put secret values in diagnostics.

- [ ] **Step 1:** Add tests asserting `Unify` copies legacy config, auth, user workspace files, and session files to their classified destinations, preserves source bytes, respects distinct custom roots, and is safe on a second invocation. Assert existing ordinary destination files survive and are listed as skipped. Map workspaces and session state using PR #35's `paths.DefaultWorkspace` and `paths.WorkspaceStateDir`, not a guessed session location.
- [ ] **Step 2:** Add tests asserting recognized default/shared/routing workspace paths under the old root are rewritten to the visible destination; unrelated strings and external custom paths remain byte-equivalent in meaning. An existing destination config is backed up before its old paths are rewritten, with other settings preserved.
- [ ] **Step 3:** Add tests for newer legacy auth, newer destination auth, equal timestamps, restrictive permissions, and failed replacement. Assert the selected file wins, replacement creates a recoverable destination backup, source remains unchanged, and no credential content reaches output. Keep the existing destination on equal timestamps.
- [ ] **Step 4:** Add tests for unreadable or invalid config, missing destination permissions, unsafe symlinks/overlapping roots, interruption before completion, and simultaneous invocations. Assert required failures return an error without completion, no unsafe writes occur, and a retry succeeds after repair.
- [ ] **Step 5:** Run `go test ./pkg/migrate` and confirm the new tests fail because `Unify` is absent.
- [ ] **Step 6:** Implement `Unify` with the existing standard-library primitives and canonical path helpers: validate roots, copy without replacing ordinary files, rewrite only recognized config path fields, privately back up and atomically replace changed config/auth files, and serialize concurrent migration attempts. Record successful completion only after required files are usable; retain diagnostics for optional skips. A dry run does not write, back up, or mark completion.
- [ ] **Step 7:** Run `go test ./pkg/migrate` and `go test -race ./pkg/migrate`; confirm success. Commit the intended change.

### Task 3: Automatic startup and manual command

**Files:** Modify `cmd/picoclaw/main.go` and relevant command tests; modify `pkg/migrate/migrate.go` and `pkg/migrate/migrate_test.go` for command options; update `README.md` and `docs/docs.html`.

**Interfaces:** Call `migrate.Unify(legacyRoot, paths.UserHome(), paths.StateHome(), dryRun)` from both launch detection and `migrate --unify`. Existing OpenClaw migration remains separate.

- [ ] **Step 1:** Add subprocess or command-level tests: an old installation migrates before config loading on launch; a fresh installation is not migrated; a successful migration is not repeated on the next launch; a required-file failure prints a fix instruction and exits nonzero; retry after repair succeeds.
- [ ] **Step 2:** Add command tests for `sciclaw migrate --unify`, `--dry-run`, optional conflict reporting, and unchanged OpenClaw migration. Verify normal startup and the explicit migration command cannot race each other or recursively trigger migration.
- [ ] **Step 3:** Run `go test ./cmd/picoclaw ./pkg/migrate` and confirm the new entry-point tests fail.
- [ ] **Step 4:** Insert migration before config health repair or other config consumers, dispatch the explicit command through the same engine, and propagate required failures as nonzero exits. Preserve help and recovery access needed to fix failures; do not trigger writes for a dry run.
- [ ] **Step 5:** Update user documentation with the two-root layout, automatic upgrade, manual command, conflict and backup policy, failure recovery, and shared-PicoClaw limitation. Remove PR #35's contradictory no-import/manual-relocation statements and PR #34's deletion/symlink claims.
- [ ] **Step 6:** Run `go test ./cmd/picoclaw ./pkg/migrate ./pkg/paths ./pkg/config` and confirm success; commit the intended change.

### Task 4: Verify and close out the PR

**Files:** Complete migration diff and tests; PR #34 description and review packet as required by repository guidance.

**Interfaces:** Depends on Tasks 1–3 and the actual PR #35 head; the migration PR must visibly identify its split-root dependency.

- [ ] **Step 1:** Inspect the complete diff for accidental deletion, symlinks, source writes, secret output, duplicate path logic, and unrelated work. Run `git diff --check`, `go test -count=1 -p 2 ./...`, `go vet ./...`, and `go build ./...`; record results and any environment limitations.
- [ ] **Step 2:** Run the required independent review and resolve accepted findings, rerunning affected tests. Confirm PR #35's unresolved review findings and CI status separately rather than presenting them as fixed by this PR.
- [ ] **Step 3:** Verify branch ancestry, remote, expected PR #34 head, and permissions before any push or PR retarget; preserve other authors' work. Update PR #34 as the stacked migration change and document the merge order and dependency. Monitor CI and review per repository workflow; do not merge or deploy.
