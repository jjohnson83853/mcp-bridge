## Code Review Summary

Mode: specification; pass: repair (r29 of r28). Read: candidate r29, ticket A1–A3, ledger (seq 172, +3 extension), refinement, root-cause, and live code at every cited anchor. Issues: 12.

### Issues

[CR29-H1][HIGH][contract-contradiction] Floor's delivered shape contradicts itself and re-creates #183.
File: spec §1(d), R1(b), AC1(h); `error_attribution.go:47-81`
Confidence: HIGH
Issue: the floor is specified as `errorResultWithAttribution(...)`, which ALWAYS sets `StructuredContent` (the r4 map), while §1(d)/R1(b)/AC1(h) require "no `structuredContent`". Omitting S yields the ticket's exact caller-side error; the r4 S is schema-invalid for the wrap fixture. AC1(h) cannot pass as written.
Fix: define one floor shape (new S-less result or the validated maxObject as S), assert exactly that, and disclose the consequence against A2.

[CR29-H2][HIGH][contract-gap] The "stored maxObject" has no storage and no delivery-side source.
File: AD3/AD4; §4 data contract; `projection.go:38,47,64`; `error_attribution.go` `realFailureObject` signature
Confidence: HIGH
Issue: only `repairableSchema bool` is added to the three types and the contract gains only `repairable`/`schema`. `realFailureObject` receives no maxObject or inputSchema, yet `property_path` (and therefore the validated variant) derives from the stored input schema. The fallback required by AD4/AC1(e)/AC2(a-iv) is not constructible.
Fix: name the exact stored fields (e.g., `maxObject map[string]any` or validated variants plus derived `propertyPath`) on the projection/union entry and contract, and state the delivery read.

[CR29-H3][HIGH][coverage-gap] AC2(c)'s mutations cannot produce the asserted envelope.
File: AC2(c); `session_exposure.go:63-90,104-125,146-173`; `tools.go:303-305`
Confidence: HIGH
Issue: a never-served name fails `isProjectedToolName`, bypasses the middleware, and hits no registered handler (JSON-RPC error). A name in the union with a missing/zero epoch is rejected by `admitExposureRequest` before `:305`. Only a direct `callPinnedTool` with a headerless request reaches `:305`; if that name is served, the r4 S (no `result`) violates the advertised schema, so residual (b)'s "nothing served" reason is false for that state.
Fix: name a constructible mutation; broaden/narrow residual (b) precisely; either repair the served-entry `:305` case or record it as an accepted, disclosed gap.

[CR29-H4][HIGH][verifiability] AC4's preservation set is not byte-unmodified.
File: AC4; `tool_metadata_test.go:173,177`; AD5
Confidence: HIGH
Issue: the named pin `tool_metadata_test.go:170-178` calls `sdkToolDescriptor("alpha__read", def)` at `:173`; AD5's new third argument forces an edit inside the pin AC4 claims "passes byte-unmodified" (an exception is declared, not owner-authorized). The packet's pinned list says unmodified.
Fix: keep a two-argument descriptor entry point for the pin (gated wrapper), or obtain an explicit owner-approved deviation and drop the unmodified claim.

[CR29-M1][MEDIUM][contract-contradiction] AD4 construction ownership is contradictory.
File: AD4 vs §4 items 2–3; `bounded_delivery.go:272,359,450`; `direct_execution.go:82-94`
Confidence: HIGH
Issue: AD4/§4 item 2 put construction in the delivery renderers; §4 item 3 puts it at `:82-84`. Renderers receive only `entry.reference`/`entry.contract` — no upstream text, served name, or execution_state — and the contract is built at `:94`, after `:82-84`.
Fix: assign one producer (direct_execution/`rejectPinnedCall`), state the renderers consume the committed reference and only convert on no-fit, and correct the ordering.

[CR29-M2][MEDIUM][coverage-gap] AC1(h)/AC2(a-iv) oracles are not deterministic.
File: AC1(h), AC2(a-iv)
Confidence: HIGH
Issue: "ceiling smaller than the maxObject's serialized length" does not imply `resultReferenceFits` fails (it measures the whole frame; the real object may be smaller). AC2(a-iv) expects the maxObject/fixed internal message although a text-bearing result would take the real-object path. Bridge-constructed "fixed message" strings are never named.
Fix: pin the exact ceiling and force the maxObject path (no upstream text); name the exact message per row; assert the real-object path separately.

[CR29-M3][MEDIUM][contract-gap] `describe_tool` gate resolution is unspecified and can break a pinned repairable case.
File: AD5; `tools.go:685-686`; `service_edge_test.go:790`; `tools.go:1210-1238`
Confidence: MEDIUM
Issue: describe resolves by wire name or public hash, while the union is keyed by `effectiveWireName`; a hash-alias describe (pinned) would miss the entry and fail-closed omit `output_schema` for a repairable tool, violating R2's keep rule.
Fix: specify the `effectiveWireName(binding.ServerID, binding.RawName)` lookup under the barrier (buffered) and its fallback; add the hash-alias subtest.

[CR29-M4][MEDIUM][type] Normative width invariant uses the wrong helper.
File: §4 width invariants; AD3 CR28-M3; `result_handle.go:518-538`
Confidence: HIGH
Issue: `len(escapedJSONRuneLength(message))` and "`escapedJSONRuneLength` is exactly 144" are type errors: that helper takes a rune; the string helper is `escapedJSONLength(string) uint64`.
Fix: use `escapedJSONLength(message) <= 144` and `escapedJSONLength(maximalFailureMessage) == 144`.

[CR29-L1][LOW][stale-anchor] `tools.go:318` is not the descriptor-key guard (actual `:336`); `:685-687`→`:685-686`; `bounded_delivery.go:24-28`→`24-27`, `:52-54`→`50-52`; `projection.go:38/47/64`→`37/43/61`.
Fix: correct the cited anchors.

[CR29-L2][LOW][deadweight] `unionTool.repairableSchema` duplicates the served descriptor's `OutputSchema` presence, creating two copy sources for one verdict.
Fix: use descriptor presence, or state the copy invariant.

[CR29-L3][LOW][accounting] "exactly the nine authorized edits (H1–H5, M1–M4, L1–L3)" lists twelve findings; residual (d) is a third residual carrying AC1(h)/a test versus the packet's two no-AC/no-test residuals.
Fix: reconcile the counts/residual inventory with the ledger before dispatch.

### Positive Observations
Prune fidelity holds: no tuple/`registeredTool`, `registryDelta.add` type change, handoff staging, stale-handler special-casing, fallback row, or caller-enumeration claim re-entered. AD5's passed-in single verdict and the served-name rule (AD3/AD4, AC1(i)) are correctly threaded; `pinnedToolHandler`/`callPinnedTool` signatures and `internal/config` are untouched; the envelope is one task with a minimal write set.

### Review Limits
No shell/Git/LSP: candidate sha256 and the packet digest were not recomputed, and `spec-lint`/`assemble-revision`/tests were not run (consistent with the declared unrun status). CR28-H1/H2/H4/H5/M1/M3/M4/L1/L3 textually close against live bytes; CR28-H3 and CR28-M2 do not (CR29-H1/H3).

### Recommendation
REQUEST CHANGES
