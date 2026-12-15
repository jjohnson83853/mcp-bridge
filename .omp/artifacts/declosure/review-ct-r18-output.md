### Verdict
REVISE

Spec ID: discovery-enrichment-closure
Revision: r18
Findings by ID: C7, C8

References below use `.omp/artifacts/declosure/spec-r18.md`.

**C7 — MAJOR; high confidence — pruning can delete targets of preserved references.**  
Design :106 says non-local refs remain untouched and “do not cause fallback”; :108 restricts retention roots to `#/$defs/<name>` and `#/definitions/<name>`, then mandates pruning everything unreachable under that rule.

Existing fixtures demonstrate the counterexample: `internal/catalog/schema_validation_test.go:172` references a local definition using its absolute same-resource URI; :175 uses an anchor. Neither reference matches the specified retention roots. The normalizer therefore preserves the reference but deletes its definition, presenting a dangling reference despite R11/AC20’s guarantee. Per-resource partitioning does not repair this omission.

**Minimal amendment:** extend reachability to supported URI/anchor references targeting embedded definitions, or require unchanged whole-schema fallback whenever safe retention cannot be established. Reconcile the “do not cause fallback” restriction. Add these existing fixture shapes to T3/AC20/AC22, checking presentation retains resolvable targets or returns original bytes.

This is a **new instance** of the DC-28/DC-41 no-dangling-reference class, adjacent to DC-47—not reopening C5’s incorrect root-resolution finding. Earlier-miss reason is unknown.

**C8 — MINOR; high confidence — DC-48 remains open.**  
Status :204 still introduces its historical-mention list exhaustively (“mentions remaining … are”), although :134, :301, :308 and :326 contain additional mentions. This retains **DC-48 / CR18-1 / CR17-3**, not a new behavioral defect. Replace the introduction with “Historical revision mentions include (not exhaustively)”.

**Verified closures**
- DC-46: current filename/read-effect identity agrees across requirements, both projections, envelope and evidence.
- DC-47: top-level-only pruning wording is replaced by per-resource pruning; broader correctness remains limited by C7.
- Earlier C1–C6 repairs are present: owner-confirmed conditional precedence, both publication methods serialized, injected-store wiring, startup distinctions, nested-resource resolution/fallback and post-rename uncertain-commit handling.
- DC-38/DC-43–45 reason, operation, severity and copy-budget distinctions remain aligned.

**Coverage/limits:** Reviewed ticket correspondence, R→AC→T, W09E counterexamples, observability exceptions and rollback; independently inspected ranking, embedding, dispatch and storage seams. No dependency additions are proposed; manifest changes are prohibited. No commands/tests ran and supplied hashes were not recomputed.

T3/T4 cannot establish AC20 under the current pruning contract. Amend and obtain candidate-bound reviews again. No approval or gate records were changed.