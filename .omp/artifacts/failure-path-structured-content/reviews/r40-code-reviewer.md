## Code Review Summary

**Subject mode:** specification (Stage-1). **Pass:** initial. Candidate `failure-path-structured-content-r40` (spec-r40 sha256 270a77ab…), owner acceptance A1–A3 verified in the ticket, packet + r36-scope intake read.
**Files Reviewed:** 23 (spec-r40, spec-r39 §7/§8, ledger, refinement, root-cause, execution-state.json, and live sources `direct_execution.go`, `bounded_delivery.go`, `error_attribution.go`, `tool_metadata.go`, `tools.go`, `projection.go`, `session_exposure.go`, `reload.go`, `result_handle.go`, `config.go`, `catalog/schema.go`, `bounds.go`, plus the 5 test files).
**Total Issues:** 12 — CRITICAL 0, HIGH 2, MEDIUM 6, LOW 4.

### Issues

[HIGH][spec-contradiction] R1 and AD3 prescribe different `structuredContent` when the upstream-S merge fails validation.
Anchor: §2 R1 merge paragraph vs §4 AD3 "**Fallback, one rule:** on any validation failure — merged or unmerged — deliver the stored maxObject". R1 says the *bridge object alone* is delivered for merged-failure; AD3 says maxObject. AC1(f2) sides with R1 ("delivered S is the bridge object alone") but never asserts `message`, so it cannot distinguish real object from maxObject; §9 ("takes the fallback") sides with AD3. Confidence HIGH. Fix: split AD3 into two cases per R1 (merged-failure → real object + labeled block; bridge-object validation failure → maxObject) and pin `message` in AC1(f2).

[HIGH][delivery-inconsistency] AD3's maxObject clause at `bounded_delivery.go:294` changes under-ceiling *duplicate* deliveries.
`renderDuplicateReference` (:272) is reached from the ≤`DeliveryCeilingBytes` branch (`bounded_delivery.go:85-100`) whenever the request has an identity (`tools.go:1639-1666`, `RetainedResults != nil`) and the entry was retained (`result_handle.go:123-178`). A repeated identical failing call therefore returns maxObject (`message=maximalFailureMessage`) while the first returned the real object (`message`=marker prefix) — violating R1's under-ceiling contract. No AC covers a duplicate frame. Confidence HIGH. Fix: at :294 key the substitution on `len(entry.payload) > entry.deliveryCeilingBytes` so the duplicate reproduces the original frame, or exclude :294 from the clause.

[MEDIUM][design-invariant] AD1 requires both "shallow-copied as-is" and "the delivered object never aliases the stored maxObject's nested containers" (§4 AD1); a shallow copy *does* alias nested map/array consts. No oracle exercises object/array consts. Fix: state the invariant as "no delivery site mutates nested containers; nested const values may be shared", or mandate deep copies and accept the allocation.

[MEDIUM][design-feasibility] AD3(1)/(2) cannot be sequenced as written at `direct_execution.go:81-91`.
The real object + merge + `catalog.ValidateSchema` is built before `boundedCallToolResultWithIdentity`, so it cannot be conditioned on the ceiling; §9's "verify no per-failure `catalog.ValidateSchema` runs on the over-ceiling path" is unachievable. Separately, AC1(g) specifies only "small `delivery_ceiling_bytes`": when the preview ceiling exceeds the measured maxObject frame, `resultReferenceFits` (:248, used by :373/:456) never nils it, so the "unconditional bypass" is not falsified. Fix: set `preview_ceiling_bytes` below the measured maxObject frame (`bounds.go:246` allows ≥1) and assert S non-nil, or declare the bypass unobservable.

[MEDIUM][owner-acceptance] R2's no-union-entry describe fallback re-advertises unrepairable schemas.
For an unpinned, unrevealed tool, describe falls back to `binding.Def.OutputSchema` (`tools.go:685-686` path); after reveal `tools/list` omits it. Owner acceptance A2 ("No tool advertises an `outputSchema` for a path that can return text-only on failure") is violated at the describe surface; §1 declares no such residual. Fix: declare it as a residual with owner acknowledgement, or resolve the stored verdict at describe (explicit exception to AD2's one-source rule).

[MEDIUM][test-accounting] AC2(vi) is labelled "guard row — green pre-change", but its "omits when suppressed" half cannot be true today (no gate; describe always emits `binding.Def`). §9's claim that a name-keyed lookup "silently breaks `tools_test.go:771-772`" is unsupported: `h.readName` is the hash (`tools_test.go:152`) and that fixture schema is repairable, so the fallback emits identical bytes. Fix: list AC2(vi) as RED; drop the :771-772 attribution (the real oracle is AC2(vi)'s suppressed+hash case).

[MEDIUM][authority-provenance] Packet AC2 (pre-dispatch rejection) is dropped on an authority citation the record does not support.
§1/§6 attribute the drop to the SCOPE-CUT "to the upstream-isError arm plus suppression"; the ledger's verbatim owner message is "include the core advertised-schema failure path … prune the hot-reload handoff/tuple machinery", and the packet says "Acceptance is now AC1–AC4". Owner acceptance A1–A3 remains fully covered by R1/R2/R3, so this is provenance, not lost coverage. Fix: quote the narrowing statement in the ledger, or restore packet AC2 as a guard row.

[MEDIUM][verifiability] Revision-delta `priorRevision` is unresolvable and CR39 dispositions uncheckable.
§1 cites "the coordinator ledger's r39 artifact (path + sha256)"; the ledger (338 lines) ends at r37 — no r38/r39/r40 entry — and `execution-state.json` has `decisions: []` and no AC mapping (§6 claims the coordinator copies it). §7/§8 *are* byte-identical to spec-r39.md (verified). Fix: record r38–r40 outcomes, the r39 path/sha and the packet↔candidate mapping in the ledger/state.

[LOW] (a) AC1(g) needs `ToolSurfaceConfig.RetainedResults`, but `progressive_session_test.go:266` hardcodes `ToolSurfaceConfig{Model:…}` and §10 authorizes only "config+deps options" — name the RetainedResults plumbing in the writable scope. (b) §10 declares `env-…-r40`/`["T1"]`; canonical state binds `env-…-r36`/`["CR1","CT1","T1"]` (write set identical). (c) AD4 "copy … presence into a local" cannot yield "emits the SERVED descriptor's bytes as-is" — say "copy the value". (d) Anchor drift: `structuredReferenceForFrame` is at `bounded_delivery.go:164` (cited :163); `ToolSurfaceConfig` at `progressive_session_test.go:266` (cited :265); the barrier precedent is `session_exposure.go:104-109` (cited :92-97).

### Open Questions (low confidence)
[HIGH] Does the go-sdk `AddTool` accept a 101–128-byte name (AC1(c))? Not verifiable here — no module source and no shell/SDK access. Engineered fallback exists (blocked-with-seam).
[HIGH] Duplicate reachability in the AC harness depends on `requestExposureEpoch`; production sessions satisfy it, the seam fixture does not add a duplicate row.

### Positive Observations
- Prune fidelity confirmed: no `registeredTool`/tuple, `registryDelta` type change, handoff AC, `tools.go:316-337` special-casing, AC7(vii), or caller-enumeration claim; §6 mapping present and negative "no registryDelta change" phrasing.
- Served-name rule holds on live bytes: `descriptor.Name=spec.name` (`tool_metadata.go:26`), pin names via `publishedToolName` (`projection.go:312`), registration `pinnedToolHandler(descriptor.Name,…)` (`projection.go:1042`), `toolName != registeredName` guard (`tools.go:322`) ⇒ `servedName==toolName`; pin config admits 65–128-byte wires (`config.go:318-330`), so AC1(c) is constructible.
- AD4 gate is feasible: `union` is `map[string]*unionTool` carrying `target` (`projection.go:64,497-506`); a barrier-locked reader precedent exists.
- `isError` is genuinely in scope at all three resolver sites (:294/:373/:456 — exactly three call sites); `sameProjectedTool` (`projection.go:604`) ignores the new verdict fields, so no registration/compile break.
- Marker semantics tuple (`:504` escaped-length truncation) and every AC3 preservation suite exist at the cited anchors; §7/§8 byte-identity to r39 verified.

### Review Limits
No Go toolchain/shell; RED/GREEN not run (none claimed). Ledger inspected only as stored (ends r37). No language-server diagnostics available.

### Recommendation
REQUEST CHANGES