### Verdict
PASS

Spec ID: search-readonly-hint-r31
Revision: r1
Findings by ID: none

**T4-AC10-ENVELOPE-GO closure independently verified.**

Candidate: `.omp/artifacts/search-readonly-hint-r30-spec-r1.md`, bound to r31 by `.omp/artifacts/issue166/candidate-request-r31.json:9-11`.

- **Necessary:** Admission logging calls `observe.RuntimeErrorInfo(reason)` (`internal/service/tools.go:1342-1364`). The classifier lacks `invalid_filter`, so it becomes `unknown`; hand-built classifications fail validation (`internal/observe/envelope.go:96-149`). Updating `reasonVocabulary` alone cannot satisfy AC10.
- **Minimal:** Adding `invalid_filter` to the existing usage clause (`internal/observe/envelope.go:114-116`) preserves bounded classification, remediation and serialization. No new state, concurrency mechanism, dependency or sensitive payload is introduced.
- **Scoped:** Compared candidate and retained prior at `:46,74,84-85`: T4 gains only `internal/observe/envelope.go`; reconciliation grows 16→17 paths; implementation prose names the classification repair. R/AC identifiers, dependencies and acceptance obligations remain unchanged.
- **Traceable:** R6→AC10→T4 remains explicit (`candidate:11,64,74,104`). Section 7 retains local log/exposition verification and justified deployment-delivery exceptions (`:133`); rollback remains unchanged (`:138`).

**Implementation acceptance warning:** `internal/service/list_catalog_test.go:512-520` currently bypasses the `invalid_filter` code assertion. That test is not AC10 proof. T4’s required closed-code assertion (`candidate:46,104`) entails removing this exemption, observing RED for `error.code=invalid_filter`, then GREEN after the classifier repair.

**Authority:** The live canonical write envelope still excludes `envelope.go` (`.omp/plans/execution-state.json:106-149`). The proposed amendment includes it (`.omp/artifacts/issue166/envelope-amendment-r30.json:51`). PASS does not authorize that widening; T4 dispatch requires the applicable authorized amendment.

**Coverage/limits:** Reviewed both changed sections and the supplied finding disposition; reopened acceptance, observability and rollback to verify the closed-code invariant and repair consequences. Reused bound prior-review coverage. Static read-only review; no tests, hash recomputation or runtime verification. No additional tasks or approvals invalidated. PASS is technical only; owner checkpoints remain binding.