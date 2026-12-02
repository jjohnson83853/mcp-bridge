## Code Review Summary

**Mode:** specification, initial pass for r37 (r36-finding closure verified). **Candidate:** `failure-path-structured-content-r37`. **Files reviewed:** 16 (spec, ticket, ledger/refinement, r36 review, 11 live source/test files).
**Total Issues:** 7 (CRITICAL 0, HIGH 1, MEDIUM 4, LOW 2)

### Issues

[HIGH][feasibility] AC1 seam cannot publish the supplied schemas/names
File: `spec-r37.md` §4 "Test seam"; `progressive_session_test.go:258` (`newProgressiveSessionHarness`, no deps param, outside write set); `progressive_projection_test.go:67` (fixed `Discover`, no `OutputSchema`); `progressive_direct_execution_test.go:61`
ID: CR37-H1 · Confidence: HIGH
Issue: The seam takes only schemas/upstream, but the harness hardcodes `progressiveTestDeps` before `Published`. "Discover overridden" after publication never reaches `projected.binding.Def.OutputSchema`, so `repairable=false` and AC1(a)/(b) take the r4 arm; AC1(c)'s 65–128-byte pinned name is inexpressible (config pins `old`). T1 GREEN cannot pass as written.
Fix: specify reload+`surface.Published` with schema-bearing `ReloadDeps` before tools/list, add `serverID/rawName` params, and assert the served descriptor carries the schema pre-call.

[MEDIUM][falsifiability] Suppressed-tool delivery arm unoracled
File: AD3 "Non-repairable ⇒ r4"; AC3; `progressive_direct_execution_test.go:704`
ID: CR37-M1 · Confidence: HIGH
Issue: AC1 covers repairable only; AC3's r4 suite uses tools with no schema. R3(a)'s "without a repairable advertised schema" (suppressed) class is never invoked, so a body-dropping/S-less regression there passes.
Fix: add AC1(d): pinned unrepairable schema (required `detail`), direct call, assert r4 envelope + full body.

[MEDIUM][falsifiability] Real-object const/`property_path` fills unpinned
File: AD3; AC2(iv); AC1(a)/(b)
ID: CR37-M2 · Confidence: HIGH
Issue: AC2(iv) validates only the publication maxObject; AC1(b) forces the maxObject fallback. AD3's real-object const fill has no oracle.
Fix: add a row requiring `accepted:{const:"new"}` (and `property_path`) delivered via the validated real object.

[MEDIUM][contract] `executionState` provenance is impossible at `tools.go:356`
File: §4 item 6; AD3; `tools.go:356`; `direct_execution.go:44`
ID: CR37-M3 · Confidence: HIGH
Issue: dispatch occurs after construction, so no frame exists at `:356`; "set by this producer at construction from the frame" cannot be implemented. Item 6 also says `schema` comes "from the stored verdict", but AD2 returns only `(maxObject, wrapResult, repairable)`.
Fix: state a construction-time literal (`"executed"`, or pass the carrier from `upstream` at delivery) and name `contract.schema = binding.Def.OutputSchema`.

[MEDIUM][falsifiability/anchor] AC2(vii) catalog-only fallback oracle does not exist
File: AC2(vii); `service_edge_test.go:418-434,759`; `tools_test.go:975-1001`
ID: CR37-M4 · Confidence: HIGH
Issue: both cited tests pin `alpha/read`, so a union entry exists; `:1001` is a search-payload assertion. No test exercises "no union entry ⇒ forward `binding.Def.OutputSchema`"; a fail-closed implementation passes.
Fix: add an unpinned describe case carrying an `outputSchema` and assert presence.

[LOW][anchor] `projection.go:307` is actually `:312` (two occurrences).
ID: CR37-L1 · Confidence: HIGH

[LOW][intake] Packet says AC1–AC4; candidate reconciles to AC1–AC3; envelope id still `...-r36`. Align ids in canonical state (no oracle is dropped).
ID: CR37-L2 · Confidence: HIGH

### Open Questions (low-confidence, non-blocking)
- Residual (c) keeps A2 violated for over-ceiling frames; ledger records the strict "every failure emits schema-valid S" default. Confirm owner acknowledgement.
- AD1's shallow copy is safe only for scalar consts; `const` may be an object/array.
- Verdict recomputed per projection build (per owner/generation), no caching; cost unmeasured.
- Describe gate: whether it emits `binding.Def.OutputSchema` or the served descriptor's bytes during handoff is unstated.

### Positive Observations
- Prune fidelity clean: no tuple/`registeredTool`, `registryDelta` type change, handoff AC, stale-handler special-case, fallback row, or caller enumeration.
- CR36-H1 closed: `progressive_projection_test.go:147,342,522` const-required fixtures validate under AD1 (no `additionalProperties:false`).
- CR36-H2 closed: `unionTool.target` populated (`projection.go:746`); one descriptor pointer (`:743,751`).
- CR36-M1/M2/M4, L1/L2/L4 addressed; anchors `:34/:39/:47/:56/:61/:83/:94`, `bounded_delivery.go:24,34,200`, `tools.go:356,555,685` verified exact.

### Review limits
Read-only; no shell/Git/LSP/tests, so sha256/diff and RED/GREEN are unverified by me. External SDK `omitempty` on `Tool.OutputSchema` not inspected.

### Recommendation
REQUEST CHANGES