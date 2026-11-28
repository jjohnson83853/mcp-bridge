## Code Review Summary

**Subject mode:** Specification (implementation absent by design)
**Pass:** Initial
**Candidate:** `bounded-result-schema-compat-r5` @ r5 — reviewed input `.scratch/bounded-result-schema-compat/spec-r5.md` (sha256 5b67fa24…cb36), plus ticket, owner-cause, evidence, and live interfaces.
**Method:** W09E; Stage 1 (spec compliance: R1–R6 → AC1–AC8 → T1–T4) before Stage 2 (quality/feasibility).

**Files Reviewed:** 16 (spec + 3 intake artifacts + 12 source/module anchors)
**Total Issues:** 5

### By Severity
- CRITICAL: 0 | HIGH: 0 | MEDIUM: 3 | LOW: 2

### Issues

[CR5-01][spec-contradiction] [MEDIUM] Confidence: HIGH
AD1(iii) over-omits the disclosure-key-collision case, contradicting R6.
Anchor: `internal/service/direct_execution.go:118-139`; AD1(iii) §3; R6 §2.
Issue: For a disclosure-key collision (`collision && decision.Applied`), `applyDirectProjection` sets `Reason=disclosure_key_collision`, `Applied=false`, skips `*result = candidate`, and skips the `!collision` extension block — so the frame's `structuredContent` remains the **pristine upstream object verbatim**, yet the decision is disclosed. AD1(iii) ("disclosed ⇒ omit") then drops a schema-satisfying object that R6's precondition ("available unmodified") requires preserved; R4 also fires a spurious substitution event (omission ⇒ all required missing). §9 flags this exact "AD1(iii) vs R6 carve-out" consistency target.
Fix: key omission on the actual value transformation/injection branches, not on `disclosureDecision` alone — e.g. omit when applied-rewrite, disclosure-replacement, or disclosure-extension occurred; include verbatim on collision; or add an explicit carve-out naming the collision case.

[CR5-02][design-gap/coverage] [MEDIUM] Confidence: MEDIUM
Contract is not persisted on `resultEntry`; terminal/duplicate R4 emission is under-specified and unoracled.
Anchor: §4 "Data contract"; T1/T3 §6; R4 §2; AC1/AC2 §5.
Issue: R4 requires one event per preview **and** terminal **and** duplicate frame, and §8 pins "one event per frame render". Terminal frames render at retirement and duplicates at reuse (only `resultEntry` in scope — `internal/service/bounded_delivery.go:120-140,268-292`); the call-time contract (`{server,tool,requiredProperties}`, AD5) is a delivery parameter and `resultEntry` (result_handle.go:33-55) carries neither contract nor server. The data contract adds only the reference object. No AC oracle asserts a terminal or duplicate frame emits the event (AC1 pins only the structuredContent clause for those kinds).
Fix: extend the data contract so `resultEntry` persists the contract (`server`/`tool`/`requiredProperties`) alongside the reference object, and add an AC2 sub-oracle for terminal+duplicate emission.

[CR5-03][design-gap] [MEDIUM] Confidence: MEDIUM
The CR4-02 "single sizing base" enumeration misses two `resultEnvelopeContentBudget` callers.
Anchor: §4 "Sizing rework"; `internal/service/bounded_delivery.go:396-450`.
Issue: §4 names only the fit test, `boundedResultPrefix` and `resultEnvelopeContentBudget`. `addProjectionDisclosure` (:396) and `projectionFieldsBudget`/`projectionFieldsBudgetForMetadata` (:405-450) also call the helper with envelope-only maps. Once the object term enters the shared base, these sites are envelope-only and would over-estimate remaining budget (the precise failure mode §4 warns about: "the two paths must never disagree"). Without a stated flow of the object term, the "single base" invariant is not enforced at every measurement site.
Fix: enumerate every `resultEnvelopeContentBudget`/`measureResult` measurement site and state, per site, whether the reference-object term is present.

[CR5-04][statement-accuracy] [LOW] Confidence: HIGH
§1 ticket-mirror note is itself stale.
Anchor: §1 "Ticket mirror note"; ticket `.scratch/…/01-…md:32-33`.
Issue: §1 claims the ticket "currently reads … (spec-r4)" and will be refreshed to spec-r5; the ticket already reads "spec-r5 … AC1…AC8". Minor self-inconsistency of the same class the note corrects.
Fix: state the ticket already carries spec-r5/AC1–AC8.

[CR5-05][statement-accuracy] [LOW] Confidence: HIGH
`server` "emitted unconditionally" is imprecise.
Anchor: §7 Logging; AC8 §5; `internal/observe/envelope.go:192`.
Issue: `buildEnvelope` emits `record["server"]` only under `safeServer(entry.Server)`, so presence depends on the emit site setting `Entry.Server` from the contract (AD5). AC8's constructed-Entry oracle cannot establish production presence; only AC2's captured-entry oracle can.
Fix: state that the R4 emit site sets `Entry.Server` from `contract.server`; cite AC2 (not AC8) as the presence oracle.

### Open Questions (low-confidence, non-blocking)
[MEDIUM] Confidence: LOW — `projectionFieldsBudget` reserves budget before any reference object exists; confirm its envelope-only base stays conservative once the object term is added at delivery time.

### Positive Observations
- Review target 1 satisfied: inclusion uses pinned-width sizing metadata (`uint64(math.MaxUint64)`, `resultPageMaxWidth` at `bounded_delivery.go:297-320`), so inclusion never depends on actual digit widths; the object term uses its real size (correct).
- Review target 2 largely handled: contract as a **required** parameter forces compile-time coverage of all 9 production call sites (`tools.go:544,696,834,1131,1134,1136`; `direct_execution.go:87,90,92`); wrong-value risk is oracled by AC2's per-call-site clause — sound.
- R2 feasibility verified: go-sdk `type Meta map[string]any` (`shared.go:504`), embedded `Meta \`json:"_meta,omitempty"\`` at `protocol.go:266` — the namespaced key is constructible.
- Review target 5 verified: no production consumer reads the paging envelope from `structuredContent` (readers at `direct_execution.go:82,113,126,184`, `tools.go:1033,1649,1335` are projection/upstream/error paths) — migration scope correct; R3 boundary `<=` (`:36`) with AC5's 8192/8193 fixtures is off-by-one correct.
- AC3 guard pinned at renderer level makes the empty-prefix branches (`:344-346,:353-356`) deterministically reachable.

### Advisory mechanical findings — adjudication
- `stale-citation`: **RESOLVED.** Module-cache form verifies (`…/go-sdk@v1.8.0/mcp/protocol.go:266` = `shared.go:504`); non-repo label correct.
- `shared-oracle`: **FALSE POSITIVE.** AC1–AC8 map to distinct test names.
- `ticket-mirror-drift`: **FALSE POSITIVE** — ticket carries AC1…AC8 (but §1's claim about it is stale; see CR5-04).

### Recommendation
REQUEST CHANGES

CR5-01 is a normative contradiction (AD1(iii) vs R6) and CR5-02/03 are design-completeness gaps on stated requirements; all are concrete and cheap to close.

REQUEST CHANGES