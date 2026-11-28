# Ticket 06 intake — decisions and evidence

Source: GitHub issue #120 (jjohnson83853/mcp-bridge), snapshot `.omp/artifacts/token-eff06/issue-120.json`
sha256 `5d0400534e7fa2ff4a1fc85129df0ac3ba8dd99dea5eb62651ea17bb1780b14a`.
Refinement: `issue-refiner` BLOCKED assessment (agent RefineIssue120), which identifies
contract-resolution points rather than missing evidence. The owner directed implementation
at the issue's stated scope ("Lets implement github issue 120"), overriding the issue
comment's won't-fix/narrow-to-long-sessions suggestion. Authoritative acceptance text is
preserved verbatim by reference to the issue; nothing below weakens it.

## Verified source facts

- `internal/service/bounded_delivery.go:20-57`: results whose serialized bytes are
  ≤ `delivery_ceiling_bytes` (default 8192) pass through unchanged and are never retained;
  only over-ceiling results are retained and previewed.
- `internal/service/tools.go:1078-1084` (`callTool`): the delivered envelope embeds a fresh
  `request_id` and the `upstream_result` object, so bridge-delivered bytes differ between
  two identical upstream results. Duplicate identity cannot be the delivered envelope bytes.
- `internal/service/direct_execution.go:70-85`: direct projection invocation delivers the
  upstream `CallToolResult` directly (no bridge request_id wrapper).
- `internal/service/bounded_delivery.go:336-352`: all four paged surfaces converge on
  `boundedCallToolResult`, which currently receives only the request and result — no
  (server, tool, arguments, catalog revision) identity.
- `internal/service/bounded_delivery.go:380-422` + `result_handle.go:19-23`: ownership is
  (session id, stamped epoch) for session-ful requests, or one shared publisher namespace
  for session-less requests.
- `internal/config/bounds.go:223-236`: defaults — delivery 8192 B, preview 1536 B,
  max retained per entry 8 MiB, per-namespace 16 MiB, 16 entries, aggregate 64 MiB,
  handle TTL 1 h, tombstone TTL 15 min.
- `internal/service/result_handle.go:116-223,377-395`: FIFO eviction, pinned creation-time
  TTLs, `result_expired` while the marker lives then `invalid_handle` after clearing.

## Coordinator scope rulings (planner may refine mechanics, not AC semantics)

1. **Eligibility.** AC1 is unqualified: byte-identical repeats of any delivered result are
   eligible. Duplicate reuse therefore requires under-ceiling results to become
   referenceable, i.e. retained. This amends ticket-01 R1/AC1's unconditional pass-through
   promise for the duplicate case only; the planner must state the amendment and the
   compatibility consequence, and the milestone authorization must cover it. A
   retained-over-ceiling-only design would narrow AC1 and is not authorized.
2. **Session scope.** Reuse is available only within the same session namespace
   (session id + stamped epoch). Session-less calls share the publisher namespace and
   expose no "same session" relation; they are not duplicate-reuse candidates. AC4's
   cross-session rejection still governs.
3. **Identity byte domain.** Duplicate identity is the exact (server id, tool name,
   canonical arguments, catalog revision) plus the produced upstream result bytes
   (the upstream `CallToolResult` before bridge correlation/wrapping such as `request_id`).
   The planner must pin one deterministic serialization for arguments and result bytes and
   an oracle that cannot pass by comparing bridge-decorated envelopes.
4. **Fresh results always win.** A repeat whose produced bytes differ from the prior entry
   delivers the new result through the normal path; it never returns the stale reference.
5. **Dead references.** A repeat whose earlier entry expired or was evicted delivers the new
   result through the normal path (retaining it when over ceiling); it must not return a
   dead handle. Retrieval of an old handle keeps ticket-01's typed `result_expired` /
   `result_evicted` / `invalid_handle` behavior.
6. **No nesting.** Over-ceiling results keep ticket-01 paging; a duplicate of an over-ceiling
   result may reference that result's existing handle only if doing so does not wrap a
   preview/page in a second indirection layer. The planner must define the precise
   non-nesting rule and its oracle.
7. **Execution never elided.** The upstream call happens before any comparison; dedupe is
   delivery-only. Mutation side effects are unchanged.

## Risk evidence for W09E

- Measurement (owner comment): 0.8% of `call_tool` chars were byte-identical re-deliveries
  over 14 days; expected benefit is small, so correctness and non-regression dominate.
- Retaining under-ceiling results consumes the 16-entry/16-MiB namespace budget and can
  FIFO-evict large retained entries; the planner must address the interaction and any
  observability needed to see reuse hits and eviction impact.
- Fresh `request_id` per delivery makes naive envelope-byte comparison always miss; the
  identity oracle must fail a naive implementation.
- Session key includes the stamped epoch; an epoch bump must not reuse another epoch's
  entries.
- Ticket-01's existing tests assert byte-identical pass-through at/below the ceiling; the
  planner must reconcile those assertions with the duplicate carve-out (non-duplicate
  results still pass through byte-identically).
