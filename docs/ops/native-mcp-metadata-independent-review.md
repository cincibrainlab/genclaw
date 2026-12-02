# Independent review packet: issue #85

Review the exact stacked diff against `d460c9cc2fec9eda02b67a3c394c08a7fb561b84`, issue #85, prototype guidance, the linked design/plan, and `native-mcp-metadata-performance-2026-12-02.md`. Do not trust reviewer summaries as proof.

1. Verify query rejects mixed call inputs before side effects, uses dynamic name/description metadata only, preserves full definitions/order and never executes an operation.
2. Verify existing DM, endpoint, connector and credential gates and bounded discovery/paging remain in force.
3. Check malformed/empty queries, no match, later discovery pages, schema-only exclusion, Unicode and changed-result digest behavior.
4. Check claims against the failed live benchmark: performance acceptance is unmet, and no production safety or speedup claim is justified.
5. Check no dependency/cache/auth changes, credentials, raw runtime logs or unrelated edits are included.

Run `go test ./pkg/tools -count=1`, targeted race tests, `go test ./...`, `go build ./...` and `git diff --check` as practical. For David's external review use repository-visible evidence only, state actionable findings and exact verification conditions, and post exactly one AI-disclosed PR comment, not an approve/request-changes review. Do not merge, deploy, push, or change draft status. The candidate must remain blocked because measured performance regressed.
