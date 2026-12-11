# PR106 six-group remediation: frozen independent-review packet

## Independent-review follow-up: P1/P2 repaired and re-reviewed

Reviewer requested changes because native terminal `done` was not decoded and
the early local-flow admission section still claimed a global lock. Before edits,
`go test -mod=vendor ./pkg/processing -run '^TestApplicationJobCompletionProvenance$' -count=1 -timeout=90s`
failed for each omitted/false/null `done` after successful input read: all three
could commit. Exact copy discovery failed two tests for the stale global claim
and missing target-scoped section language.

Native parser now records `done:true` in response diagnostics. Private completion
requires that terminal provenance in addition to `stop`/`content`; omitted, false
and null are denied with zero writes after successful read. Parser characterization
retains generic content/finish behavior for all four terminal variants, and the
generic agent fallback regression remains green. No generic terminal guard added.

The early admission section now describes effective targets, default inheritance
and explicit cloud targets. Its dedicated copy regression forbids the stale
global claim and requires target/inheritance/cloud and heartbeat/cron caveats.
Preexisting heartbeat/cron paths are not repaired by this bounded follow-up;
there is no universal denial claim or acceptance of those execution paths.

All Green gates listed below reran successfully with the same offline environment
and exact Python filenames (no Docker invocation). Current output is
`.cache/pr106-remediation/review-followup-gates.log`, ending `GATES_COMPLETE`:
processing/workspaceaccess race 12.493s/1.482s; focused provider/agent/tools race
1.962s/1.790s/1.652s; PHI CLI/routing race 1.831s/1.323s; rebuilt actual-CLI
application race 3.588s; all vet, Linux/Windows CLI builds and Windows provider/
processing test compilation pass. Copy: three tests; cleanup: two tests pass.
Current CLI SHA256:
`66a0e1a536bdc04602e975a8c755c28dae3d630f6ed7481f7c8daf74bd60b8b6`.
Both backup hashes remain unchanged. Independent re-review accepted this bounded
remediation with no remaining material findings. Earlier hashes/timings below
are historical first-pass evidence. Fresh coordinator verification also passed
processing/workspaceaccess race suites, PHI routing/CLI guards, and the exact
copy and mocked-cleanup Python suites; no Docker fixture was executed.

Worktree `/Users/menzy3/projects/genclaw-34-processing`, branch
`fix/institutional-34-processing`, uncommitted changes over
`de20571a36bf63d6c0d9ead384ce14b0dcaa554e`. Publication is owner-authorized;
merge and PHI activation are not. The original findings remain historical;
bounded remediation acceptance does not establish full issue34 acceptance.

## Red evidence before implementation

All Go commands used `GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local` and `-mod=vendor`.

- `go test -mod=vendor ./pkg/processing -run 'TestApplicationJob(CompletionProvenance|NormalizedInputRead)$' -count=1 -timeout=90s`:
  three failures, truncated/thinking/reasoning results committed; normalized read
  failed. Added missing-reason denial when Max approved strict private `stop`.
- `go test -mod=vendor ./pkg/tools -run '^TestBinarySampleUTF8Boundary$' -count=1`:
  valid UTF-8 crossing the sample boundary rejected.
- `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -mod=vendor -c ./pkg/providers -o /tmp/pr106-providers-red.exe`
  and matching processing command: undefined `syscall.Stat_t`.
- `go test -mod=vendor ./pkg/providers -run '^TestPrivateOllamaResponseBound$' -count=1`:
  missing private response-limit field (compile-red API regression).
- Exact Python copy discovery: four failures for model-only/privacy claims and
  absent explicit-cloud mapping caveat.
- Exact cleanup discovery: two errors, missing extracted cleanup function
  (API-red; existing finally statically stopped at first checked removal).
- After owner policy clarification, `go test -mod=vendor ./cmd/picoclaw -run '^TestPHIGatewayDefaultJobResolverDeniedOffline$' -count=1`:
  explicit cloud target incorrectly blocked by global PHI default.

## Scope and owner decisions

1. Unix ownership code is platform-selected; non-Unix implementations fail closed.
   Unix flock application fixture is tagged; Windows stub tests compile.
2. Private final text requires explicit `stop` and native `content` provenance.
   Generic fallback behavior has its own passing characterization test.
3. Max relayed owner direction: no global PHI master lock. Effective target mode
   governs admission; unspecified jobs inherit defaults. Removed only the extra
   global veto in the default-job resolver. PHI-target guards remain denied.
   No config schema/UI redesign or activation.
4. Successful contained reads normalize relative paths before evidence comparison;
   tool containment checks remain unchanged.
5. Private Ollama success bodies are bounded at 128 KiB before decoding; generic
   provider success bodies remain unchanged. This engineering cap accommodates
   worst-case escaped 16 KiB results, not institutional workload approval. UTF-8
   sampling extends only to the end of the crossing rune (at most three bytes).
6. Corrected HTML/copy tests and fixture cleanup: attempt every known resource,
   aggregate removal failures, retain original failure in exception context.

## Green gates

Final command output is local `.cache/pr106-remediation/final-gates.log` and ends
`GATES_COMPLETE`. All commands succeeded:

```sh
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
go test -mod=vendor -race ./pkg/processing ./pkg/workspaceaccess -count=1 -timeout=120s
go test -mod=vendor -race ./pkg/providers ./pkg/agent ./pkg/tools -run 'Test(Private|Ollama|BinarySampleUTF8Boundary)' -count=1 -timeout=120s
go test -mod=vendor -race ./cmd/picoclaw ./pkg/routing -run '^TestPHI' -count=1 -timeout=120s
go build -mod=vendor -o .cache/pr106-remediation/picoclaw ./cmd/picoclaw
PRIVATE_PROCESSING_TEST_BINARY="$PWD/.cache/pr106-remediation/picoclaw" go test -mod=vendor -race ./pkg/processing -run '^TestApplicationJob' -count=1 -timeout=120s
go vet -mod=vendor ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -o .cache/pr106-remediation/picoclaw-linux ./cmd/picoclaw
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -o .cache/pr106-remediation/picoclaw-windows ./cmd/picoclaw
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -mod=vendor -c ./pkg/providers -o .cache/pr106-remediation/providers-windows.test.exe
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -mod=vendor -c ./pkg/processing -o .cache/pr106-remediation/processing-windows.test.exe
PYTHONDONTWRITEBYTECODE=1 python3 -B -m unittest discover -s tests -p test_phi_processing_copy.py -v
PYTHONDONTWRITEBYTECODE=1 python3 -B -m unittest discover -s tests -p test_processing_fixture_cleanup.py -v
git diff --check
```

Additional passing checks: complete provider/agent/tools package tests before
strict finish update; exact gateway-profile Python tests (config rendering only);
post-update generic fallback race test; changed Go files `gofmt -l` empty.
Actual CLI SHA256:
`76b52f74e6e56c98d1c72a3ae8df4f9f3b703657481c29deb6866df7d3b6910e`.
No full `go test ./...`, Windows execution, Linux execution, live providers or
visual browser render acceptance is claimed.

## Constraint incident and preservation

An erroneous broad Python discovery `-p 'test_*processing*.py'` selected the
preexisting Docker topology test, contrary to the no-Docker instruction. It
started synthetic local fixture `phi-fixture-bf2fc96ec9` and timed out in its
first client job. The fixture finally attempted cleanup. Max was notified
immediately; no further topology execution occurred. Authorized read-only
`docker ps -a --filter name=phi-fixture-bf2fc96ec9` and matching network listing
returned no resources. This failed unauthorized run is not acceptance evidence.
No live provider, production deployment, activation, merge or dependency upgrade.

Both preexisting backups remain unmodified and excluded:

- `access.go.orig`: `3bfb6d81f9f4c74a0a89a774120f63ea7f34e99667d452b7a4da850820ba7bbc`
- `run.py.orig`: `ee6281c4f7c2711772bc62620266080d72ca68d9ded7bfe8357ec6eb44fc01dc`

## Independent-review gate

Review the complete working diff plus all new files, not only tracked diff stats.
Verify all six groups, target-scoped PHI policy, private-only limits/provenance,
contained read normalization, UTF-8 invalid controls, cleanup error context and
Windows compilation. Retest exact commands without Docker/live providers.
Max owns independent clearance and any subsequent publishing gate. No commit,
push, merge, release, deployment or activation is authorized by this packet.
