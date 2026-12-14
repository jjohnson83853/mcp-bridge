## Code Review Summary

**Mode:** Specification — **pass:** repair (bounded to CT1-C1 closure + repair delta)
**Candidate:** `search-readonly-hint-r23`, revision r1 (assembled file `.omp/artifacts/search-readonly-hint-r22-spec-r1.md`, sha256 `7f9f0105…d35ba` per `review-scope-r22.json`; prior `.omp/artifacts/issue166/spec-r1-r1-retained-4298067a.md`, sha256 `4298067a…`). Author planner.
**Reviewed inputs:** prior spec, assembled candidate (§2–§7), `delta-r22-completed.json` (CT1-C1 accepted, 4 replacement claims), `review-ct1-output.md`, `review-scope-r22.json` (changed: tasks/envelope/acceptance/observability), `repair-request-r22.json`. Independently checked HEAD seams: `internal/observe/httpdiagnostics.go:660-667`, `internal/observe/metrics.go:51-63,300-306`, `internal/observe/metrics_test.go:14-24,153`, `internal/observe/log.go:95-113,408`, `internal/observe/log_test.go:563-573`, `internal/service/inbound.go:1484-1519`, `internal/service/tools_test.go:305-358`, `docs/logging-contract.md:699-716`.

**Files Reviewed:** 10
**Total Issues:** 3 (all LOW, pre-existing/editorial)

### By Severity
- CRITICAL: 0
- HIGH: 0
- MEDIUM: 0
- LOW: 3

### CT1-C1 closure evidence (accepted, verified)
- **Local Prometheus exposition assertion tied to AC10/T4** — `spec:103` now asserts `RecordRequest("tools_call","success")` accepted with literal `bridge_requests_total{operation="tools_call",outcome="success",server="_bridge"} 1`, `RecordRequest("list_catalog","success")` refused, no new family/`operation="list_catalog"` series. Seam exists and behaves as claimed: `metrics.go:51-63` (closed `requestOperations`, no `list_catalog`), `metrics.go:300-306` (unknown op refused), `metrics_test.go:14-24` (`exposition`), `:153` (`TestInboundRequestsUseTheAggregateLabel`), `inbound.go:1493-1515` (`tools/call`→`tools_call`). Not contradicted by `R6`'s "metric vocabulary" phrase because the metric label is method-level (see OQ-1).
- **Log-emission assertion with named seams** — `spec:103` requires an exact-one info `mcp_complete`/`list_catalog` plus warn closed codes in the new `list_catalog_test.go`, and extends `TestLogLabelEnumeration` at the verified pin (`log_test.go:563-573`). Vocabulary necessity is real: `log.go:113` replaces out-of-vocabulary operations with `log_vocabulary_violation`, so adding `list_catalog` at `httpdiagnostics.go:660-667` is sufficient/needed; capture oracle exists as a pattern (`tools_test.go:305-358`).
- **Deployment-delivery exception with reason+consequence** — `spec:132` present and accurate: `docs/logging-contract.md:711-713` states the shipping pipeline is repo-external and local proof covers emitted lines/stream selection only; consequence (operationally invisible if collectors drop the op) is stated.
- **§7 stale T5 vocabulary assignment removed** — `spec:132` ends "Vocabulary tests are T4-owned; T5 owns `README.md` + receipt only and performs no vocabulary-test work," consistent with `T5` effects (`spec:75`) and AC12.
- **Envelope union = projection union** — `spec:84` binds authorization to the per-task effect union; T4's new test files (`internal/service/list_catalog_test.go`, `internal/observe/log_test.go`, `internal/observe/metrics_test.go`, `internal/observe/httpdiagnostics.go`) are all in T4 effects (`spec:74`). No projection path is unrepresented, and no envelope path is outside the projection.
- **Projection `requires:[]`/`evidenceIds:[]` intact** — all 8 tasks (`spec:61-76`) keep both empty; AC10 remains `method:"test"`, `ownerTaskIds:["T4"]`.

### Issues

[LOW][stale-anchor] §3 cites a drifted operation-vocabulary anchor inconsistent with §6/§7/AC10
File: `.omp/artifacts/search-readonly-hint-r22-spec-r1.md:124` (vs HEAD `internal/observe/httpdiagnostics.go:660-667`)
ID: CR-r23-L1
Confidence: HIGH
Issue: §3 says `operation vocabulary (internal/observe/httpdiagnostics.go:663-670)`; the changed clauses and HEAD both place the var at 660-667. Unchanged-section text, no behavioral consequence (anchors are advisory here), but a downstream verifier could cite the wrong range.
Fix: Update §3 to `:660-667` on the next edit; no new round needed for this alone.

[LOW][stale-vocabulary-owner] Critic section still says builtin-enumeration sites are "named in T5"
File: `.omp/artifacts/search-readonly-hint-r22-spec-r1.md:142`
ID: CR-r23-L2
Confidence: HIGH
Issue: The unchanged critic-prose line "(6) Sixth-builtin blast radius: any builtin enumeration site not named in T5…" predates the T3/T4 ownership rewrite. §7's normative T5 assignment is correctly corrected; this line is historical attack notes, so no execution authority conflict, but it reads as stale ownership.
Fix: When §(critic) is next touched, reword "named in T5" to "named in T4/T3" for consistency.

[LOW][requirement-wording] R6's "log/metric operation vocabularies" vs the repaired metric behavior
File: `.omp/artifacts/search-readonly-hint-r22-spec-r1.md:11` (against `:103`, `:132`)
ID: CR-r23-L3
Confidence: MEDIUM
Issue: R6 (unchanged) says `list_catalog` "joins the bounded log/metric operation vocabularies," while repaired AC10/§7 correctly pin that the metric label stays `tools_call` and `list_catalog` is never a metric operation. The operative acceptance is unambiguous and matches code; only the requirement phrase can be misread as requiring a `list_catalog` metric series.
Fix: Reword R6 to "joins the bounded log operation vocabulary and passes through the existing method-level metric pipeline" during a future requirements amendment.

### Open Questions (low-confidence findings — surfaced, not blocking)
[LOW] None remaining; CR-r23-L3 is a wording risk, adjudicated above at MEDIUM confidence.

### Positive Observations
- C1 was closed by binding each demanded verification to a concrete AC/T4 oracle and naming both existing seams; the metrics assertion pins a real refusal (`list_catalog` not in `requestOperations`) instead of a vacuous "works" check, and the necessity of the log-vocabulary entry is proven by `log.go:113`.
- The deployment exception states both reason and consequence (per `docs/logging-contract.md:711-713`) rather than claiming unproven collector delivery.
- T4/T5 ownership is consistent across tasks prose, projection, envelope, AC12 and §7; envelope explicitly disclaims `metrics.go`/`log.go` edits, keeping AC10 a test-only addition.

### Review limits
Read-only static specification review. No shell/hash or Go execution was available, so sha256 identity relies on the bound `review-scope-r22.json`/dispatch hashes plus content comparison; no tests were run (none are expected at specification stage). Candidate content was read via bounded ranges of the assembled file, not re-inspected wholesale.

### Recommendation
APPROVE