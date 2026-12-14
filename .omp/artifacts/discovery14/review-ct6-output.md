### Verdict
PASS

Spec ID: discovery-enrichment-01
Revision: r6
Findings by ID: C2, C3

Candidate: `discovery-enrichment-r6`
Source: `.omp/artifacts/discovery-enrichment-r6-spec-r6.md` (“candidate” below).

**Verified repairs**
- **CT-C1 CLOSED:** candidate `:104` requires valid YAML → `Parse` → `Command`, both successful, with `settings.Search.IndexedTextMaxChars == 1024`. T2 owns this assertion and RED/GREEN (`:50`). Omitting the optional-reader invocation leaves zero and fails the oracle. Independently checked `internal/config/command.go:86-245`; this covers the previously bypassed production mapping.
- **CT-C2 target distinction verified:** candidate `:204` now separates T3-only rollback retaining v2 from complete pre-change rollback restoring v1. Its re-embedding claim remains overbroad as noted below.

**C2 — MINOR, HIGH confidence: rollback recovery remains overstated.**
- Anchor: candidate `:204`; related CodeReviewer finding `CR-R6-01`.
- T3-only rollback restores default-budget row/snapshot hashing while T2 retains configured-budget embedding. Where truncation differs, `mergeVectors` rejects mismatched hashes (`internal/service/embedding.go:60-82`).
- Consequence: affected tools remain vectorless; recovery is not guaranteed merely by refreshing. No incorrect vectors are served.
- Amendment: qualify “re-embeds at v2” with the budget-mismatch limitation and require restoring the effective default budget for this rollback.
- This retains C2’s rollback-truth invariant, rather than introducing a new finding ID; the problematic recovery claim is in the changed release text.

**C3 — MINOR, HIGH confidence: one offered test location is unsuitable.**
- Anchor: candidate `:50`; related `CR-R6-02`.
- `internal/config/config_test.go:1` uses `package config_test`, which cannot call unexported `readOptionalSetting`. `bounds_edge_test.go:1` uses `package config` and can.
- Amendment: pin the combined oracle to `bounds_edge_test.go`, or split public integration assertions from internal-reader assertions. The already-permitted internal-package location makes execution feasible.

**Coverage and limits**
- Inspected all four changed regions in `discovery14/review-scope-r6.json`, both supplied dispositions, repair ledger, current `review-cr6-packet.json`, and prior Critic findings.
- Ticket AC-1–AC-11 remain retained and mapped through R1–R8 to T1–T3. Required sections, CR1/CT1, task dependencies, deterministic oracles, negative/integration cases, and ticket-01 scope remain intact.
- Independently checked shared-budget/hash consequences, invalidation (`storage/reconcile.go:146-151`), descriptor projection, and section 7’s proportionate observability exceptions. No new third-party packages are proposed.
- No commands, tests, mutations, or runtime verification performed. No blocking correctness or acceptance defect found; minor findings do not invalidate tasks or approvals.

Technical PASS only; user checkpoints still govern execution.