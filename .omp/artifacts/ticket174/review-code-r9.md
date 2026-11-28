## Code Review Summary

**Subject mode:** specification · **Pass:** initial
**Candidate:** `bounded-result-schema-compat-r9` (rev r9), author planner
**Inputs reviewed:** `.scratch/bounded-result-schema-compat/spec-r9.md`, the tracer ticket, `.omp/artifacts/ticket174/owner-cause-comment.md`, `.omp/artifacts/ticket174/evidence.md`, plus live source anchors: `internal/service/{bounded_delivery,direct_execution,field_projection,result_handle,result_measure,tools}.go`, `internal/config/bounds.go`, `internal/observe/{log,envelope,metrics,log_test,metrics_test}.go`, `cmd/mcp-bridge/logging_contract_test.go`, `docs/logging-contract.md`, `README.md`.
**Files Reviewed:** 18
**Total Issues:** 4 (+2 open questions)

### By Severity
- CRITICAL: 0
- HIGH: 1
- MEDIUM: 1
- LOW: 2

### Stage 1 — spec compliance (verified)
Owner contract matches the intake: upstream-shaped `structuredContent` (verbatim-or-absent), envelope under `_meta["mcp-bridge/paging"]` (AD2), AC2 as bridge log, AC1 excluded in the non-goals, AC3 as the bridge guard. Verified live: `direct_execution.go:87-92`, `tools.go:544/696/834/1131-1136` are exactly the cited call sites; `deliverBoundedResult` has no production caller (tests only); the four frame kinds all build `StructuredContent: metadata` today (`:198/:226/:292`, `renderDuplicateReference` ~`:132`) → RED holds; `errorResult` = `{code,message,retryable,execution_state}` (`tools.go:1331`); `_meta`/`server`/`tool`/`safeServer`/`EnvelopeFieldNames`/count-37 pins all exist; `frame_kind`/`missing_properties`/`omission_reason` are absent from the union today; `exposition` harness and `resultReuseOutcomes` closed-enum pattern exist; CR8-01 arithmetic checks out (`"_meta":{"mcp-bridge/paging":` = 30 B vs `"structuredContent":` = 20 B, +10 vs headroom 6 → 4 B residual; defaults have wide margin). R1–R6 → AC1–AC8 → T1–T4 map is complete and each AC names a distinct oracle (AC4/AC8 declare two oracles under one criterion, explicitly).

### Issues

**[HIGH][coverage] Measurement-site census omits `duplicateResultPrefix`**
File: `internal/service/bounded_delivery.go:142-174` (spec §3 CR5-03 census; §4 sites 1–5; §9 item 2)
ID: CR9-01 · Confidence: HIGH
Issue: `duplicateResultPrefix` builds its own `measureResult(&mcp.CallToolResult{Content:[empty], StructuredContent: metadata})` base — a distinct sizing site from `boundedResultPrefix` (`:339-366`). The spec's census asserts "`boundedResultPrefix` … and the inclusion fit test are the only sites that carry the object term", and §9(2) says "verify each of the five §4 sites". `renderDuplicateReference` is a whole-result renderer whose site-1 inclusion decision (object in/out) and text budget must agree; if the implementer follows the census literally, the duplicate path measures envelope-only while the frame includes the reference object → the text budget is over-sized by the object's size and the duplicate frame can exceed `previewCeilingBytes`. This is the exact "two inclusion paths must never disagree" failure the spec elsewhere treats as a tripwire, and it is internally inconsistent with §4 site 2's generic "(whole-result renderers pass the full base)".
Fix: add `duplicateResultPrefix` as an explicit sixth site (object term PRESENT when the duplicate frame includes the reference object, ABSENT on the omission recompute, envelope under `Meta`), or state it is unified with `boundedResultPrefix`'s base; add the duplicate boundary case to T1's validate set.

**[MEDIUM][coverage] Non-object upstream `structuredContent` is always dropped, unstated and unfixtured**
File: `internal/service/bounded_delivery.go:198` (R1/AD1(ii), R6, AC2)
ID: CR9-02 · Confidence: MEDIUM
Issue: AD1(ii) omits any non-JSON-object upstream value. R6 promises preservation "where the upstream object is available unmodified and fits", and the Objective says the reference object is delivered verbatim; a JSON-array/scalar `structuredContent` that satisfies its advertised schema and fits the frame budget is nevertheless omitted, so valid SEP-2106 structured output is lost for proxied non-object tools. The consequence is not stated in R6 or the non-goals, and AC2's `omission_reason` enumeration names only the absent-object and verbatim-missing-required fixtures, so the AD1(ii) path has no oracle pinning `upstream` for a non-object value.
Fix: either state the non-object omission explicitly in R6/non-goals with its fidelity cost, or extend R1(a)/R6 to deliver any schema-satisfying value verbatim; add an AC2 fixture for the non-object `upstream` reason.

**[LOW][contradiction] §1 ticket-mirror note disagrees with the ticket**
File: `.scratch/.../issues/01-bounded-structured-content-schema-compat.md` (spec §1 "Ticket mirror note")
ID: CR9-03 · Confidence: HIGH
Issue: §1 says "the ticket's spec-r8 reference block is present … the coordinator refreshes the ticket's spec-r8 … references to spec-r9"; the ticket actually reads `spec-r9` and carries AC1–AC8 (`Specification AC ids (spec-r9)`). The status narrative is stale relative to its own artifact.
Fix: update §1 to state the ticket already mirrors r9, or drop the refresh instruction.

**[LOW][maintainability] Retained reference-object memory bound is asserted, not established**
File: `internal/service/result_handle.go:145-156` (spec §4 CR6-02, §8)
ID: CR9-04 · Confidence: MEDIUM
Issue: §4/§8 state "worst case ≈ up to 2× payload bytes per entry" and rely on the aggregate caps. The caps are computed from `len(payload)` only (`payloadBytes := uint64(len(payload))`), so the decoded Go map/slice structural overhead of a deeply nested object is unaccounted and can exceed the serialized size by more than 2×. The "bounded" claim is an estimate, not a proven bound.
Fix: either quantify the accepted overhead honestly (structural overhead not covered by the byte caps) or state the per-entry worst case in terms of the decoded heap size.

### Open Questions (advisory — surfaced, not blocking)
- **[MEDIUM][coverage] Wrong-contract residual** — `bounded_delivery.go` delivery functions take the contract as a required parameter, but a *wrong* non-empty contract at a built-in call site compiles and is caught only by AC2's per-call-site oracle. The spec acknowledges this (AD5/CR8-02); noting it as an accepted residual, not a defect. File: `internal/service/tools.go:544,696,834,1131-1136`.
- **[LOW][observability] "tool names are fields, never labels"** — §7's Loki bullet is contradicted in spirit by the existing Prometheus family `bridge_projection_total` labels `{server, tool, outcome}` (`metrics.go:200-205`); the new counter correctly uses only `frame_kind`. Reword to "Loki labels" for precision.

### Advisory mechanical findings (disposition)
- `stale-citation`: **false positive for this candidate.** The spec cites go-sdk only in labeled module-cache form (`$(go env GOMODCACHE)/…/mcp/protocol.go, module-source lines 264-266`); grep found no bare `v1.8.0/mcp/protocol.go:266` in the spec. §9's "RESOLVED" claim holds.
- `shared-oracle`: **false positive.** AC1/2/3/5/6/7/8 name distinct test functions; AC4 and AC8 each declare two oracles under one criterion. AC1/AC6 overlap is deliberate and justified (different fixtures). "No two ACs share a test" is accurate.
- `ticket-mirror-drift`: **false positive now** — the ticket carries AC1–AC8; see CR9-03 for the residual §1/r9 wording drift.
- Minor anchor drift (non-material): `retainedEnvelopeHeadroom` is at `bounds.go:225` (spec §3 says :221); `duplicateResultPrefix` spans `:142-174` (spec §3 cites :145-149).

### Positive Observations
- Anchor hygiene is excellent: every production call site, renderer, sizing helper and store field I spot-checked resolved at the cited line (or within one line).
- CR8-01's arithmetic correction is verifiably right, and the "no `internal/config` write path" decision is the smaller correct fix for a retuned-config-only residual.
- The collision carve-out (both sub-cases) and the `Mutated`-flag keying are grounded in verified code bytes (`direct_execution.go:114-139`, `projectionDecisionIsZero`), and the AX for collision frames is real.
- The test-consumer census, observe write-path closure (union literal + count pins) and R3/CR6-05 scoping are complete and consistent with the live tree.

### Recommendation
REQUEST CHANGES

Hmm — hold on. Let me reconsider against the approval criteria before finalizing: CR9-01 is a coverage/contradiction gap that can yield over-ceiling duplicate frames the spec forbids; that is an evidence-backed blocking-class finding, so REQUEST CHANGES is the correct technical recommendation. The other three are advisory and repair-friendly.

REQUEST CHANGES