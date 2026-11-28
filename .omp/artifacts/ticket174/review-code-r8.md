I have enough evidence. Verified from the module cache: `mcp.CallToolResult.Meta` is `json:"_meta,omitempty"` (`protocol.go:266-269`), so the relocation is wire-feasible. Below is the review.

## Code Review Summary

**Mode:** Specification · **Pass:** Initial · **Candidate:** `bounded-result-schema-compat-r8` (spec-r8.md, sha256 `ec5b123b…`)
**Files Reviewed:** 4 artifacts (spec, ticket, owner comment, evidence) + live sources: `internal/service/bounded_delivery.go`, `result_measure.go`, `result_handle.go`, `direct_execution.go`, `field_projection.go`, `tools.go`, `tool_metadata.go`, `internal/config/bounds.go`, `internal/observe/{log,envelope,metrics}.go`, `observe/log_test.go`, `observe/metrics_test.go`, `cmd/mcp-bridge/logging_contract_test.go`, go-sdk `protocol.go`.
**Total Issues:** 4

### By Severity
- CRITICAL: 0 · HIGH: 0 · MEDIUM: 0 · LOW: 4

### Issue
**[LOW][contradiction] CR8-01 — CR4-04 conservatism claim is arithmetically false once AD2 is honored**
File: `.scratch/bounded-result-schema-compat/spec-r8.md:55` (§4 "Config-side envelope-fit helpers") · `internal/config/bounds.go:221` (`retainedEnvelopeHeadroom=6`)
Confidence: HIGH (arithmetic) / MEDIUM (materiality)
Issue: The spec states "the `_meta` key form is ~12 bytes shorter than `structuredContent` … never under-reserves". That compares only key names (17→5). AD2/R2 mandate a *namespaced* sub-object, so the relocation actually adds `"_meta":{"mcp-bridge/paging":{…}}` vs `"structuredContent":{…}` = **+10 bytes**, not −12. With only 6 bytes of reserved headroom the config-time helper `retainedResultEnvelopeFits` is ~3–4 bytes *non*-conservative; a `retained_results` config tuned into that window passes load validation but at runtime yields an envelope-only base ≥ ceiling (`renderResultPage`→`resultPageLayout` returns 0 → `retrieve_result` rejects; preview → empty prefix → R5 guard fires). It also self-contradicts the same paragraph's own "must be revisited" caveat.
Fix: recompute the delta with the wrapper included; either add the wrapper overhead (`len("\"mcp-bridge/paging\":{}")`) to the reserved headroom (requires adding `internal/config/bounds.go` to §10's write set) or delete the "conservative upper bound / never under-reserves" wording and state the bounded residual + runtime symptom.

### Open Questions (low-confidence findings — surfaced, not blocking)
**[LOW][maintainability] CR8-02 — free-form contract parameter can be silently wrong**
File: `spec-r8.md:55` (AD5) · `internal/service/direct_execution.go:87-92`, `tools.go:544,696,834,1131-1136`
Confidence: MEDIUM. The contract `{server, tool, requiredProperties}` is a plain value; a wrong value compiles (AD5 concedes this) and only the enumerated sites are oracle-checked. Fix: derive it at the delivery boundary from the invoked tool's descriptor, or use typed constructors (`noSchema()`/`schemaFor(binding)`), so "empty" vs "derived" is explicit.
**[LOW][observability] CR8-03 — `missing_properties` name length unbounded**
File: `spec-r8.md:55` (AD6) · `internal/observe/envelope.go:259-508`
Confidence: MEDIUM. Count is capped at 32 but each upstream-controlled property name has no length/charset bound, unlike `discovered_tools` (count + `validDiscoveredToolName`). Fix: add a per-name length cap + validation in the new whitelist case.
**[LOW][coverage] CR8-04 — no oracle exercises the publisher-namespace path**
File: `spec-r8.md:55` (§4 W09E) vs §5 AC1/AC4
Confidence: MEDIUM. §9(5)/§4 claim uniform relocation incl. "publisher namespace", but AC1/AC4 fixtures use session owners only. Fix: add a publisher-owner preview/retrieval fixture, or state the path is covered transitively through the shared renderers.

### Positive Observations
- **Owner contract conformance is exact:** upstream-shaped-or-absent `structuredContent`, envelope at `_meta["mcp-bridge/paging"]`, AC2 = bridge log, ticket AC1 excluded, AC3 = bridge guard — all verified against `owner-cause-comment.md`.
- **Wire feasibility confirmed independently:** `mcp.CallToolResult.Meta` is `json:"_meta,omitempty"` (go-sdk `protocol.go:266-269`); `StructuredContent` is `omitempty` — the omission contract is serializable.
- **Oracle set is complete and distinct:** R1–R6 → AC1–AC8, each with a distinguishing test; boundaries 8191/8192/8193 walked; collision carve-out covers *both* sub-cases via the persisted `Mutated` flag (`field_projection.go:18-24`, `direct_execution.go:120-139`), correctly resolving the reason-vs-value ambiguity.
- **Write-set enumeration is grep-exact:** commit ripple (`result_handle.go:121`), `projectionDecisionIsZero` (:109-111), observe union literal (`log_test.go:69-104`), whitespace-dropping whitelist (`envelope.go` default:false), and the `metrics_test.go:12-21` exposition harness all check out; both observe test files are `package observe` so AC8's unexported-symbol oracles are feasible.
- **The three advisory mechanical findings are false positives for r8:** module-external anchors are labeled non-repo; the ticket now carries AC1–AC8 (:32-33); no two ACs share a test (AC4/AC8 each name two tests of one criterion; AC1/AC6 share assertions but not tests). No in-repo *production* consumer reads the old envelope location; README and the `retrieve_result` description remain accurate.

### Recommendation
APPROVE

CR8-01 is the only substantive item; it is a wording/headroom correction and does not block implementation, so it should ride the same revision pass as a cheap fix. Per W09, downstream admission and receipts remain a separate gate.