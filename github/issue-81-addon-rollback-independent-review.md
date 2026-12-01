# Independent review packet: addon rollback failure test repair

Task: T-2026-12-01-001, Issue #81 follow-up
Base: `be2609ae29f4c03e83eeb9bd087742fdf32ac5c4`
Branch: `codex/addon-rollback-test-repair`

## Review request

Review the local change that makes `pkg/addons` upgrade rollback-failure coverage deterministic. Confirm that the test uses a narrow registry seam, exercises a real Git checkout and rollback, proves the injected `Store.Set` failure occurred after the upgraded checkout, proves the complete registry file is unchanged, and reports a rollback failure without weakening production behavior.

## Changed surface

- `pkg/addons/lifecycle.go`: private `registryStore` seam used only by `Upgrade`; normal construction still uses the public concrete `Store`.
- `pkg/addons/lifecycle_test.go`: delegating failing wrapper, deterministic save-failure rollback test, explicit save-and-rollback dual-failure test, and byte-for-byte registry preservation assertion.

## Acceptance evidence

- Focused rollback tests: passed with `-count=10`.
- Full addon race run: previously passed in this worktree; a later rerun was blocked by the managed macOS sandbox denying Unix-socket binds (`operation not permitted`), an environmental failure unrelated to this change.
- Full ordinary/vet/build verification: passed from the implementation worktree with approved socket permissions: `go test -p 2 ./... -timeout 180s` exit 0, `go vet ./...` exit 0, `go build ./...` exit 0, and `git diff --check` exit 0 (macOS Go 1.27.4).
- No sleeps, skips, dependency changes, global flags, chmod assumptions, or publication actions.

## Review boundaries

This is local-only. Do not push, open a PR, merge, release, or deploy. Preserve the root worktree's pre-existing `plans/` files and the separate Issue #81 branch/worktree. Independent reviewers should inspect the final commit and verify focused tests before any publication decision.
