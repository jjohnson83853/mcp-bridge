# Continuation handoff — failure-path-structured-content (issue #183)

Updated: 2026-12-01. Status: BLOCKED after r23 (CodeReviewer REQUEST CHANGES; review budget 0).

## Canonical state
- Feature: `failure-path-structured-content`; revision r23.
- State: `.omp/plans/execution-state.json` (schema 2), status `blocked`: authorization null, reviews null.
- Spec: `.scratch/failure-path-structured-content/spec-r23.md`, sha256 `1e0c17a6db4e8d549649befd478dd168741d15d8eaff47bd4e349831266c4f1d`.
- Candidate: `failure-path-structured-content-r23` (CodeReviewer REQUEST CHANGES seq 167; H1 fallback rule + 3 MEDIUM).
- Envelope (r20): `.scratch/failure-path-structured-content/`, `.omp/artifacts/failure-path-structured-content`, `internal/{service,core,config,observe,catalog}`, docs, go.mod; writes include `internal/config/bounds.go` plus eight service files and two tests.
- Ledger: `.omp/artifacts/failure-path-structured-content/ledger.md`.

## Owner decisions recorded
- Targeted suppression of unrepairable `outputSchema` advertisements is authorized (A2), as a narrow exception to r9/#174.
- A1 amendment: full upstream body in `content[]`; `message` carries a 144-escaped-byte attributable prefix.

## Review accounting
- CodeReviewer units: 16/16 base budget + 1 authorized (r17 review). Nothing remains.
- Critic never dispatched (CodeReviewer blocking). No milestone authorization, no engineer.

## Open findings (r19 review)
1. HIGH: AC7(iii-b) expects `backend_unavailable` for the nil-binding rejection; the reachable path yields `unknown_tool` (`tools.go:332`). Change the assertion and keep the target-derived `tool_name`/validator checks.
2. MEDIUM: AC9(d)'s over-bound omission half is unconstructible (`publishedToolName` hashes non-conforming names). Pin only the inclusive-128 boundary, or define the helper's input domain.
3. LOW: `:311` should be `:312` (`var projected`).
4. LOW: widths 107/175/102 still appear in AD3/R3/section 7/T1 while AC9 pins only the seeds.
Closed in r19: CR18-01 handle analysis, CR18-03 contract fields, CR18-04 annotations.

## Next step if authorized
1. Planner micro-fix of the four items above → r20 (text only; no design change).
2. Persist, lint, bootstrap state r20, register, one CodeReviewer review.
3. If PASS: Critic; milestone authorization; engineer T1→T2/T3 RED/GREEN; integration (`gofmt`, `go vet ./...`, `go test ./...`, coverage); git-master push to main; verify delivery.
4. If blocked again: park; no automatic repeat.

## Harness notes
- Filed defect: `.omp/agent/.scratch/spec-lint-bind/issues/05-spec-lint-symbol-drift-false-positives-on-package-qualified-.md` (qualified Go symbol false `symbol-drift`; advisory only).
- The 17-round loop matches `harness-stability/issues/05-editorial-drift-review-loop.md`; no duplicate filed.
- `prepare-dispatch` exits nonzero while emitting the payload by design; covered by `gate-reliability/19`.
