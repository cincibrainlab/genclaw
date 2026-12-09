# Issue 35: disabled source checkpoint publication

## Outcome and authority

This is the full required source checkpoint, **library prototypes only**, not a
completed or production-safe transfer service. `RedeemDatasetGrant` always denies
on every platform. No tool registration, activation, real provider, merge, release,
deployment, institutional approval, or issue closure is included.

- Application repository: `cincibrainlab/genclaw`.
- Owned worktree: `/Users/menzy3/projects/genclaw-35-transfers` only.
- Branch: `fix/institutional-35-transfers`.
- Draft base: `fix/institutional-runtime-integration`, verified remotely at
  `63310617dac419529241ec20028591641386efb8` before publication.
- The prepublication HEAD is that base, **not** a commit containing the tested
  additions. The PR head and `source.sha256` in this directory identify publication.
- AI authorship: inherited engineering by AI agents; publication/audit by Max
  (AI coding agent), with separate read-only AI source reviewer and evidence auditor.
  These are not independent human approval or a GitHub approving review.

The full source addition includes the boundary document, all nine
`pkg/datasettransfer` Go files, both dataset-download tool files and both imported
workspaceaccess files. No ignored cache, binary, socket, executable harness, secret,
or other worktree is published. Historical scripts are inert `.py.txt` evidence.

## Scope and trust boundary

The four bounded corrections have independent read-only acceptance: constructor
descriptor failure cleanup; canonical protected directory authority; exact SIGKILL
and retained baseline/pending accounting assertions; and the revised precreated-root
QA guard. **The older overall checkpoint is not accepted.** Publication acceptance
means reviewable disabled groundwork, not approval to merge or use with PHI.

Root and the mount namespace remain trusted and immutable during operations. The
canonical record binds a storage directory identity to journal, lock, provisioning
ID and policy. Distinct directories on one filesystem are **not a filesystem-wide
budget**. The dedicated authority UID is trusted admission code, not workers/tools.
Privileged reprovisioning, aliases and competing writers remain outside proof.

There is no actual kernel quota, protected reserve, allocation/free-space enforcement,
authenticated outside-PHI action, transfer-storage writer, cleanup/reconciliation,
worker isolation or trusted import implementation. No production service-resource
defaults are introduced. Full institutional robustness remains incomplete.

## Frozen Linux evidence, not rerun

The durable sibling directory `../issue35-linux-qa-revised-v2/` contains the exact
selected output, build/run commands, image/config/state, negative cases, source and
dependency manifests, before/after snapshots and historical script lineage. No
Docker command was executed during publication; the frozen local packet was read
only and the old stopped `issue35-protected-final` container was not touched.

Original SHA-256 identities:

| Artifact | Original hash |
| --- | --- |
| Original fixture | `e9de083e65cb79cfe54f1e4fef8af5de5deb1a69fea455faad0585f609ef7a55` |
| Revised fixture | `52690122c61d0b1f0f11dc384eaa6ca247c17f341ccb54e255a45d92724590ee` |
| Frozen source manifest | `30cb2301c21648893bc0e3a1d09e7d1ce042b3b458d7715604f647a248de09d2` |
| Selected dependency manifest | `9357a65e3ca51a427281bd6303d2d8c3f28760d0dfb467abc1ebaa4c15358ec3` |
| Recorded static binary | `f8046c0b96fa881ab4410bd3287aa9fc293edb7da071a380503291daea5f3f7f` |
| Full selected output | `a7d26b7fc84af9083620e4f3009eed2d993143fadb1df1bd5da38b0d660bac42` |
| Frozen RESULTS.md | `9b1073611832f1e83a59427d4e59f3921d47ba0dcc0d0df61e4730bd7620c6e8` |

Recorded image ID and Debian repo digest:
`sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0`.
The binary/image identities are recorded historical evidence, not reexecution or
an independently downloaded artifact. Binaries and images are intentionally absent.

The test-only correction accepts precreated `/fixture` only after `Lstat` establishes
an actual nonsymlink root UID/GID-owned directory with exact mode `0755`; production
code was unchanged. Separate world-writable and UID/GID10001-owned fixtures reject
with expected message and exit 2. Positive exit 0 has **12 top-level passes, nine
subtest passes and three helper-only parent skips**. `TestOtherUIDDenied` is executed
by the root provisioner as UID10002; `TestHTTPClaimChild` is asserted through the
single-winner parent; `TestCrashJournalChild` through exact SIGKILL, synced pending
contents, retained original claim and denied uncertain accounting. Skips are not
standalone passes. See the complete 52-line `selected-tests-full-output.txt`.

Exact command/config text preserves Linux arm64, local Go1.26.7, CGO disabled,
vendored static build; `-test.v -test.count=1 -test.timeout=90s -test.parallel=1
-test.run=^Test`; host wall bound115s; no pull/network, read-only root, only the exact
binary bound read-only; fixture tmpfs64MiB, temporary tmpfs16MiB, shm1MiB; memory
and memory+swap256MiB, CPU1, PIDs64, fd256, no core/restart. Drop ALL capabilities,
add CHOWN/DAC_OVERRIDE/SETUID/SETGID for root provisioning only, then UID/GID10001,
zero effective capabilities and no-new-privileges. This is tmpfs/process evidence,
not Linux race, disk quota/reserve, power loss, cleanup or production isolation proof.

## Provenance annotations and verification

The frozen manifest has 17 entries: 16 matched at publication audit, including all
nine datasettransfer and both workspaceaccess sources. Only the boundary document
had changed to describe subsequent Linux evidence; publication also replaces its
local-only evidence link. Its frozen hash remains preserved, not silently updated.
The tools files are outside the frozen package manifest/run and are covered by the
fresh host checks. The frozen RESULTS final document-state sentence is historical
and now stale. The 2,074 dependency entries are a selected listing including test
and generated entries, not proof that every listed source was compiled or executed.

`publication-integrity.json` in the frozen sibling directory maps original and
published hashes. `apply_patch` adds a final newline where absent; each such change
is explicit. Original hashes are verified by removing only that mapped newline.
`additional-integrity.json` covers complete V1/V2 script lineage and fresh outputs.
The historical V2 wrappers depended on V1 scripts, now included as text rather than
leaving inaccessible ignored dependencies. Do not execute these publication files.

Fresh publication checks ran on darwin/arm64 Go1.26.7 with local cache/temp paths and
`GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOENV=off GOWORK=off GOFLAGS=
GOTELEMETRY=off`. Host clock in `host.txt` is recorded as observed, not a release date.

```sh
go test -mod=vendor -count=1 -timeout=90s -v ./pkg/datasettransfer ./pkg/workspaceaccess
go test -mod=vendor -count=1 -timeout=90s -v ./pkg/tools -run '^TestDataset'
go test -mod=vendor -race -count=1 -timeout=180s -v ./pkg/datasettransfer ./pkg/workspaceaccess
go test -mod=vendor -race -count=1 -timeout=180s -v ./pkg/tools -run '^TestDataset'
go vet -mod=vendor ./pkg/datasettransfer ./pkg/tools ./pkg/workspaceaccess
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet -mod=vendor ./pkg/datasettransfer ./pkg/tools ./pkg/workspaceaccess
for arch in amd64 arm64; do
  for package in datasettransfer workspaceaccess tools; do
    GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go test -mod=vendor -c -o ".cache/publication-35/${package}-linux-${arch}.test" "./pkg/$package"
  done
done
```

All passed. Host datasettransfer: three pass/three protected skips; workspaceaccess:
two pass; tools: ten `TestDataset` passes, including >4GiB generated discard stream.
Race repeats the same runnable scope successfully, not the Linux protected fixture.
Full observed output: `host.txt`, `race.txt`, `vet-crossbuild.txt`. Go formatting and
staged source/secret audits pass. Staged whitespace inspection has one intentional
historical-evidence exception: `../issue35-linux-qa-revised-v2/binary-go-version.txt`
line3 preserves the original `go version -m` trailing tab and exact hash. Whitespace
checks excluding that single evidence file pass. No full-suite or
Linux runtime/race rerun claim, real provider, live probe or PHI access is made.

## Imported helper lineage

Both files are byte-identical to local `origin/nsuer/genclaw-live-access-checks`
at `abb38ecf48aef163f5e748f0c63c2607b4d94dfb`; PR80/94 is contextual lineage,
not a newly verified hosting-service approval. Local Git objects establish:

- Introduction: `08c47649879ae94b92c5cce7c93f30ddb249991a`.
- Imported helper revision: `f484bb07ffd9ddca3a4d053594a097a1a5861e7f`.
- `gate.go`: SHA256 `555ee1e66579f9481e68a67e052d36def7e079af98de6df8971401d0b11a9329`, blob `b230c068f1f6769a0ce422ef281cca5199162069`.
- `gate_test.go`: SHA256 `71cca92cb50341cd1f11db075ea8db227d84acd7e8fdc8f4ea66fd6f14344b11`, blob `d2d3bb3edc802b35897964cbae7b88492d6377ba`.
- Later scoped-ReadFile revision `65f805c585391e1bc6d5bbfda25329d2d463991e`
  is **not** imported; no sibling processing-worktree helper overwrite is intended.

## Review and next gate

Separate read-only AI source review inspected all 14 original untracked files in
full and found no material blockers for disabled publication. Its low evidence
portability finding is addressed by this tracked packet; it did not run tests.
The evidence auditor independently verified text hashes/counts, helper lineage,
document drift and script dependencies; it did not run Docker or read binaries.
The exact PR head still requires independent GitHub review using
`independent-review.md`; no human approval is inferred.

Merge train, if separately authorized later: integration base first, this draft
checkpoint next; sibling issue branches remain separate and unmodified. Current
next gate is independent review and CI evidence reconciliation, **not merge**.
Any merge, deployment, release or transfer/PHI activation needs separate authority
and substantive missing implementation/conformance evidence.
