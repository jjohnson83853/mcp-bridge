## Code Review Summary

Mode: specification; pass: repair (r31 of r30). Read: spec r31, ticket, ledger, r30 review, live `projection.go`, `tools.go`, `direct_execution.go`, `bounded_delivery.go`, `error_attribution.go`, `result_handle.go`, `tool_metadata.go`, `session_exposure.go`, `catalog/validate.go`, r4/r9/describe test fixtures. Issues: 3 MEDIUM, 2 LOW.

### CR30 closure
H1 closed: `internalErrorResult` named, `errorResultWithAttribution:47-81` untouched, AC1(h-β) the only S-less pin. H2 closed: 65–128 arithmetic matches `publishedToolName` (wire) vs `effectiveWireName` (`≤64`) bytes. M1/M2 closed: fit predicate is `measured+MaxUpstreamCodeBytes−codeWidth`; 24 at `bounded_delivery_test.go:32`. M3 closed. M4 mechanism closed (union keys `projection.go:312`/`:339`); oracle incomplete (M-2). M5 closed (copy sites `:497-513`, `:743-749`, `:751-753` exist; `:38` untouched). L1 closed. L2 partial (L-1).

### Issues
[MEDIUM][coverage-gap] Rows 1/3 have no oracle. R1 lists `direct_execution.go:39` and `:55-56` repaired; AC2 covers only rows 2,5,7,8a,10. Both states are constructible (`:39` via unresolvable stored input schema — `tools_test.go:48` schema is storable/publishable; `:55-56` via `directExecutionUpstream` failure, cf. `:453`). AC2's header also claims `:118-119` coverage no subtest provides. Fix: add AC2 (a-vi) `:39`, (a-vii) dispatch failure, and (a-viii) `:118-119` or drop the claim.

[MEDIUM][verifiability] Describe two-candidate fallback untested. AC3(vi-long) union key = `publishedToolName` = wire (first hit); (vi-hash) both candidates equal. Interest-lane 65–128 (union key = `effectiveWireName` hash, `publishedToolName` = wire) is the only case needing the second candidate; untested. Fix: AC3 subtest with the AC1(i) fixture asserting `output_schema` survives.

[MEDIUM][contract-gap] Floor `execution_state` has no carrier. AD3 template = `"not_started"`; §4.2 says renderers apply "frame's true `execution_state`"; contract gains only `repairable/schema/maxObject/wrapResult/propertyPath`, and `resultEntry` (`result_handle.go:39-58`) has none; AC1(h-α) asserts `"executed"`. Fix: name the source (`entry.reference` before drop, or add `executionState` to contract/entry).

[LOW][stale-anchor] CR30-L2 partial: `publishedToolName` is `tools.go:1233-1239` (not `:1232-1240`); `errorResult` `:82-84` (not `:83-85`); `duplicateResultPrefix` `:310` (not `:303`); `recordStructuredContentSubstitution` `:175`; `missingRequiredProperties` `:207`.

[LOW][contract-ambiguity] `internalErrorResult` "ONLY callers are the renderers" conflicts with §4.2's "maxObject floor/S-less applies on no-fit" at `:50-52`/`:118-119`, which have no fit decision.

### Open Questions
LOW: AD3 property-path tie-break still unspecified (carried).
LOW: AC3(iii) "candidate ALWAYS carries … wrap result" imprecise — `result` is authored only when required/wrap.

### Positive
Prune fidelity clean (terms appear only as rejected/pruned). Decisive anchors verified: `:304-305/:340/:354/:356/:412`, `:637/:643/:650/:654/:672/:693/:863`, `:312/:339`, `:518-524/:526`, `:32/:71`. Envelope: one task, 11 write paths, `pinnedToolHandler`/`callPinnedTool` signatures unchanged (benchmark callers unaffected). RED/GREEN specified, not run (honest).

### Review Limits
No shell/Git/LSP: sha256, spec-lint, assemble/verify-revision, RED/GREEN unrun.

### Recommendation
REQUEST CHANGES
