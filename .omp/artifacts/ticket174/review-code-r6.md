# Code Review Summary

**Subject mode:** Specification (implementation absent by design)
**Pass:** Initial (with independent closure verification of the r5 findings CR5-01..CR5-05, since r6 is a repair revision)
**Candidate:** `bounded-result-schema-compat-r6` @ r6 — reviewed input `.scratch/bounded-result-schema-compat/spec-r6.md` (sha256 `d6d0e8e8…8373a`), ticket, owner-cause, evidence bundle, and the cited live interfaces (read-only).

**Files Reviewed:** 14 (spec + 3 intake artifacts + 10 source anchors: `bounded_delivery.go`, `direct_execution.go`, `tools.go`, `result_handle.go`, `result_measure.go`, `field_projection.go`, `observe/log.go`, `observe/envelope.go`, `observe/metrics.go`, `config/bounds.go`, `tool_metadata.go`, plus test/contract anchors).

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 1
- LOW: 5

### Stage 1 — spec compliance (R1–R6 → AC1–AC8 → T1–T4)
Trace is complete: R1→AC1/AC6, R2→AC4, R3→AC5, R4→AC2/AC7/AC8, R5→AC3, R6→AC1(c)/AC6; every AC binds a task (T1: AC1/AC5/AC6, T2: AC4, T3: AC2/AC7/AC8, T4: AC3) and a distinct test name. The chosen contract matches the owner determination (upstream-shaped `structuredContent`, envelope under `_meta["mcp-bridge/paging"]`, AC2 bridge-side log, AC1 excluded, AC3 bridge guard). R2's four per-frame key sets match the live renderers verbatim (`bounded_delivery.go:120-149,184-226,282-292`).

### Issues

[CR6-01][design-gap / spec-contradiction] collision carve-out is not implementable for its non-applied sub-case; AC1(c) does not cover it.
File: `internal/service/direct_execution.go:114-139`; `internal/service/field_projection.go:20-25`; spec §3 AD1(iii)/R6, §5 AC1(c), §10
ID: CR6-01 (extends/reopens CR5-01)
Confidence: MEDIUM
Issue: Collision is detected as `_, collision := structured[directProjectionMember]` (`:114`). The rewrite is skipped when `collision && decision.Applied` (`:120-121`) and the extension when `!collision` (`:125`). For a collision where the transform was **not** applied (e.g. the upstream object carries `mcp_bridge_projection` but is not mirrorable or the items disagree), the decision is returned **unchanged** — `Applied=false` and `Reason` is the ordinary rejection reason (`structured_content_not_mirrorable`, or empty with `Entry != ""`). The collision flag is never recorded, so the persisted `projectionDecision` (fields at `field_projection.go:20-25`: `Applied/Entry/Mode/Fields/Reason`) is byte-for-byte indistinguishable from a **non-collision** disclosed decision whose frame *was* mutated by the extension. R6/AD1(iii) requires collision frames delivered "verbatim (subject to (iv) fit)" and no spurious R4 event, but the delivery layer has no predicate to tell the two states apart. AC1(c) fixtures only the applied sub-case (its wording pins "converted to `projectionReasonDisclosureKeyCollision`", which requires `decision.Applied`), so the ambiguity is neither exercised nor caught. Consequence: over-omission of a schema-satisfying pristine object plus a spurious `structured_content_substituted` warn (R4 fires on omission), exactly the failure CR5-01 sought to eliminate. Note `field_projection.go` — where a `Collision` field would live — is **not** in the §10 write envelope.
Fix: state the delivery-time mutation predicate explicitly. Either (a) capture the pristine `upstream.StructuredContent` in `direct_execution.go` **before** `applyDirectProjection` (that file is in the write set) and decide inclusion by comparing the delivered value to it, or (b) have `applyDirectProjection` return the collision flag and persist it on the entry, extending §10 to `field_projection.go`/`result_handle.go`. Add an AC1(c) fixture for collision-without-apply.

[CR6-02][resource-accounting] persisting the reference object adds uncounted retained memory; §4 claims the store accounting is untouched.
File: `internal/service/result_handle.go:33-55,121`; spec §4 ("Data contract"), §4 Compatibility/security, §10 exclusions
ID: CR6-02
Confidence: HIGH
Issue: The design persists both the reference object (a `map[string]any`) and the contract on `resultEntry`. Byte caps are computed from `len(payload)` (`payloadBytes`/`aggregateBytes`); the new map is a second in-memory copy of data already present inside `entry.payload`. The spec's claim "the store's accounting … is untouched; the contract is inert metadata" is literally true as code but omits that retained memory is no longer reflected by the accounting it describes (up to ~2× payload per entry; 16 entries/namespace).
Fix: either derive the object from `entry.payload` on demand (no second copy), or state the memory consequence and count it.

[CR6-03][observability-semantics] the R4 event cannot distinguish why `structuredContent` is absent or why a delivered object lacked required keys.
File: `internal/service/bounded_delivery.go:184-292`; `internal/observe/envelope.go:259-508`; spec R4 §2, AC1(a)/(b), §7
ID: CR6-03
Confidence: MEDIUM
Issue: For every omission case (fit failure, projection mutation, upstream object absent), `missing_properties` degenerates to the full required list, and the only other field is `frame_kind`. An operator cannot separate "budget too small" from "object mutated by projection" from "upstream genuinely omitted a required property" — and the event name `structured_content_substituted` fires where nothing was substituted (pure omission, or a verbatim upstream object that happens to fail the client schema).
Fix: add one bounded enum field (e.g. `omission_reason ∈ {budget, projection, upstream_absent}`), or explicitly document the ambiguity as an accepted limitation in §7 with the reason. The `missing_properties` 32-name cap itself is sound.

[CR6-04][statement-accuracy] §1 ticket-mirror note states the ticket reads `spec-r5`; it reads `spec-r6`.
File: spec §1 ("Ticket mirror note"); `.scratch/bounded-result-schema-compat/issues/01-…md:32`
ID: CR6-04 (recurrence of the CR5-04 class)
Confidence: HIGH
Issue: §1 asserts the ticket "already reads … (spec-r5)" and will be refreshed to spec-r6; the ticket already reads "Specification AC ids (**spec-r6**): AC1…AC8 — … `spec-r6.md` §5". The note is stale in the same way CR5-04 flagged, one revision later.
Fix: state the ticket already carries spec-r6/AC1–AC8.

[CR6-05][statement-accuracy] R3's "no paging `_meta` is injected" for under-ceiling results is contradicted by the under-ceiling identity-reuse branch.
File: `internal/service/bounded_delivery.go:36-51`; spec R3 §2, AC5 §5
ID: CR6-05
Confidence: MEDIUM
Issue: Inside the `<= DeliveryCeilingBytes` branch (`:36`), a session identity hit returns `renderDuplicateReference(entry)` (`:41-51`) — a frame that carries the paging envelope for a payload at or below the ceiling (true today, and after relocation it carries `_meta["mcp-bridge/paging"]`). R3 reads as though all under-ceiling results pass through with no paging `_meta`. AC5's differential fixture avoids the identity path, so it passes while the prose over-generalizes.
Fix: scope R3 to the pass-through branch, or note the duplicate-reference exception.

[CR6-06][statement-accuracy] the §10/T1 write-path enumeration for the commit ripple is incomplete.
File: `internal/service/result_handle.go:118,121`; `internal/service/result_handle_test.go:61,121,166,211,304,582,589,619,644,650`; spec §10, §6 T1
ID: CR6-06
Confidence: HIGH
Issue: If `commitWithIdentity` gains the required contract parameter, its wrapper `commit` (`result_handle.go:118`) does too, and every `store.commit(...)` call site must change. §10 lists only the `commitWithIdentity` sites (`:377,:407,…,:594`), omitting the ten sibling `commit` sites in the same file. The ripple is still *covered* because `result_handle_test.go` is in the write set, but the enumeration understates it.
Fix: list the `commit` call sites alongside the `commitWithIdentity` ones.

### Closure evidence (r5 findings, independently verified)
- **CR5-01**: CLOSED for its stated case — the rewrite/extension re-keying and the collision carve-out are consistent with `direct_execution.go:120-125`; AC1(c) added. Residual sub-case remains: see CR6-01.
- **CR5-02**: CLOSED — contract persisted on `resultEntry` at commit (`result_handle.go:121`), R4 emission timing stated, AC2 terminal+duplicate sub-oracle added; `result_handle_test.go` added to §10.
- **CR5-03**: CLOSED — the five measurement sites are enumerated with per-site object-term presence and match the code (`:240` `resultPageLayout`→`resultEnvelopeContentBudget`; `:338-365` `boundedResultPrefix`; `:398` `addProjectionDisclosure`; `:448` `projectionFieldsBudgetForMetadata`; `:406-444` `projectionFieldsBudget`), and the `projectionFieldsBudget` reservation is correctly noted as running before any result exists (`direct_execution.go:64-66`, `tools.go:939-941`).
- **CR5-04**: NOT fully closed — see CR6-04.
- **CR5-05**: CLOSED — `server` presence attributed to the emit site and to AC2 (production), AC8 (validator acceptance only), matching `envelope.go:191-193`.

### Advisory mechanical findings — adjudication
- `stale-citation`: **FALSE POSITIVE / resolved.** The go-sdk anchor is cited in reproducible module-cache form and explicitly labeled non-repo (spec §3/§9); no repo-root resolution is claimed.
- `shared-oracle`: **FALSE POSITIVE.** AC1…AC8 map to eight distinct test names (`TestBoundedFramesStructuredContentSchemaCompatible`, `TestSubstitutionLogFields`, `TestBoundedFrameHardFailsOnlyWhenEmpty`, `TestPagesConcatenateToOriginal`+integration, `TestDirectBoundaryFidelityUnchanged`, `TestBoundedPreviewDeliversUpstreamStructured`, `TestSubstitutionLogValidJSON`, `TestSubstitutionLogPassesVocabulary`); "no two ACs share a test" holds.
- `ticket-mirror-drift`: **FALSE POSITIVE** — the ticket carries AC1…AC8 (but §1's description of it is stale; see CR6-04).

### Positive Observations
- **Review target 1 verified:** the inclusion fit test uses pinned-width sizing metadata (`previewSizingMetadata` `total_bytes: math.MaxUint64`; `pageSizingMetadata` `resultPageMaxWidth`/`math.MaxUint64` at `bounded_delivery.go:297-320`), so inclusion never depends on actual envelope digit widths; the object term uses its real size (correct by design).
- **Review target 2 verified:** the contract as a **required** parameter, with no nil default, forces compile-time coverage of all nine production call sites (`direct_execution.go:87,90,92`; `tools.go:544,696,834,1131,1134,1136`); the wrong-value risk is bounded by AC2's per-call-site oracle. I confirmed the ripple is contained: every `deliverBoundedResult`/`deliverBoundedResultWithIdentity`/`commit`/`commitWithIdentity` caller outside production lives in a file already in the §10 write set.
- **Review target 3 verified:** relocation is genuinely uniform — preview, page/retrieval, terminal and duplicate renders all converge on the four shared renderers, and the publisher-namespace path (`publisherResultOwner`/`publisherResultResolver`) reuses them; no divergent path found.
- **Review target 5 verified:** no production (non-test) consumer reads the paging envelope from `structuredContent` (grep: only `bounded_delivery.go` producers and the placement-independent `config/bounds.go` sizing helpers); the wire-visible break is external and is stated accurately in §8.
- AD5 feasibility: `sdkToolDescriptor` advertises `def.OutputSchema` verbatim (`tool_metadata.go:29-31`) and `core.ToolDefinition.OutputSchema json.RawMessage` exists (`core.go:31`), so the proxied contract derivation is sound.
- Vocabulary feasibility: `envelopeFieldNames` lacks `frame_kind`/`missing_properties` and includes `tool`/`server`; `addEnvelopeFields` default branch returns false; `validOperation` includes `call_tool`; the contract test pins 37 (`logging_contract_test.go:116-117,:796`) → 37→38 anchored. AC8's wording is now correct (validator acceptance, not production presence).

### Open Questions (low-confidence, non-blocking)
- [MEDIUM] Confidence: LOW — R4 emits for a *delivered* upstream object that is verbatim but fails the client schema. The event then reports a "substitution" that did not occur (related to CR6-03); confirm this is intended rather than an upstream-fidelity warning that should carry a distinct name.

### Review limits
Read-only review with no shell/LSP: the go-sdk `Meta`/`_meta` claims were accepted as labeled in the module-cache form; all other anchors were checked against the working tree. Behavior claims are structural, from source.

### Recommendation
CR6-01 is a concrete, evidence-backed design gap of the same class prior rounds treated as blocking (a normative R6/AD1 claim plus an incomplete oracle for its sub-case); CR6-02..06 are cheap accuracy/omission fixes. No CRITICAL/HIGH issue remains, and the owner contract is correctly captured.

REQUEST CHANGES