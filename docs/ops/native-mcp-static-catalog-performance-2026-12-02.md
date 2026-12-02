# Native MCP static catalog performance evidence — 2026-12-02

## Outcome and authority

**Owner feature goal implemented; performance unproven. UNSAFE / nonmerge
sandbox. No merge, release or deployment approval.**

Jefferson completed exactly one parent/static pair in artifact set
`scbench-8lb1jfrq`. Both end-to-end runs failed; the attempt stopped after those
two failures. There were four upstream model requests in total. No more trials
were performed or authorized by this documentation update. There is no successful
paired completion, statistical success, or speed, token or cost improvement claim.

Rachel read the verified summary, measurements, source manifest and selected safe
request/response artifacts offline. This update made no live calls and copies no
credentials, raw repository response, personal DM content or runtime logs.

## Method and attribution

- Parent: clean base `d460c9c`
  (`d460c9cc2fec9eda02b67a3c394c08a7fb561b84`), native discovery wrapper.
- Static: uncommitted static-catalog implementation on the same base; branch
  `perf/native-mcp-static-catalog-20261202`, with all 48 native definitions.
- Model: `gpt-6-luna`, medium reasoning effort; maximum 10 tool iterations,
  180,000ms job context timeout. Full request tool counts were 34 parent and 81
  static: these counts include other registered tools, not just native tools.
- The neutral user prompt was identical. The full message arrays were not
  byte-identical (system messages differ); do not claim identical full prompts.
- Provenance was reconstructed from a historical actual DM with authenticated live
  channel checks, not fresh DM delivery. Setup included connector and read-only
  repository preflight. Setup scope observations do not independently establish
  the catalog capture's grants, least privilege or source/binary equivalence.
- An initial setup scope assertion failed before any paid request; it is separate
  from the one measured pair. It is not another completed trial.

## Observed results

Parent `parent-1`: two upstream requests, HTTP 200 then HTTP 500 after a connection
reset. Process elapsed time was 9,672.742834ms (rounded 9,673ms); RunJob wall time
was 9,147ms. The successful first request reported 9,010 prompt tokens and 17
completion tokens, 9,027 known total tokens. The second request supplied no usage.
The first action used the native wrapper to obtain operation names; no repository
result was verified. The final answer failed the expected JSON success check.

Static `static-1`: two upstream requests, HTTP 200 then HTTP 408 with an HTML
response. Proxy JSON parsing surfaced that second failure to the agent as HTTP
502. Process elapsed time was 93,886.211875ms (rounded 93,886ms); RunJob wall time
was 93,310ms. The successful first request reported 15,214 prompt tokens and 48
completion tokens, 15,262 known total tokens. The failed request supplied no usage.
The first model action directly called `atomicqms_repo_read` with `method: get`;
the returned repository JSON was verified before the subsequent answer request
failed. This is partial functional evidence, not end-to-end success.

Across the failed pair: **4 requests**, 103,558.954709ms process time (rounded
**103,559ms**), **102,457ms RunJob wall time**, and **24,289 known tokens plus
unknown failed-request usage**. These are aggregate spent resources, not latency
or cost estimates for successful work. Process time and RunJob time are distinct
measurements and must not be added together.

Serialized tool schemas per request were **56,213 bytes static versus 19,542
bytes parent**. First-request prompt usage was **15,214 versus 9,010 tokens**.
Those observations demonstrate larger advertised input for this attempt; they
are not complete-run token totals, billed cost or proof of a recurring benefit.

## Reproducibility fingerprints

The artifact root is the approved session temporary directory's
`scbench-8lb1jfrq/`. Keep raw artifacts private; only sanitized facts and hashes
are included here. SHA-256 values:

- `verified-summary.json`: `377182a960add817f3202974fb5ae2f48e0651dab5179b2db1f241ab6a25ad6c`.
- `measurements.json`: `b74b25119e71a25e3964909f23e7814f31e316f6c6d6f1f9f7b853cdf341ca5d`.
- `sources.json`: `fddaf60a2e83af7e044bc5a74f5b6ddf45b1bb1b0e9da1bec0725fc9c7da9b10`.
- Recorded parent source manifest aggregate: `239f64ce767c44394142c94aec7b15bf62860cf7f1f205080ad7e7fbe6d43fc2`.
- Recorded static source manifest aggregate: `bcafeb7fdf916c4dcfa848b47ae1e68f42c6d6cdac141c1a4bb5a5bf311f2497`.
- Parent harness executable `parent-turn`: `05aec8a5a0283dd0a6153882cd027e37daa4d30363c5ed7acab359866727b679`.
- Static harness executable `static-turn`: `818fe9c6fbfb45ecdc14e9a67df4728db8d15d449b1720247bf294524505291a`.
- Recorded harness source fingerprint: `930bfc1fae33411f7f556333539874f83bf14fa90b3ac821959b5fd661a5971c`.
- Static executor source: `8857ca3ac121435ad8cef3f30eca537e23e6e2c6d26b3e4d3a561b38c7f94117`.
- Snapshot file: `1f9800d53e1b38e72f5c855b7a7fd05b2e8d03ef1a2b6bf4435e4c60dc6bbbf3`.
- Approved compact 48-tool array: `dbdce37f3fe3a0162a54671ba30cd78386b20ebbda7cf86b084b21835669788b`.

Rachel independently hashed the named artifacts/executables and confirmed the
current executor, snapshot and registration source hashes match the benchmark
manifest. The manifest reports no during-build source changes; the verified
summary reports no post-run product changes. Fingerprints identify this attempt;
they do not establish the running MCP server's source/binary equivalence.

## Limits and next gate

Live wire `tools/list` traffic was **not instrumented**. Zero runtime discovery is
supported by passing product regression tests that reject `tools/list`, not by a
live wire observation. The artifact product test command covering static calls,
shared validated executor construction and catalog loading passed (2.425s).

Neither run produced a verified final JSON answer. Upstream failures dominate the
observed times and hide usage for two requests. No additional trials, successful
latency distribution, complete cost accounting or statistical comparison exists.
The direct static read establishes the intended first-action route for this case,
not a general performance improvement or production security approval.

The full 48-operation startup contract is implemented and regression-tested.
Performance remains unresolved; comprehensive security review, grant/scope
assurance, server identity/source equivalence and write-safety limitations remain.
Max may publish the evidence packet within his existing authority, but must retain
**UNSAFE / nonmerge** status and must not merge or deploy this sandbox. Any further
live trials need separate authorization; none are requested or launched here.
