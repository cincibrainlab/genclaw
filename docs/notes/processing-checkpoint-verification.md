# Processing checkpoint: publication verification

## Environment and evidence

Publication checks on 2026-12-09 UTC used the processing worktree only, base
`63310617dac419529241ec20028591641386efb8`, macOS arm64, Go
`go1.26.7 darwin/arm64`. No production credentials, model weights, provider
services or external model requests were used. HTTP/Unix peers in these tests
are scripted local synthetic fixtures. GitHub operations only publish/query
source and CI metadata; they are not application provider calls.

Every Go command below used:

```sh
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
```

Local logs/binaries are ignored evidence under `.cache/processing-publication/`;
they are intentionally not committed. All exit statuses below were observed,
not inferred from an earlier handoff. No broad race-clean claim is made.

## Exact successful commands

```sh
go test -mod=vendor -race ./pkg/processing ./pkg/workspaceaccess -count=1 -timeout=120s
go test -mod=vendor -race ./pkg/providers -run "^(TestPrivateOllama|TestPHILocalConfigNeverFallsBackToCloud|TestCreateLocalProvider_UsesNativeOllamaProvider|TestCreateLocalProvider_RejectsMLX)" -count=1 -timeout=120s
go test -mod=vendor -race ./pkg/agent -run "^(TestPrivateProcessing|TestRunLLMIteration_(RetriesUngroundedAsyncClaim|FallsBackAfterRepeatedUngroundedAsyncClaim|RejectsNarrativeCompletionForExplicitOutputTask|TruncatesToolOutputForLocalMode)|TestProcessDirect_MessageToolFallback)" -count=1 -timeout=120s
go test -mod=vendor -race ./cmd/picoclaw ./pkg/routing -run "^TestPHI" -count=1 -timeout=120s
go vet -mod=vendor ./cmd/picoclaw ./pkg/processing ./pkg/workspaceaccess ./pkg/agent ./pkg/providers ./pkg/routing
go vet -mod=vendor ./...
go build -mod=vendor -o .cache/processing-publication/picoclaw ./cmd/picoclaw
PRIVATE_PROCESSING_TEST_BINARY="$PWD/.cache/processing-publication/picoclaw" go test -mod=vendor -race ./pkg/processing -run "^TestApplicationJob" -count=1 -timeout=120s -v
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -o .cache/processing-publication/picoclaw-linux-amd64 ./cmd/picoclaw
PYTHONDONTWRITEBYTECODE=1 python3 -B -m unittest discover -s tests -p test_phi_processing_copy.py -v
PYTHONDONTWRITEBYTECODE=1 python3 -B -m unittest discover -s deploy/shell-runner -p test_gateway_profile.py -v
git diff --check
```

All passed. Processing/workspaceaccess race suites took 10.614s/1.492s;
selected providers/agent race suites 1.423s/2.454s; PHI CLI/routing race suites
1.678s/1.619s. Rebuilt actual-CLI application group passed in 2.229s.
Copy test: one passed. Profile tests: two passed, rendering Compose config only;
no containers, pulls, build, deployment or application activation occurred.

CLI SHA256:
`bd89089726c898052b57c111b2322ca8fdb1607933b7412684b3f1ee0011b57b`.
It matches the historical bounded-review binary identity but remains only a local
test artifact, not a released/deployed binary. The parent test harness ran with
race instrumentation; the actual CLI worker was a normal build, not a race build.

Formatting was checked non-mutating with `gofmt -l` over every candidate Go file
and all tracked nonvendor Go sources: no output. Python candidate source/backup
AST parsing, UTF-8/NUL checks and narrow secret-pattern checks also passed.
No formatter rewrite or unrelated cleanup was performed.

## Reproduced blocker and deliberately omitted checks

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor ./pkg/providers
```

Failed with `pkg/providers/ollama_private.go:28:36: undefined: syscall.Stat_t`.
This is a disclosed merge blocker, not a successful cross-platform checkpoint.
See the review packet for other static findings and missing regressions.

Not run locally: full `go test ./...`, full routing/all-package race suite,
integration-tag/provider tests, Docker processing topology acceptance, visual
HTML render inspection, Linux runtime acceptance, site services or PHI. The
historical routing fake-messenger race remains outside this publication; neither
that earlier report nor passing scoped race tests proves the broad suite clean.

## Exact remote CI contract

Unmodified `.github/workflows/pr.yml` defines `pr-check` on `pull_request` with
no branch/path filter or draft exclusion. Opening/synchronizing/reopening this
draft against `fix/institutional-runtime-integration` therefore selects:

| Job | Runner | Exact command | Dependency |
| --- | --- | --- | --- |
| `fmt-check` | `ubuntu-latest` | `make fmt`, then `git diff --exit-code` | none |
| `vet` | `ubuntu-latest` | `go vet ./...` | `fmt-check` |
| `test` | `ubuntu-latest` | `go test ./...` | `fmt-check` |

Each checks out with `actions/checkout@v5` and sets up Go using
`actions/setup-go@v5` and `go-version-file: go.mod` (declared Go 1.25.7).
`make fmt` runs `go fmt ./...`. Vet and test may run in parallel. Remote commands
are NOT the local offline/race command set: no explicit vendor/offline env or
race flag is configured. The normal Go vendor selection is not an explicit
network-hermetic CI guarantee. No Python copy/profile or Docker topology test is
selected by this workflow. Build only triggers on main pushes; Docker publishing
requires version-tag push/manual dispatch; release requires manual dispatch.
No release/deploy workflow is selected by this branch push/draft PR operation.

Static review found known real Claude provider integration tests guarded by the
`integration` build tag, absent from this workflow. Inspected ordinary provider
tests use local/fake transports or executables; the new processing tests use Unix
fixtures. This is not a proof of complete-suite network hermeticity. No live
integration test, workflow dispatch or secret configuration was requested.

Actual run IDs, head SHA, URLs, job conclusions and remaining pending checks are
recorded in the PR closeout after a bounded poll; this source packet does not
claim future CI success. CI green cannot resolve the review blockers or certify
PHI readiness, supported Windows compilation, OS/network enforcement or source
conformance. Server-side required-check/review policy is not inferred.
