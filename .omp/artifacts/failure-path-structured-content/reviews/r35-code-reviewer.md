## Code Review Summary

**Subject mode:** specification (pre-implementation)
**Pass:** initial (review unit 3 of 3 per the dispatch packet)
**Candidate:** `failure-path-structured-content` r35 — `.scratch/failure-path-structured-content/spec-r35.md` (sha256 5c724ef0…b5c, supplied; not recomputed — read-only toolset)
**Reviewed inputs:** ticket `01-failure-path-structured-content.md` (A1–A3 verbatim), `.omp/artifacts/failure-path-structured-content/ledger.md` (through r33), `refinement-r0.json`/`root-cause-r0.md` (as packet context), and live `internal/service` bytes for every anchor below.
**Files reviewed (live):** `tools.go`, `direct_execution.go`, `bounded_delivery.go`, `error_attribution.go`, `tool_metadata.go`, `projection.go`, `session_exposure.go`, `result_handle.go`, `core/core.go`, `catalog/schema.go`, and the named test files.

**Total issues:** 12 (1 HIGH, 5 MEDIUM, 6 LOW) + 1 open question.

### By Severity
- CRITICAL: 0
- HIGH: 1
- MEDIUM: 5
- LOW: 6

### Issues

**[HIGH][spec-conformance/correctness] CR35-01 — The delivered real object is never validated; only the maxObject is**
File: spec AD4 (real-object rule), ASSUMPTIONS; live `internal/service/direct_execution.go:81-94`, `internal/service/bounded_delivery.go:49-52`
ID: CR35-01 (new)
Confidence: HIGH
Issue: AD4 builds the real object "at bounded widths" and names only two fallback triggers: an "un-copyable member" and "an upstream non-attribution member that would break validity." It never requires validating the constructed real object against the served schema. The ASSUMPTIONS claim "a schema constraining those members beyond the reachable set is validator-rejected at publication ⇒ suppressed (R2)" is false for member *values*: AD3 validates only the maxObject, whose `message`/`result` are `maximalFailureMessage` and whose `property_path` is the publication derivation. Concrete reachable counterexamples:
- Output schema `{"type":"object","required":["message","result"],"properties":{"message":{"const":"<maximalFailureMessage>"},"result":{"type":"string"}}}`. The maxObject validates (message = the constant) ⇒ `repairable=true` and advertised. A real upstream error delivers `message` = the upstream prefix ⇒ const violation ⇒ the caller's SDK reproduces the exact #183 `Output validation error`.
- `{"type":"object","required":["property_path"], ...}`: the maxObject always authors `property_path` (AD3(i)), so it validates; AC2(a-vi) requires the real object to *omit* `property_path` for rows with no live path ⇒ invalid delivery.
This defeats R1's "always schema-valid" guarantee for a class of advertised schemas that R2 will not suppress.
Fix: make `realFailureObject`'s result gate on `catalog.ValidateSchema(string(contract.schema), string(candidateJSON))`, falling back to a fresh copy of the stored maxObject (with the frame's carried `execution_state`) on any construction *or* validation failure; keep the maxObject itself publication-validated (R2). Add one oracle (AC1 or AC2) using a `message` const equal to `maximalFailureMessage` (or a `minLength` above a short body) and a required `property_path`, asserting the delivered S is the maxObject, not the invalid real object.

**[MEDIUM][spec-inconsistency] CR35-02 — maxObject membership and the real object's membership are not one contract**
File: spec AD3(i), AD4 ("same member shapes as the maxObject"), width invariants, AC2(a-vi); live `error_attribution.go:47-81`
ID: CR35-02 (new)
Confidence: HIGH
Issue: three mutually inconsistent statements: (a) AD4 says the real object has "the same member shapes as the maxObject"; (b) AD3's maxObject member list is the six members (`code`, `message`, `tool_name`, `server`, `execution_state`, `property_path`) plus wrap `result`/consts, but the width invariants and AC1(a)/AC2 require the delivered object to always carry `retryable:false`, which AD3 does not list; (c) AC2(a-vi) requires the real object to *omit* `property_path`, which the maxObject always authors. The publication-validity argument ("real object shares the maxObject's shapes") therefore does not hold as written, and AC3(iii)'s closed-key reasoning ("admitting every candidate member") is ambiguous about `retryable`.
Fix: publish one explicit membership table used by AD3, AD4, AC3(iii) and the ACs: `retryable` always present in both; `property_path` present only when a frame-real path exists in the real object but always present in the maxObject (or always present in both as `""`), and then require the delivery-time validation gate from CR35-01 so a required `property_path` is satisfied via fallback.

**[MEDIUM][coverage-gap/falsifiability] CR35-03 — §9 claims `property_path` absence oracles for rows 5/7/8a that do not exist**
File: spec §9 bullet 2; AC2(a), AC2(a-iii-β), AC2(b), AC2(c)
ID: CR35-03 (new; partially reopens the r33 MEDIUM "property_path has two conflicting sources")
Confidence: HIGH
Issue: §9 states "rows 1/5/7/8a (no live path) assert absence — so a fabricated `contract.propertyPath` fill fails an oracle." Only AC2(a-vi) asserts absence. AC2(a) (row 7), (a-iii-α/β), (b) and (c) carry a live contract whose publication `propertyPath` can be non-empty and assert nothing about `property_path`. A miswire that passes `contract.propertyPath` into `realFailureObject` therefore passes every oracle except possibly (a-vi), where the unresolvable input schema may yield `""`. The r33 MEDIUM is only half-closed: the rule is now explicit (AD4) and equality is pinned (a-ii), but the fabricated-fill falsifier is absent.
Fix: add `property_path`-absent assertions to (a), (a-iii-β), (b) and (c) (or a shared `assertNoPropertyPath` helper invoked by each), matching §9's claim.

**[MEDIUM][preservation/ambiguity] CR35-04 — the `:305`/`:354` attribution override is not gated on `repairable`, and the pinning test is outside AC4**
File: spec §4 change 6, disposition row 5; live `internal/service/progressive_direct_execution_test.go:~865-889` (probe at `:863`), `tools.go:303-305`
ID: CR35-04 (new)
Confidence: MEDIUM-HIGH
Issue: change 6 says the `!ownerOK` site "gains the served-entry union lookup … plus the CR32-class attribution override from the SAME lookup", while `rejectPinnedCall` returns "the r4 result byte-for-byte" when `contract.repairable` is false. If the attribution override is applied unconditionally, a non-repairable tool's `:305` rejection gains `server`/served `tool_name`, violating R3(a) and breaking the live `TestPinnedCallRejectionAttributionSources` probe, which pins `len(payload)==5` with `server==nil` (the probe's epoch header `"0"` is invalid ⇒ `ownerOK=false`, `internal/service/session_exposure.go:175-176`). That test is **not** in AC4's named preservation set, so T1 is not told it must stay green, and AC2(c) uses the same recipe only for the repairable fixture.
Fix: state explicitly that the union-lookup attribution override and the repaired object apply only when `contract.repairable`; otherwise the `:303` attribution and r4 result are byte-identical. Add `TestPinnedCallRejectionAttributionSources` to AC4's preservation set (or add a non-repairable `:305` subtest asserting `server` absent).

**[MEDIUM][feasibility/anchor] CR35-05 — outer-arm capture "resolved once at `:325`" is unreachable for the outer `catalog_changed` case**
File: spec disposition row 8, AC2(a-iii-β); live `internal/service/tools.go:314-325`, `:348-356`
ID: CR35-05 (new)
Confidence: HIGH
Issue: row 8 says the union entry is "resolved once at `:325` into a local shared by the `default:` arm and the failure block". Live: `registration := coordinator.union[toolName]` is inside the `default:` arm (`:319-325`); the outer case `!acceptedKnown || acceptedGeneration != assembly.Generation()` (`:314`) matches before `default:`, so `:325` never executes and `projected` is zero for the AC2(a-iii-β) mutation. An implementer who follows row 8 literally cannot capture the union entry for the outer arm; §4 change 6's "captures … INSIDE the locked section before the `:348` Unlock" is the correct instruction, but it contradicts row 8 and the capture must be hoisted above the switch (or added to the post-switch block before `:348`).
Fix: replace row 8's parenthetical with "hoist `registration := coordinator.union[toolName]` (or add a lookup) before the switch / in the post-switch block, before `:348`", and note that `:325` executes only in `default:`.

**[MEDIUM][feasibility] CR35-06 — AC1(i) and AC3(vi-second) require an interest-lane publication the named fixture cannot produce**
File: spec AC1 header + AC1(i), AC3(vi-second); live `internal/service/progressive_projection_test.go:24-32` (config pins exactly one tool), `:55-63`, `projection.go:306-327` (pins use `publishedToolName`; interests use `effectiveWireName` and are suppressed for pinned targets)
ID: CR35-06 (new)
Confidence: MEDIUM-HIGH
Issue: `newSchemaAdvertisedDirectFixture` is specified as `progressiveTestDeps(upstream)` + `Discover` override + the `progressive_projection_test.go:148-163` recipe (`runtime.Reload` → `surface.Published` → re-list). `Published` publishes pins, and `progressiveTestConfig` always pins exactly one tool; a 60–94-byte rawName under `alpha` yields the **pinned** served name `publishedToolName` = the 67–101-char wire (the `PublicToolNamePattern` admits it). AC1(i) requires the **interest-lane** served name `effectiveWireName` = the 54-char hash (wire >64) and asserts the delivered `tool_name` equals that hash; AC3(vi-second) requires the same lane in `tools_test.go`. No constructor parameter or publication step establishes an interest (the interest lane is created by `expose_tools`; `preparePinProjection` explicitly excludes interests for pinned targets). AC1(i)/AC3(vi-second) are therefore not constructible from the specified fixture as written.
Fix: add a lane (pin vs interest) parameter/step to the fixture (e.g. an `expose_tools` call before the re-list precondition, with the precondition asserting the served name equals `effectiveWireName` for the interest lane), or give AC1(i)/AC3(vi-second) their own named setup.

**LOW findings**

- **[LOW][ambiguity] CR35-07 — AC1(h-α)'s `measured` is unnamed.** File: AC1(h-α). The sentence "its frame EXCEEDS the ceiling pinned to `measured + MaxUpstreamCodeBytes − codeWidth`" only holds when `measured` is the **stored maxObject** frame measurement; if read as the real object's measurement, `resultReferenceFits` returns true at equality (`bounded_delivery.go:248-258`) and the real object is kept. Fix: say "`measured` = the maxObject frame measured with `resultMeasurementBase`/`measureResult`".
- **[LOW][wording] CR35-08 — AC2(a-iv) mislabels the encode-error text.** It calls `"the bridge could not encode the tool result"` "the constructible real-object path's message"; live, that text belongs to the IsError:false frame path (`bounded_delivery.go:52`) pinned by AC2(a-v). No oracle impact. Fix the parenthetical.
- **[LOW][description] CR35-09 — AC2(c) says "NO exposure-epoch header"; the live recipe sets it to `"0"`.** `progressive_direct_execution_test.go:~881` sets `exposureEpochHeaderName: "0"`, which `requestExposureEpoch` rejects (`session_exposure.go:169-177`). Same effect; correct the wording.
- **[LOW][anchor] CR35-10 — `progressive_projection_test.go:148-163` does not contain the Reload/Published/re-list steps.** `:148-163` holds the schema/Discover override; `runtime.Reload` is ~`:194`, `surface.Published` ~`:565`. The recipe exists; the cited range is partial (recurrence of the r33 anchor class).
- **[LOW][observability] CR35-11 — AD2's log-survival claim cites the wrong helper for row 3.** Dispatch failures (`direct_execution.go:155-185`) log via `logDispatchFailure` (`error.*` = the dispatch code), not `logAdmissionFailureWithAttribution`'s `reason`. The taxonomy does survive; the parenthetical is inaccurate.
- **[LOW][evidence] CR35-12 — revision/ledger provenance cannot be confirmed from supplied evidence.** §1's `priorRevision.sha256` is the literal placeholder `<coordinator recomputes …>`; the ledger tail ends at "r34: final review unit (3 of 3)" with no r34 outcome or r35 entry, while the packet says r35 is unit 3 of 3. I cannot verify the round count or the prior hash from the supplied artifacts.

### Open Questions (low-confidence findings — surfaced, not blocking)
**[LOW] Describe fail-closed omission narrows describe beyond R2**
File: spec AD5/R2; live `tools.go:685-686`
Confidence: LOW
Issue: gating describe on the *served* descriptor means a repairable catalog tool absent from the caller's union (e.g. an unpinned, unexposed tool) loses `output_schema` even though the tool is advertised elsewhere. This is disclosed ("fail-closed omission when neither hits"), and every existing describe pin uses a served tool, so no current test breaks — but it is a semantic change to "describe answers one exact stored definition" that no AC pins.
Fix (optional): state the consequence explicitly in R2, or restrict fail-closed omission to the suppression case (unrepairable) and require a served entry only when the caller has one.

### Closure evidence for the r33 findings
- r33 HIGH (describe gate data race) — **CLOSED as a requirement**: AD5 now mandates a NEW barrier-held section around both candidates with copy-before-Unlock (matches the live precedents `tools.go:325`, `session_exposure.go:92-97`).
- r33 MEDIUM (property_path source) — **PARTIALLY OPEN**: the source rule is now explicit and (a-ii) pins equality, but the absence falsifiers are missing (CR35-03).
- r33 MEDIUM (AC1 constructor) — **CLOSED**: signature/returns match `newDirectExecutionFixture` live; parameterization specified.
- r33 LOW (projection.byName `:262-268`, result_handle `:141`) — **CLOSED**: both anchors verified against live bytes.
- r33 LOW (`maximalFailureObject` naming) — **CLOSED**: `computePublicationVerdict` is the only name used.
- r33 LOW (AC3(iii) wrap-result wording) — **CLOSED**: the always-authored `property_path` reasoning is now stated.
- r33 Open Question (AC2 has no (d) subtest) — **CLOSED**: stated by design; AC1(h-β) is the sole S-less pin.

### Positive Observations
- **Prune fidelity is clean.** No `registeredTool`/tuple machinery, no `registryDelta.add` type change, no handoff staging (`testBeforeRegistryAdd`), no stale-handler special-casing at `tools.go:314-337`, no fallback AC rows, no caller-enumeration claims. Residuals (a)/(b)/(d) are exactly the owner-scoped set.
- **Envelope is coherent.** One T1, 11 write paths; `pinnedToolHandler`/`callPinnedTool` signatures untouched; the only out-of-envelope callers are safe (`pinned_tool_benchmark_test.go` calls the unchanged 2-arg handler; `result_handle_test.go:712` calls the unchanged 3-arg `outputSchemaContract`; no out-of-envelope `boundDirectExecution`/`rejectPinnedCall` caller exists — grep-verified).
- **The r4/r9 preservation claims are grounded.** The progressive fixture definitions have no `OutputSchema` (`progressive_projection_test.go:67-79`), and the out-of-envelope schemas at `:152/:342/:529` are repairable (required const members; additional members admitted), so the publication gate does not silently break out-of-envelope suites.
- **Anchors mostly verify**: `direct_execution.go:34/37/56/83/94`, `tools.go:304/308/325/336/344/348/356/412/686`, `projection.go:257/262-268/497/743/751-754`, `bounded_delivery.go:24-41/49-52/118-119/248-258/259-270/272/359/450`, `error_attribution.go:9-15/25/47-116`, `tool_metadata.go:21/31-33`, `result_handle.go:141/241/248-250/518-538` all match live bytes; the two-candidate name divergence (`publishedToolName` vs `effectiveWireName`) is real and matches `projection.go:306-327`.
- **AC4's named preservation suites exist at the cited anchors** (`bounded_delivery_test.go:206/416/452/1590`, `tool_metadata_test.go:170-178`, `tools_test.go:771`), and the S-less constructor (`internalErrorResult`) is correctly restricted to the renderers' residual-(d) path.

### Recommendation
REQUEST CHANGES

REQUEST CHANGES