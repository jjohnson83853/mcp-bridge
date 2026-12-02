## Code Review Summary

Mode: specification, initial pass. Candidate `failure-path-structured-content-r24` (`spec-r24.md`, sha256 c3705a…164), reviewed against ticket A1–A3, ledger, refinement-r0, root-cause-r0 and live bytes.

**Files Reviewed:** 6 artifacts + 10 source/test files
**Total Issues:** 8

### By Severity
- CRITICAL: 0
- HIGH: 2
- MEDIUM: 3
- LOW: 3

### Issues
[CR24-01][HIGH][spec-conformance] Rejection paths keep the unfilled map. R1 (spec:17) and spec:87 ("dispatch failures; invalid args") require schema-valid S; design:70/:73 and T1:101 change only `direct_execution.go:82-84` and `tools.go:344`, leaving invalid-args returns (`direct_execution.go:39-57`) and `rejectPinnedCall` (`tools.go:412-415`) on `errorResultWithAttribution` (`error_attribution.go:47-81`), which never fills `result`. With the docker wrap fixture the caller-side validation error persists (root-cause r0 "Second defect"). Fix: route them through the contract-aware constructor (or narrow R1 with owner authority) and add an AC row. Confidence: HIGH

[CR24-02][HIGH][falsifiability] AC2's stated RED cannot fail. `union` is keyed by `descriptor.Name` (`projection.go:741,749,1042`) and read by `toolName` (`tools.go:325`), while `tools.go:318` rejects `toolName != registeredName` first, so `registration.descriptor.Name == toolName`: spec:73's override is identity, and the attribution map already carries every member (spec:44). AC2(a)/(b) are green pre-change except schema validity, which CR24-01 leaves false. Fix: delete the false RED and add a required-member RED. Confidence: HIGH

[CR24-03][MEDIUM][evidence] spec:42 (error arrives `isError:true`) and spec:43 (clients skip IsError validation) cannot both hold; spec:47 "both branches covered by R1" is false (R1 is failure-only). root-cause-r0 ranks the non-error wrapped-error chain #1 and lists the live branch unknown. Fix: capture env-5's raw result, or declare the non-error bounded-reference-loss class residual. Confidence: MEDIUM

[CR24-04][MEDIUM][disclosure] "two declared residuals" is inaccurate: AD4(1) (upstream-invalid member ⇒ r4 shape, spec:56/75) and AD4(3) (omission under shrunk ceilings, spec:56) are further classes absent from §1:9, R4:20, §8:120, AC2(d) and T1's runbook. Fix: enumerate them in the owner-facing record. Confidence: HIGH

[CR24-05][MEDIUM][avoidable cost] `outputSchemaContract` runs unconditionally (`direct_execution.go:94`); AD3 (spec:54) makes it resolve the schema, build and validate two candidates and fit-check, contradicting spec:67's failure-only cost claim. Success frames pay it. Fix: compute the verdict only when `upstream.IsError`. Confidence: HIGH

[CR24-06][LOW][verifiability] AC3's single function lives in `tool_metadata_test.go` (`package service`) but its describe_tool half needs `tools_test.go` (`package service_test`); cross-package helpers are impossible. Name the second function explicitly.

[CR24-07][LOW][falsifiability] AC3(iv)'s `blob` const is not declared required; AD3 fills only required members, so the predicted suppression cannot occur. Make `blob` required.

[CR24-08][LOW][anchors] spec:30 places `registration := coordinator.union[toolName]` in projection.go (it is `tools.go:325`); spec:36's exported `MaximalPreviewMetadata`/`MaximalTerminalMetadata` accessors do not exist (only unexported helpers).

### Positive Observations
Prune fidelity holds: no tuple/`registeredTool`, `registryDelta`/`unionTool` change, handoff AC, stale-handler special-casing, fallback row or caller-enumeration claim; T1 is single-task and its write set matches the design. AD5 is feasible (`describe_tool` and `projection.go:257` both have ServerID; the signature change breaks no out-of-envelope file). AC4's preservation set is genuinely non-error/unrepairable-contract, so it passes unmodified; AC1's RED is real.

### Open Questions
[LOW] jsonschema-go `x-fastmcp-wrap-result` tolerance is unverified; AC1(f) is the tripwire.
[LOW] AD3's duplicate-frame fit seed (spec:54) has no accessor; confirm byte-equality with `renderDuplicateReference`'s sizing metadata.

### Limits
Planning-only review: no shell, compile, test or LSP evidence; RED/GREEN are specified, not run.

### Recommendation
REQUEST CHANGES
