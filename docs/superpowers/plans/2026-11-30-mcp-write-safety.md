# MCP Write Safety Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans. Steps use checkbox syntax for tracking.

**Goal:** Prevent the native AtomicQMS MCP prototype from executing writes until the approved confirmation and target-consistency requirements can actually be enforced.

**Architecture:** This is a safety-first stage of [GenClaw #62](https://github.com/cincibrainlab/genclaw/issues/62), not a complete write-confirmation implementation. The owner chose to keep discovery available but block all native operation calls, including reads, until the server's behavior can be verified. A reviewed operation name alone does not authenticate the server. The future confirmation system must live outside model control and cannot enable any write whose target-state guarantee is unverified.

**Tech Stack:** Go, existing MCP prototype and tests.

**Spec:** The approved requirements in [GenClaw #62](https://github.com/cincibrainlab/genclaw/issues/62), and the owner's later clarifications in this conversation. Leave [#68](https://github.com/cincibrainlab/genclaw/issues/68) unchanged.

## Global Constraints

- Each write requires a separate approval from the original authenticated sender, valid for five minutes.
- Show action and target; show exact proposed content for comments and file/text edits. If an accurate preview is unavailable, block and direct the user to make the change manually in AtomicQMS.
- A changed target requires a new preview and approval; do not automatically retry a write after an uncertain outcome.
- An untrusted or unknown read-only classification must not bypass confirmation. MCP hints alone are not trusted authorization.
- Preserve existing native personal-DM and credential checks; never fall back to the CLI in native mode.
- Shared-channel visibility was accepted by the owner, but the current prototype cannot authenticate shared-channel requests and must continue to reject them.
- Do not change the separate dirty PR worktree, issue #68, the AtomicQMS server, or production configuration.
- This stage does not deliver working write confirmations and must not be described as production-ready.

## Review Focus

- Unknown, newly advertised, and misleadingly named operations must never reach `tools/call`.
- A direct invocation of the native tool cannot bypass policy.
- Discovery retains existing identity, authentication and timeout checks.
- Errors must not expose proposed arguments, credentials, or incomplete results.
- The legacy CLI tool remains separate; this stage must not imply that it enforces the new guarantee.

## Task 1: Block all native operation calls

**Files:**
- Modify: `pkg/tools/native_mcp_tool.go`
- Test: `pkg/tools/native_mcp_tool_test.go`
- Reference: AtomicQMS MCP server source at `8f9db8cb37c7aae98255670889fd2063c967eef3`.

**Interfaces:**
- Consumes: the existing `Execute(context.Context, map[string]interface{}) *ToolResult` entry point.
- Produces: a fail-closed guard in `Execute` before any operation can be dispatched.

- [ ] Test direct `Execute` calls with the existing fake MCP server: advertised and unknown operations do not reach `tools/call`, and discovery without an operation still succeeds.
- [ ] Run `go test ./pkg/tools -run 'Native.*(Read|Write|Discover|Policy)'` and verify the new enforcement assertions fail on the baseline.
- [ ] Block operation calls before dispatch. Return an error that explains why and directs the user to AtomicQMS; do not include arguments in the error.
- [ ] Re-run the focused tests and `go test ./pkg/tools`; verify they pass.

## Task 2: Verify integration and describe the boundary

**Files:**
- Modify: `docs/ops/genclaw-native-mcp-prototype.md`
- Test: `pkg/agent` and `pkg/channels` existing tests.

**Interfaces:**
- Consumes: Task 1's native execution guard and existing personal-DM admission.
- Produces: an accurate prototype description and verification evidence.

- [ ] Update the prototype documentation: discovery is not permission to execute; all native operation calls are blocked; confirmation and conditional write support remain incomplete. Explain that the existing CLI path is not covered by this policy.
- [ ] Run `go test ./pkg/tools ./pkg/agent ./pkg/channels` and `go test -race ./pkg/tools ./pkg/agent ./pkg/channels`; record actual results.
- [ ] Review the final diff for a bypass through either native registration in `pkg/agent/loop.go`, exposure of arguments or credentials, and regressions to personal-DM admission. Preserve all existing safeguards.

## Required follow-on before enabling any write

This stage deliberately does not close the confirmation requirement. A separately reviewed plan must specify the trusted inbound approval event, exact immutable action and preview, original-sender binding, five-minute expiry, atomic single-use claim, current permission recheck, and uncertain-outcome handling. It must prove backend-enforced conditional mutation for each enabled operation; a read-then-write comparison is insufficient. AtomicQMS issue/comment writes examined at server commit `8f9db8cb37c7aae98255670889fd2063c967eef3` do not expose a version precondition. File SHA enforcement by the deployed backend is unverified. Unsupported operations stay blocked, including when a preview or verified precondition is unavailable.

Before claiming an integration-wide guarantee, separately address the legacy CLI path, production deployment, adapter identity and shared-channel behavior, multi-process state, and connector write authorization. Preserve the owner's decision that users can see shared-channel responses; do not assume this prototype already supports them.
