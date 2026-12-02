## Code Review Summary
Mode: specification, Stage 1 (initial); candidate `failure-path-structured-content-r27`, r27. Reviewed 18 files: spec packet plus `direct_execution.go`, `bounded_delivery.go`, `tools.go`, `projection.go`, `tool_metadata.go`, `config/bounds.go`, `config/config.go`, and 6 test files. Issues: 10 — HIGH 4, MEDIUM 4, LOW 2; no CRITICAL.

### HIGH
**CR27-01 [infeasibility][HIGH]** Bounds source is absent at the advertisement site. AD3/AD5 route the verdict through `config.Parse`, but `config.Parse(data,path)` (`config.go:115`) parses a document; `prepareProjectionWithBuiltinTools` (`projection.go:232→:257`) holds no config, and `RetainedResults` lives on `ToolSurface` (`tools.go:42`). Threading bounds alters `prepareProjection*` callers (`session_exposure.go:218`, `progressive_projection_test.go:509`), beyond "projection.go:257 only". Fix: pass bounds/verdict into `sdkToolDescriptor` (widen the envelope) or compute where cfg exists and carry it on `projectionToolSpec`.

**CR27-02 [wrong-oracle][HIGH]** maxObject membership contradicts R2/AC3 and the `progressive_projection_test.go:147,252-255` pin. AD3 adds `result` only if required/wrap and `property_path` only if admitted; R1(e) forbids other authored members. A required non-attribution member (const `accepted`) is absent → invalid → suppressed, yet R2/AC3(v) require it advertised unmodified. AC3(iii) suppression presumes the candidate carries property_path/result; AC3(iv) fails validation, not fit. Fix: specify complete fill (six + result + property_path + required members with determinable const), align AC3(iii)-(v).

**CR27-03 [contract-violation][HIGH]** No verdict carrier. AD6 limits the verdict constructor to publication/describe; §4.4/T1 require every failure site and the `:93-102` block to carry repairable/schema plus the maxObject fallback; the contract gains only repairable/schema and AD5 allows no cache. Per-delivery recomputation contradicts AD6's cost claim. Fix: store the publication verdict on projectedTool/binding and copy it into the contract, or explicitly authorize recomputation.

**CR27-04 [wrong-oracle][HIGH]** AC2(a)/(a-ii)/(a-iv) assert execution_state `not_started`/`unknown` while relying on the maxObject fallback, whose execution_state is fixed `"executed"`. With required `result` and no upstream text, the real object fails validation → fallback → executed. Fix: deterministic `result` fill for bridge-constructed failures, or change the ACs.

### MEDIUM
**CR27-05 [coverage-gap][HIGH]** Row 8b/T1 claim pinned-path input-schema rejections at `tools.go:354`; that switch emits only backend_unavailable/catalog_changed/unknown_tool (invalid_arguments live at `direct_execution.go:39/:47`). Fix: drop 8b or remap.
**CR27-06 [coverage-gap][HIGH]** No oracle exercises configured-bounds fit: AC3(iv)'s blob-const maxObject fails validation first, so W09E's fit claim is unsupported. Fix: add a fit-only oracle (validating maxObject over a small PreviewCeilingBytes) plus a just-fits control.
**CR27-07 [contract-violation][MEDIUM]** AD6 gates `:52`/`:119` on `len(contract.schema)>0`; schema bytes also exist for unrepairable tools, contradicting R3(a)'s byte-for-byte r4 rule, while success-origin frames force repairable=false yet AC2(a-iv) requires repair. Fix: gate on an explicit frame verdict.
**CR27-08 [wrong-oracle][MEDIUM]** AC2(a)'s served-name assertion is satisfiable only by the real object; `maximalFailureObject` has no servedName input. Fix: thread servedName/attribution into it.

### LOW
**CR27-09 [anchor][HIGH]** `rejectPinnedCall` is `tools.go:412`, not `:413-416`; the ":318 guard" is `tools.go:318`, not projection.go; row 6's ":314-337 unchanged" overlaps arms row 8a declares repaired; AC4's `:704-790` omits the final admission subtest.
**CR27-10 [contract][MEDIUM]** AC1(a) equates `message` with the upstream body while calling it a bounded prefix; state equality only under the cap.

### Positive
Prune fidelity is clean (no tuple/registeredTool, registryDelta change, handoff AC, stale-handler special-casing, fallback rows, or caller enumeration); `pinnedToolHandler`/`callPinnedTool` are untouched; one task T1 owns AC1-AC4; AD2's one-code rule and the CR26-M6 `content[]` channel are concrete; verification honesty is explicit (RED/GREEN unrun).

### Open question
Residual (d) vs the dispatch's "two residuals": ledger r25 records an owner strict-default acknowledgement; confirm. [Confidence LOW]

### Review limits
No shell: supplied sha256 digests unverified; spec-lint and RED/GREEN unrun by this pass; `x-` keyword tolerance remains [INFERENCE] with AC1(g) as the tripwire.

### Recommendation
REQUEST CHANGES
