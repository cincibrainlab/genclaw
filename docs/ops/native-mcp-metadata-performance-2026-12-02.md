# Native MCP metadata search: failed performance experiment

**BLOCKED / UNSAFE / nonmerge sandbox.** This does not satisfy issue #85's performance acceptance criteria. Do not merge or deploy. Stacked on PR #84 (`d460c9cc2fec9eda02b67a3c394c08a7fb561b84`), paired with Stack PR #24 (`27cefe0721d30ad17bffd536fe8d142b843dcdbe`). This change does not repair the inherited write-approval limitations.

## Method

Three alternating fresh-process trials per variant, same neutral read-only prompt, private `prototype-user/prototype-repo`, `gpt-6-luna`, medium reasoning. Both versions received: discover the operation and schema efficiently using available metadata features, read the repository, return only JSON containing `full_name` and `default_branch`, use no exec/curl fallback. No operation names or search keywords were supplied in the task. Parent is exact PR #84; candidate adds only metadata query and literal-match guidance. Final answers were identical and all calls returned HTTP 200 in the final batch.

Token totals are provider-reported input plus output across every call, including repeated advertised schemas, context, discovery, mistakes, recovery, and final answer. Reasoning tokens are already part of output. Schema byte sizes are not token attribution. No dollar estimate: gateway prices are unavailable.

Independent Node monotonic process elapsed time includes process startup and historical-DM verification. It excludes initial connector/credential preparation and chat delivery. Actual historical message provenance was reconstructed; tool-time authenticated live channel and credential checks remained enabled. This is not a fresh inbound/outbound chat benchmark. Three trials are diagnostic evidence, not a population performance estimate.

## Final batch, including all successful turns

| Variant | Sample | Model calls | Total tokens | Process seconds |
| --- | ---: | ---: | ---: | ---: |
| PR #84 parent | 7 | 4 | 37,767 | 13.042 |
| PR #84 parent | 8 | 5 | 47,120 | 17.736 |
| PR #84 parent | 9 | 5 | 47,155 | 14.744 |
| Query candidate | 7 | 5 | 48,629 | 16.400 |
| Query candidate | 8 | 9 | 90,838 | 30.061 |
| Query candidate | 9 | 6 | 56,928 | 16.380 |

Median parent: 5 calls, 47,120 tokens, 14.744 seconds. Median candidate: 6 calls, 56,928 tokens, 16.400 seconds: **20.8% more tokens and 11.2% longer**. Candidate advertised schema bytes increased from 19,542 to 20,081 per call. No speedup claim is supported.

## Failure mechanism and earlier attempts

The model selected overly narrow or incorrect keywords (`get_repository`, `repository tree`) and inspected or called the tree operation rather than reading repository metadata. An explicit offset `0` also selected the existing 512-byte paging path, producing extra model turns. Literal-match guidance was clarified once; the final batch still regressed. No matching algorithm, authorization policy, or paging semantics were changed to chase the benchmark.

Earlier paired batch (before guidance clarification): parent successful trials 4/5/6 used 37,711 / 37,706 / 37,785 tokens; candidate successful trials 5/6 used 48,941 / 49,063 tokens. Candidate trial 4 failed at an upstream HTTP 504 after 27,568 reported tokens; its final failed call supplied no usage. Earlier parent-only exploratory trials included a 68,418-token recovery path, a failed DM check with 18,149 reported tokens, and a pre-model historical-DM verification failure. Their timing was inconsistent across independent/provided clocks and is not used for speed claims. Failed and exploratory runs were not silently treated as successful samples.

## Verification and disposition

Implementation red/green and OR-to-AND mutation evidence are recorded in the implementation plan. Chloe, Rachel, Nathan, Jefferson and Ponytail reviewed the scoped delta; focused, tools, broad and targeted race suites passed. Nathan's optional external-process test skipped without its connector-binary environment variable. These checks establish the metadata contract, not performance acceptance.

Stop after the failed guidance retest. Retain the candidate as a draft experimental review packet; do not mark ready or close issue #85 as fixed. Any broader retrieval/ranking or discovery redesign needs an owner decision. No credential cache, authorization bypass, hardcoded inventory or deployment was introduced.
