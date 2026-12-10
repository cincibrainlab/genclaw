# TUI/runtime regression integration tests

Run from the repository root with Go and the vendored dependencies:

```sh
go test -p 1 ./pkg/agent ./cmd/picoclaw -run '^TestIntegration(PubMedUIKeyReachesRuntimeSubprocess|RoutingUIToggleReloadsLiveDispatcher)$' -count=1 -timeout=120s
go test ./cmd/picoclaw/tui ./pkg/service -count=1
```

These are connected integration tests, not full live terminal E2E tests:

- PR96 sends Bubble Tea key messages through Settings, saves through LocalExecutor into a temporary HOME, reloads with config.LoadConfig, and executes the real runtime registry's PubMed search/fetch tools. A temporary shell executable requires the saved dummy key rather than an inherited key. Unrelated JSON and legacy-key synchronization are checked. Settings shell commands are denied; disk reads/writes remain real.
- PR98 sends the Routing `n` key through LocalExecutor and the actual routing CLI, then observes the production reload watcher replacing the live dispatcher resolver. Policy runs true → false → true. A loopback-only fake model endpoint records successful real agent dispatch through positive response barriers, not negative timeout assertions. Sender list, label, workspace and explicit cloud runtime override survive both toggles. The parent establishes a watcher baseline first; subsequent reloads rely exclusively on CLI-created markers. A context deadline bounds missing acknowledgments.
- Existing PR100 tests exercise failed start/restart/refresh diagnostics, retained failure state and sanitization. Darwin service tests exercise real log-file ordering and the start path with only the OS command runner replaced; they do not control installed services. No additional duplicate fixture is needed.

Existing `TestEditWorkspace_PreservesMentionPolicy`, `TestEditWorkspace_BrowseRoundTrip`, and `TestApplyRoutingMappingUpdate_WorkspacePreservesMentionPolicy` cover the folder-edit path. Existing runtime-field preservation tests complement the connected cloud-mode case: local backend/model/preset fields are invalid with cloud mode, and no local model service is started here.

The tests preserve Go cache paths before changing HOME and clear inherited PICOCLAW configuration overrides. Routing also clears inherited API key/base overrides. All credentials are dummy; no Discord adapter, external API, installed service label, or user configuration is used. The fixtures are gated subprocess helpers and skip during ordinary standalone runs. These tests require a local Go toolchain and POSIX shell; no PTY dependency is added. Darwin-specific service coverage only runs on Darwin.

Mutation evidence (temporary source edits restored afterward): replacing the canonical PubMed saved key failed with `reloaded key = "MUTATION_DUMMY"`; removing watcher resolver replacement failed at stage 1 (`barrier-delivered`, expected `probe-delivered`); treating a stopped failed launch as success failed all four diagnostic subcases and omitted their historical logs. No production changes are retained.
