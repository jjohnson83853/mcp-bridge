## Code Review — subject: specification; pass: initial

Candidate `bounded-result-schema-compat-r7`, revision r7, spec sha256 `5c531ee…d1a4`. Reviewed: spec-r7, ticket, owner-cause, evidence bundle, and live source anchors (bounded_delivery.go, direct_execution.go, field_projection.go, tools.go, observe/envelope.go, observe/log_test.go, observe/metrics.go, config/bounds.go, go-sdk v1.8.0).

CRITICAL 0 / HIGH 1 / MEDIUM 1 / LOW 6.

**F1 [HIGH][write-envelope-gap][conf HIGH]** `internal/observe/log_test.go` is a forced-but-unlisted write path. `TestEnvelopeFieldNamesMatchesIndependentR8Union` (log_test.go:69-104) hardcodes the entire `EnvelopeFieldNames()` union (envelope.go:751 over `envelopeFieldNames`); AD6/T3 add `frame_kind`/`missing_properties`/`omission_reason`, so that union changes and the test fails. §10/T3 list only `observe/log.go`, `observe/envelope.go`, `docs/logging-contract.md`, `cmd/.../logging_contract_test.go`. T3 cannot keep the suite green inside the declared envelope. Fix: add `internal/observe/log_test.go` to §10 and T3, noting the union-list update.

**F2 [MEDIUM][write-envelope-gap][conf HIGH]** AC8 is an observe-package oracle and AC7 needs a metrics-harness assertion, but §10 names no observe/metrics test file and grants no new-file. T3 prose ("tests in `internal/observe` and `internal/service`") contradicts §10's exhaustive write list. Fix: name the concrete test files in §10/T3.

**F3 [LOW][contradiction][conf HIGH]** §1 Objective says the proxied reference object "satisf[ies] the advertised `outputSchema`", contradicting R4/AD1, which explicitly handle a verbatim object lacking required properties. Fix: reword to "delivered verbatim; R4 asserts against the advertised required set and logs when it fails".

**F4 [LOW][contradiction][conf HIGH]** R1 "Every bounded frame" delivers reference-object-or-absent; R5's guard returns `errorResult` whose StructuredContent is `{code,message,retryable,execution_state}` — violating R1 read literally. Fix: scope R1 to paging frames; state the R5 error result is not a bounded frame.

**F5 [LOW][stale-status][conf HIGH]** §1's ticket-mirror note claims the ticket reads "spec-r6 … verified at ticket :32-33", but ticket :32-33 already reads spec-r7. Fix: update. This also makes advisory `ticket-mirror-drift` a FALSE POSITIVE (ticket carries AC1-AC8).

**F6 [LOW][oracle-overlap][conf MED]** `shared-oracle` is a false positive as stated (eight ACs, eight distinct test names), but AC7/AC8 mostly re-assert AC2's captured entries. Fix: narrow AC7 to JSON-schema round-trip only.

**F7 [LOW][citation][conf HIGH]** `stale-citation` resolved for only one anchor; §3 still cites bare `v1.8.0/mcp/protocol.go:266-270` and `mcp/client/session.py:1154`. Anchor verified real (`CallToolResult` protocol.go:266; `type Meta map[string]any` shared.go:504). Fix: propagate the labeled module-cache form.

**F8 [LOW][observability][conf HIGH]** §7 pins no counter name/type/units (observability-contract requires them); recorder left "discover via `RecordResultReuse`". Fix: name it (e.g. `bridge_structured_content_substitutions_total`) as a `frame_kind`-labeled counter.

**F9 [LOW][task-split][conf MED]** AC4 (T2) names `TestPagesConcatenateToOriginal`, which lives in T1's `bounded_delivery_test.go`. Fix: align AC4/T2 ownership.

Open question (low conf): whether a metadata patch can alter a tool's advertised output schema (the contract source) — not checked.

**Positive observations.** AD1 determinism confirmed: the inclusion fit test uses pinned maximum widths (`math.MaxUint64`, `resultPageMaxWidth` in `previewSizingMetadata`/`pageSizingMetadata`/`boundedResultPrefix`), so inclusion depends only on the reference object's serialized size, never on envelope digit widths. AD7 flag keying is necessary and correct: `applyDirectProjection` (direct_execution.go:114-141) leaves the persisted decision byte-identical between collision-without-apply (pristine) and extension-mutated; both collision sub-cases skip every mutation branch. Not-mirrorable handling verified: disclosed rejections replace nil / extend a map (mutate→omit) or are non-objects (AD1 ii→omit); collisions deliver pristine verbatim. AD5 per-call-site contract sound (built-ins advertise no outputSchema: tools.go:120-180,662). `_meta` feasible (`Meta` is `map[string]any`, shared.go:504, embedded `_meta,omitempty`, not rewritten server-side on tool results). Owner contract honored; README/docs do not pin the old envelope location.

### Recommendation
REQUEST CHANGES