## Code Review — `failure-path-structured-content` r32 (specification mode, initial pass)

**Subject:** specification; candidate `.scratch/failure-path-structured-content/spec-r32.md` (sha 179d3ff7…). **Limits:** read-only; no git/LSP; RED/GREEN not run (not claimed). All focus anchors re-verified against live bytes; corrections below.

### Issues

**[CR32-M1][coverage-gap][MEDIUM][Confidence: HIGH] AC1/AC2 fixture publication seam is unnamed**
File: `spec-r32.md:129-130`; live `progressive_session_test.go:258` (`newProgressiveSessionHarness` hardcodes `progressiveTestDeps`), `progressive_projection_test.go:67-92` (three fixed defs, no `OutputSchema`, short rawNames), `progressive_direct_execution_test.go:61` (`newDirectExecutionFixture` takes only `upstream`).
Issue: AC1 needs a *served* descriptor carrying the docker `outputSchema` (schema read from `tools/list`) and AC1(i) a 60–94-byte rawName; AC2(a-ii)/(a-vi)/(a-vii)/(b)/(c) need a repairable contract from a published projection/union entry. No seam is named to inject `OutputSchema`/long rawName into publication.
Fix: name the variant constructor in T1 (e.g. `Runtime.Reload(progressiveTestConfig(t,"old"), deps with Discover overridden)` + `surface.Published` + re-list), precedent `progressive_projection_test.go:148-163`.

**[CR32-M2][spec-conformance][MEDIUM][Confidence: HIGH] `server` has no source on union-only rejection paths**
File: `spec-r32.md:130` (AC2 a-iii-β/b/c), `:110`; live `tools.go:303`, `:350-352`.
Issue: `attribution.server` is set only when `projected.binding != nil`. The outer `catalog_changed` arm (`acceptedGeneration` bump), the removed-projection unknown-tool case, and `:305` all have `projected` zero; `realFailureObject` (`spec:105`) takes no server except `attribution`, and `contract.server` is not passed. Specified design therefore delivers S without `server`; AC2's `server` assertions fail.
Fix: state that `:305`/`:354` sites set `attribution.server = registration.target.serverID` and `toolName = boundedAttributionValue(registration.descriptor.Name,…)` from the barrier-held union lookup, or add a `server` parameter sourced from `contract.server`.

**[CR32-M3][feasibility][MEDIUM][Confidence: HIGH] AC2(a-vii) requires `directAdapterForTest` to populate new fields**
File: `spec-r32.md:130`, §9.1; live `progressive_direct_execution_test.go:151-160`.
Issue: the recipe retires the server *before* the call, so the lease must pre-exist ⇒ the execution must come from `directAdapterForTest`, whose literal omits `servedName`/`contract`. `contract.repairable` is then false and the `:55-56` return keeps the r4 shape — the AC's assertions fail. §3 calls the helper in-envelope but no design step extends it.
Fix: populate `servedName` from `projected.descriptor.Name` and `contract` via `servedContractFromEntry(projected)`; list it in T1. Existing users stay green (their defs advertise no schema).

**[CR32-L1][documentation][LOW][HIGH]** `spec:169` says "three test files"; the write set lists four (`progressive_direct_execution_test.go`, `bounded_delivery_test.go`, `tool_metadata_test.go`, `tools_test.go`). Fix: say four.

**[CR32-L2][anchor][LOW][HIGH]** AC2(a-vii) cites `progressive_direct_execution_test.go:452-478`; the recipe begins at `:448` (end `:478` is exact). All other cited anchors are exact: `tools.go:303/:304-305/:325/:340/:344/:348/:350-352/:354/:412/:685-686/:1210-1229/:1233-1239`; `projection.go:257/:267-273/:312/:339/:497-513/:743-753/:1042`; `error_attribution.go:47-81/:82-84/:86-116`; `bounded_delivery.go:24-28/:30-32/:34-41/:50-52/:118-119/:175/:207/:248-258/:259-270/:310`; `result_handle.go:39-57/:55/:56/:142/:241/:518-524/:526-538`; `tool_metadata.go:21/:31-33`; `catalog/validate.go:21/:40`; `catalog/schema.go:19`; test mutations `:637/:643/:650/:654/:672/:693/:704/:863`; `bounded_delivery_test.go:32/:71/:206/:416/:452/:1590`.

### Open Questions
**[LOW confidence]** `AC2(a-iv)` labels a delivery-internal failure as `unknown` while R1(c) says "the frame's true value"; for an upstream-error frame the true state was `executed`. Internally consistent with R1(c)'s own "unknown on delivery-internal frames" clause — advisory only.

### Positive Observations
Prune fidelity is clean (no tuple/`registeredTool`, no `registryDelta.add` change, no handoff/stale-handler special-casing, no fallback rows, no caller enumeration). CR31-L1's five anchor corrections are exact. `internalErrorResult` renderer-only scoping is consistent across §1(d)/R4/AD2/row 13. AC3(vi-second) correctly inverts the CR30-H2 fixture. Envelope is one T1 with pinned `pinnedToolHandler`/`callPinnedTool` signatures.

**CR31 closure:** M2 closed; M3 closed; L1 closed; L2 closed (rows 10/11 confirmed fitless in live bytes); **M1 partial** — oracles are named but blocked by CR32-M1/M3.

### Recommendation
REQUEST CHANGE**Recommendation**
REQUEST CHANGES
