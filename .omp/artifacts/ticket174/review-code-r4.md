## Code Review Summary

**Subject mode:** specification (implementation mode not applicable — no implementation supplied)
**Pass:** initial
**Candidate:** `bounded-result-schema-compat-r4`, revision r4 (spec sha256 `889a7f0e…`) — planner, standard reviewer lane (separate from authoring pass)
**Artifacts read:** spec §1–§10; ticket; owner cause comment; evidence bundle; live sources `internal/service/bounded_delivery.go`, `direct_execution.go`, `tools.go`, `result_handle.go`, `result_measure.go`, `internal/observe/log.go`, `internal/observe/envelope.go`, `internal/observe/metrics.go`, `internal/config/bounds.go`, `docs/logging-contract.md`, `cmd/mcp-bridge/logging_contract_test.go`, test helpers `bounded_delivery_test.go`, `discovery_paging_test.go`, `result_paging_integration_test.go`, `field_projection_surface_test.go`, `progressive_session_test.go`, `progressive_direct_execution_test.go`, `expose_tools_test.go`, `retrieve_result_test.go`, `README.md`, and go-sdk v1.8.0 module source.

**Stage 1 (spec compliance) — owner-decision conformance: CONFORMS.** The chosen contract matches the governing owner cause comment: bounded-path `structuredContent` upstream-verbatim-or-absent (owner Option 1), envelope to a namespaced sibling field (`_meta["mcp-bridge/paging"]`), AC2 re-expressed as a bridge-side substitution log, AC1 excluded as caller-side, AC3 retained as the bridge failure boundary. Independently verified feasible: go-sdk v1.8.0 `CallToolResult` embeds `Meta` with `json:"_meta,omitempty"` (module path `…/go-sdk@v1.8.0/mcp/protocol.go:264-266`) and `type Meta map[string]any` (`…/mcp/shared.go:504`), so `result.Meta["mcp-bridge/paging"] = envelope` is wire-encodable and `StructuredContent:nil` omits the key.

**R1–R6 → AC1–AC8 → T1–T4 trace:** complete; each AC names a distinct test function (AC1 `TestBoundedFramesStructuredContentSchemaCompatible`, AC2 `TestSubstitutionLogFields`, AC3 `TestBoundedFrameHardFailsOnlyWhenEmpty`, AC4 `TestPagesConcatenateToOriginal`+`result_paging_integration_test.go`, AC5 `TestDirectBoundaryFidelityUnchanged`, AC6 `TestBoundedPreviewDeliversUpstreamStructured`, AC7 `TestSubstitutionLogValidJSON`, AC8 `TestSubstitutionLogPassesVocabulary`). R2's four per-frame key sets were checked against `renderResultPreview:184`, `renderResultPage:203`, `renderDuplicateReference:120`, `terminalResult/terminalSizingMetadata:289-333` and are accurate. The 8192/8193 boundary in AC5 matches the `len(payload) <= DeliveryCeilingBytes` pass-through at `bounded_delivery.go:36`.

### By Severity
- CRITICAL: 0
- HIGH: 1
- MEDIUM: 2
- LOW: 3

### Issues

[CR4-01][HIGH][spec-coverage → authority/writable-boundary]
**Envelope write-path set omits a test file that reads the old envelope location; the in-scope tests depend on it.**
File: `.scratch/bounded-result-schema-compat/spec-r4.md` §10 (write paths) and §6 T1/T2 file lists; affected file `internal/service/discovery_paging_test.go:46,159-171,187-189,220,226,236`
Confidence: HIGH
Issue: T1 changes `deliverBoundedResult[WithIdentity]`/`boundedCallToolResult*` signatures and relocates the envelope, and T2 updates `result_paging_integration_test.go`. But `internal/service/discovery_paging_test.go` (a) decodes the HTTP wire result into a struct capturing only `content`/`structuredContent`/`isError` (`decodePagingToolResult`), (b) reads the envelope via `structuredResult(preview)`/`structuredResult(result)` at :46, :187, :220, (c) asserts the *exact* preview key count `len(metadata) != 4+boolCount(...)` at :189, and (d) defines `decodePagingToolResult`/`pagingTextResultGolden`, which the in-scope `result_paging_integration_test.go` also calls. Post-relocation, `structuredResult(preview)` returns the reference object (or nil), so :189/:226/:236 and the handle lookups go red, and `go test ./...` (the integration step) fails. The file is absent from §10 write paths, from T1's file list and from T2's file list, so the engineer is not authorized to repair it (P02/authority boundary), and T2's iteration regex `-run 'TestPages|TestRetrieve'` does not even run `TestPagingAllSurfaces`, masking the break until the full suite.
Fix: add `internal/service/discovery_paging_test.go` to §10 write paths and to T2's file list; have the wire decoder capture `_meta["mcp-bridge/paging"]` into `CallToolResult.Meta` and read envelope fields from `Meta` (mirroring the existing `_meta` capture at `cmd/mcp-bridge/serve_hybrid_metadata_source_test.go:181`). Confirm whether `progressive_session_test.go` needs the same capture if any shared helper there is reused.

[CR4-02][MEDIUM][design-gap → correctness of the ceiling invariant]
**Sizing/budget base must include the delivered reference object; §4 states only that the envelope moves under `Meta`.**
File: `.scratch/bounded-result-schema-compat/spec-r4.md` §4 ("Sizing rework", "Fit rule"); source `internal/service/bounded_delivery.go:297-333,338-393`
Confidence: MEDIUM
Issue: The fit rule measures `measureResult(base frame with the object + paging meta at pinned maximum widths) ≤ ceiling`, but `boundedResultPrefix`/`resultEnvelopeContentBudget`/`pageSizingMetadata` build the base as `CallToolResult{Content:[empty text], StructuredContent: metadata}` (`:340-345`, `:373-378`). §4 says these helpers "measure with the envelope under `Meta`" but never says the base also carries the *included reference object* as `StructuredContent`. If T1 relocates the envelope to `Meta` while still passing a meta-only base, the content-prefix budget is computed as `ceiling - measure(meta-only base)`, over-budgeting the text by the object's size and pushing the frame past the ceiling — contradicting the fit rule and the design claim "Frames never exceed today's ceilings". The two paths (inclusion test vs prefix budget) must share one base or they can disagree.
Fix: state the base explicitly in §4: `{Content:[empty text], StructuredContent:<included reference object|absent>, Meta:{envelope at pinned max widths}}`, and require the fit test and `boundedResultPrefix`/`resultEnvelopeContentBudget` to be driven from that same base (object present ⇒ measured with object; omitted ⇒ meta-only recompute).

[CR4-03][MEDIUM][spec-coverage / disposition accuracy]
**No AC pins the disclosed-projection omission+log path, though AD1(iii)/R6 make disclosure the decisive omission clause; §1 claims an AC1 fixture that AC1 does not contain.**
File: `.scratch/bounded-result-schema-compat/spec-r4.md` §1 (CR3-02 disposition), §5 AC1, §6 T1, §9 ("Missing coverage to watch"); sources `internal/service/direct_execution.go:113-139`, `internal/service/tools.go:1660-1690`
Confidence: HIGH (textual mismatch), MEDIUM (coverage consequence)
Issue: §1 says CR3-02 was resolved "AD1(iii) re-keyed to disclosed-projection rewrites covering applied projections plus an **AC1 applied-projection fixture**". AC1's text (§5) contains no projection fixture — it asserts only the schema-compat clause for proxied and built-in frames; the applied/rejected-projection fixture appears solely in T1's file list ("includes the applied-projection and built-in-payload fixtures of AC1"), and §9 lists "disclosed-projection fixtures (applied and rejected) omit and log per R4/AD4" under *missing* coverage. Since AD1(iii) is the discriminator distinguishing a genuine upstream value from a bridge-transformed one (`applyDirectProjection` rewrites the payload or injects `mcp_bridge_projection`), including a `projectionReasonStructuredContentNotMirrorable`/`Applied` rejection fixture in AC1 is the falsifiable evidence for the whole r4 rationale, and no AC currently owns it.
Fix: add to AC1 (or a new distinct-oracle AC) a disclosed-projection fixture — applied projection (payload rewritten) and `projectionReasonStructuredContentNotMirrorable` (object extended with `mcp_bridge_projection`) — asserting the frame omits `structuredContent` and emits exactly one R4 warn event; then correct §1's CR3-02 disposition text to match.

[CR4-04][LOW][design/consistency]
**Config-side envelope-fit helpers are placement-dependent and outside the declared write envelope.**
File: `internal/config/bounds.go:306-320,348-395`; spec §10 ("no `internal/config` ceiling changes")
Confidence: HIGH
Issue: `retainedResultEnvelopeFits` (called at `bounds.go:314-316`) plus `maximalPreviewMetadata`/`maximalPageMetadata`/`maximalTerminalMetadata` model the envelope inside `StructuredContent` (longer key `structuredContent` vs `_meta`). Post-relocation the config-time feasibility check measures a frame shape production no longer emits. Direction analysis: `_meta` is ~12 bytes shorter than `structuredContent`, and the check still reserves `retainedEnvelopeHeadroom=6` (`:221`), so the check remains a conservative upper bound — no established correctness consequence, hence LOW, not a blocker. But it is the same "pinned-width convention" the AD1 fit rule relies on, and leaving it unmentioned invites silent divergence if ceilings are later tuned or the object term is added there.
Fix: add a sentence to §4 stating these helpers are placement-independent *because* they remain an upper bound (or, if not, name the config files and narrow the exclusion). No code change required for correctness.

[CR4-05][LOW][spec-clarity; reopened F4 class]
**AC3's fixture wording is self-contradictory unless the guard seam is pinned.**
File: `.scratch/bounded-result-schema-compat/spec-r4.md` §5 AC3, §4 ("AC3 guard"), §6 T4; source `internal/service/bounded_delivery.go:36,338-365`
Confidence: MEDIUM
Issue: AC3 describes "a unit-level bounded entry whose rendered whole-result frame has empty `Content` text (empty payload bytes → zero-length prefix from `boundedResultPrefix`)". An empty payload is *under* the ceiling, so `deliverBoundedResultWithIdentity` returns the pass-through at `:36` and never renders a bounded frame. The state is only reachable if the guard sits inside `renderResultPreview`/`renderResultTerminal`/`renderDuplicateReference` and the test drives the renderer with a synthetic `resultEntry` (whose base is padded so `boundedResultPrefix` returns ""). The AC does not say where the guard lives, and T4's validate note defers the possibility of an unreachable fixture to a blocked report — which is not an acceptable AC definition (the oracle must be deterministically satisfiable offline).
Fix: pin the guard seam (renderer-level) in §4 and restate AC3's fixture concretely: a synthetic `resultEntry` with `len(payload) > DeliveryCeilingBytes` and an omitted reference object whose prefix builder returns the empty string → `errorResult(codeInternalError, …)`; and the counter-case (non-empty prefix) → success.

[CR4-06][LOW][advisory adjudication]
**The three supplied mechanical findings.**
File: `.omp/artifacts/ticket174/*` reference citations; `.scratch/bounded-result-schema-compat/spec-r4.md` §1
Confidence: HIGH
Issue/verdicts:
- `stale-citation` — **not a defect**: the go-sdk anchor is a module-cache path ("`mcp/protocol.go`, module-source lines 266-270"), explicitly labeled in §3/§9. I independently resolved it: `CallToolResult.Meta json:"_meta,omitempty"` at `…/go-sdk@v1.8.0/mcp/protocol.go:264-266`; the claim is substantively correct. Fix (optional): cite `$(go env GOMODCACHE)/github.com/modelcontextprotocol/go-sdk@v1.8.0/mcp/protocol.go:264-266` so it is reproducible.
- `shared-oracle` — **false positive as supplied**: the eight ACs bind eight distinct test names, so "no two ACs share a test" holds. Residual substance is only AC1/AC6 both asserting preview `structuredContent` deep-equals the upstream object for a fitting object (LOW: keep as is, or have AC6 assert fit/omit boundary only). AC5 already narrowed to differential behavior (correct).
- `ticket-mirror-drift` — **false positive**: the ticket *does* carry the AC ids ("Specification AC ids (spec-r4): AC1…AC8"). However §1's "verified" parenthetical claims the ticket reads "spec-r3", which contradicts the ticket's actual "spec-r4" content, so CR3-06's "ticket-mirror statements made factual" is itself not factual. Fix: correct §1's parenthetical or delete the mirror note.

### Open Questions (low-confidence — surfaced, not blocking)
[HIGH] `server` top-level envelope field firing for a `call_tool` paging event. File: `internal/observe/envelope.go:22,259-508`. Confidence: LOW. Issue: §7 places `server` as a top-level field; I confirmed it exists in the vocabulary but did not verify it is emitted unconditionally for the new event's entry shape (an event-conditional gate would drop it and AC8 would catch it). Fix: T3/AC8 must assert `server` is present in the emitted record.
[MEDIUM] Contract citation line drift. File: spec §4/§9 cite `tools.go:547,698,836`; actual calls are `tools.go:544,696,834`. Confidence: HIGH that it is drift, LOW that any consequence follows (T03 re-anchors). Fix: refresh line anchors.
[MEDIUM] AC2 pins the binding-derived required list only for the *omission* frame (missing ⇒ full list). File: spec §5 AC2; `internal/service/direct_execution.go:87-92`. Confidence: LOW. Issue: a contract that under-reports a partial required list on a *delivering* frame is not explicitly pinned. Fix: add a partial-omission assertion.

### Positive Observations
- R2's per-frame envelope key sets were verified verbatim against the four live renderers; the relocation is genuinely uniform because preview, page, duplicate-reference and terminal all route through the same shared renderers, and the publisher-namespace path (`publisherResultOwner`/`publisherResultResolver`) reuses them — no divergent path found for CR4-04's review target (3).
- The call-site ripple list is complete: the nine production callers are `direct_execution.go:87,90,92` and `tools.go:544,696,834,1131,1134,1136`; no production call site is omitted, and requiring the contract (no nil default) plus AC2's per-call-site oracle covers the wrong-contract risk in both directions (spurious event on built-ins; suppressed event on the proxied path).
- AD1's determinism is addressed correctly: the fit test uses pinned maximum widths (`resultPageMaxWidth`, `MaxUint64` metadata in `previewSizingMetadata`/`pageSizingMetadata:297-333`), so inclusion never depends on actual digit widths.
- Observability follows existing conventions: closed-label recorder (`observe.Metrics.RecordResultReuse` returns false for unknown labels, `metrics.go:329-334`), bounded `frame_kind` ∈ {preview, terminal, duplicate} label, tool names as fields not labels, `missing_properties` capped at 32, and AC8 as the vocabulary/field-union tripwire with the `37→38` event-row count consistent with the documented table (`docs/logging-contract.md:66-102`). The no-request-ID limitation on paging-path events is documented with reason and consequence.
- The owner-accepted wire-visible break is stated accurately (§8) and matches the owner comment; the only in-repo consumers of the old location are test files, and the production read paths (`direct_execution.go` upstream-code extraction, multiplexer `upstream_result`) do not read the envelope.

### Recommendation
REQUEST CHANGES