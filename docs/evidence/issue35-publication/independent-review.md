# Independent review request: disabled issue35 checkpoint

Act as an independent senior engineer reviewing application repository
`cincibrainlab/genclaw`, branch `fix/institutional-35-transfers`, against
`fix/institutional-runtime-integration` at
`63310617dac419529241ec20028591641386efb8`. Obtain the exact PR head from GitHub;
inspect the complete base/head diff, not this AI-authored summary as proof.

Submit findings as a GitHub review. Request changes for material blockers; comment
when evidence is incomplete. Do not merge, push fixes, deploy or activate anything.
Read-only AI prepublication review is not independent human approval. A clean
review of this disabled checkpoint must not assert overall production acceptance.

Verify:

1. All required source is present: boundary document, nine datasettransfer Go files,
   both dataset-download tool files and imported workspaceaccess helper/tests.
   Check helper lineage/hashes against the pinned source Git objects in README.
2. Redemption denies on every platform and no registry/config path enables it.
   Verify no provider, outside-PHI endpoint, worker/import, quotas or protected
   reserve implementation is implied by these library APIs.
3. Constructor failure cleanup transfers descriptor ownership only on success;
   canonical records bind one directory identity/journal/lock/provisioning/policy;
   root and mount namespace assumptions are explicit, not filesystem budgeting.
4. Crash regression requires exact SIGKILL, synced pending bytes, retained healthy
   baseline and denied uncertain accounting. Test-only precreated-root acceptance
   requires nonsymlink root UID/GID-owned0755 and rejects unsafe alternatives.
5. Frozen Linux evidence has12 top-level+9subtest passes and3helper-only skips,
   exact source/binary/image identities, full command/resource bounds, output and
   negative cases. Reconcile newline mappings and document-only freeze drift.
   Do not rerun Docker or mutate the old evidence container without new authority.
6. Fresh offline vendored host/race/vet and Linux amd64/arm64 cross-build claims
   match durable output; protected macOS skips and absent Linux race remain clear.
   No real provider, production probes, PHI or full-suite claim is hidden.
7. Audit every staged source/evidence file for secrets, unrelated changes, abandoned
   attempts, executables and artifacts. Historical scripts are inert evidence only.
8. Inspect CI and mergeability for the exact published head. Distinguish branch
   defects from baseline/external failures and uncompleted checks. No workflow
   changes, Homebrew/release action or rollback deployment is part of this draft.

Return verdict, findings by severity with file/line references, exact head reviewed,
commands rerun, unverified claims, and minimal remediation before any future merge.
Prompt/image-routing checks in the generic repository review template are N/A:
this checkpoint does not change prompt assembly, media routing, packaging or release.
