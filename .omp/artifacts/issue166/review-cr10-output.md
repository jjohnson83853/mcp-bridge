## Code Review Summary

**Mode:** specification, repair pass. **Candidate:** search-readonly-hint-r31 r1; reviewed content = assembled `.omp/artifacts/search-readonly-hint-r30-spec-r1.md` (r31 adoption input), prior `b66e23eb`.
**Files Reviewed:** 14
**Total Issues:** 2

### By Severity
- CRITICAL: 0 / HIGH: 0 / MEDIUM: 0 / LOW: 2

### Closure — T4-AC10-ENVELOPE-GO: CLOSED
- **T4 effects gain envelope.go only:** prior spec-r1-r1-retained-b66e23eb.md:74 (21 paths) vs assembled:74 (22), `envelope.go` inserted after `log.go`, all else byte-identical. VERIFIED.
- **Reconciliation 16→17:** prior :84 vs assembled :84; `internal/observe/envelope.go` appended. Live canonical `.omp/plans/execution-state.json:106-149` still lacks it pending amendment; `.omp/artifacts/issue166/envelope-amendment-r30.json:44` carries it. VERIFIED.
- **One-line switch named in T4 prose:** assembled :46 and :85. VERIFIED.
- **Necessity at HEAD:** `internal/observe/envelope.go:107-140` `runtimeErrorInfo` has no `invalid_filter` (usage clause :114); `RuntimeErrorInfo` :96-105 collapses to `unknown`; `validErrorInfo` :144-149 rejects hand-built infos; `buildEnvelope` :183-185 emits `error` only from `Entry.Error`; `internal/service/tools.go:1342-1370` passes `RuntimeErrorInfo(reason)` (`invalid_filter` at :1104) ⇒ `error.code=unknown`. `internal/service/list_catalog_test.go:511-515` documents this collapse and skips the code check. AC10/requirements text unchanged. VERIFIED.
- Not verified: sha256 recomputation (no hashing/shell tool).

### Issues
**[LOW][ac-not-falsifiable] AC10 RED omits the nested-code failure; live exemption survives**
File: `.omp/artifacts/search-readonly-hint-r30-spec-r1.md:46`; `internal/service/list_catalog_test.go:511-515`
ID: R31-AC10-RED-1
Confidence: HIGH
Issue: T4's AC10 RED names only `operationVocabulary` absence and the missing log-capture case. The `invalid_filter` nested-code collapse is not a named RED, and HEAD's log-capture test special-cases `invalid_filter` with `continue`, so it passes without the new seam; AC10's "closed codes" stays unproven at GREEN if that branch survives.
Fix: add to T4 RED/implementation prose: unknown-server case must assert `error.code == "invalid_filter"` and the unknown-collapse exemption is deleted.

**[LOW][stale-citation] Switch anchor imprecise for bounded dispatch**
File: `internal/observe/envelope.go:114`
ID: R31-ENVELOPE-ANCHOR-1
Confidence: HIGH
Issue: Prose says "`RuntimeErrorInfo` switch addition"; the switch is unexported `runtimeErrorInfo` (:107-140) and the minimal edit is appending `invalid_filter` to the existing usage clause at :114, not a new arm.
Fix: cite `internal/observe/envelope.go:114` and say "append to the existing usage case clause".

### Positive Observations
- Minimal, correctly scoped repair (tasks+envelope only; no AC/requirement edits, no effect contaminated outside `envelope.go`).
- Diagnosis is evidence-accurate; alternative routes (`reasonVocabulary`, hand-built `ErrorInfo`) are explicitly closed off.

### Pre-existing (not change-introduced)
`docs/logging-contract.md:379` mapping table already omits `insufficient_scope`, `upstream_unavailable`, `refresh_failed`, `client_missing`, `pin_rejected`, `discovery_failed` relative to envelope.go at HEAD; adding `invalid_filter` introduces no new class of drift, so no docs task is owed.

### Verification Limits
- Read-only toolset lacks shell/hashing: prior/unchanged-section sha256 values in `delta-r30-completed.json` and `review-scope-r30.json` were not recomputed; structural comparison used.
- No tests run (reviewer lane; Go toolchain not granted).

### Recommendation
APPROVE