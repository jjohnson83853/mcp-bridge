### Verdict
REVISE

Spec ID: search-readonly-hint-r25
Revision: r1
Findings by ID: C1 (ADOPT-ENVELOPE-RECEIPTS reopened)

**C1 — MAJOR · HIGH confidence — prose duplication does not repair canonical write paths.**

- Candidate `.omp/artifacts/search-readonly-hint-r24-spec-r1.md:84` adds six literal receipt paths. However, the retained prior already enumerates those same six literal paths in its envelope at `.omp/artifacts/issue166/spec-r1-r1-retained-7f9f0105.md:84`. Therefore “paths were not named literally” does not explain the observed omission.
- The actual adoption writer preserves `liveState.envelope` and changes only `allowedTaskIds`; it does not derive `writePaths` from the amended prose: `/home/opencode/.omp/agent/workflow-policy/execution-revision-adoption.mjs:1538-1542`.
- Canonical `.omp/plans/execution-state.json:107-135` still excludes all six receipts, while T1/T2 explicitly declare theirs at `:228,254`.
- Completion checks declared effects against actual envelope roots and returns `E_PATH_ESCAPE` when containment fails: `/home/opencode/.omp/agent/workflow-policy/execution-completion.mjs:141-168`.

**Consequence:** adopting this envelope-only sentence leaves the reported completion failure reachable. The failed invariant remains **every task effect must be contained within the canonical envelope**, not merely mentioned in specification prose.

**Minimal amendment:** replace the claimed derivation-based closure with an explicit, authorized canonical-envelope reconciliation through the sanctioned amendment mechanism. Reconcile the complete existing projection union—not only receipts—and provide evidence that the resulting canonical roots contain each declared task effect. Preserve requirements, acceptance criteria and task ownership. Do not treat this review as mutation authorization.

**Coverage / limits:** independently verified the new sentence, prior literal enumeration, projection-to-state mismatch and adoption/completion consumers. Requirements, observability (§7), acceptance and rollback receive no amendment in this repair; their existing obligations remain intact. No new dependency is introduced. No commands, mutations or runtime completion checks were executed.

**Closure disposition:** ADOPT-ENVELOPE-RECEIPTS is **not verified closed**. This reopens the same finding, not a new class. The newly inspected adoption writer contradicts the repair premise; why that premise escaped the earlier review is unknown. Any approval asserting this repair resolves completion-path containment must be reconsidered. User checkpoints remain authoritative.