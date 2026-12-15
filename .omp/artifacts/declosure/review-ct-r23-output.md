### Verdict
REVISE

Spec ID: discovery-enrichment-closure
Revision: r23
Findings by ID: C11

**C11 — MAJOR; high confidence — DC-55 only partially closes delivery verification.**

**Anchors:** `spec-r23.md:70,120,230` treats the warn startup smoke as AC21 ingestion evidence on the “identical Logger->collector->Loki path.” However, `internal/observe/log.go:214-229` routes warn/error to **stderr**, and debug—including `schema_normalization_fallback`—to **stdout**. The collector pipeline is outside the repository (`docs/logging-contract.md:705-713`).

**Failure consequence:** a collector shipping stderr while dropping stdout—or filtering debug—passes the specified startup ingestion smoke and every emission test while losing all schema-fallback records. Total collector outage fails the smoke as intended; selective loss remains undetected. Sharing a Logger does not establish identical delivery paths.

**Minimal amendment:** bind T4/AC21 to bounded ingestion evidence for the stdout/debug lane, using a deterministic fallback fixture or equivalent admitted debug record through the existing Logger and collector. Require its absence to fail AC21 runtime evidence. Alternatively, supply candidate-bound evidence proving both stream collection and debug admission before relying on shared-path verification. No new stack or permanent endpoint is needed.

This **reopens C11/DC-55’s delivery invariant**, rather than introducing a new finding ID. Decisive additional evidence is the severity-dependent stream routing; the earlier miss’s reason is unknown.

**Verified closures and retained invariants**
- DC-55 now correctly distinguishes emission from ingestion, assigns T4 ownership, and makes an absent startup record fail AC11 runtime evidence. Timestamp/environment/version and retention exceptions each state reasons and consequences (`:209-220`).
- DC-54 retains acked/uncertain separation and deterministic suppression/reconciliation oracles (`:41,68,110`); rename-before-directory-sync independently confirmed in `internal/storage/store.go:253-277`.
- DC-49/DC-52 retain resource-qualified transitive retention-or-original fallback (`:49,119`), checked against `internal/catalog/schema_validation_test.go:172-176`.
- Owner C1 remains limited to gh18 AC3/AC4; ticket correspondence, R→AC→T ownership, serialized dependencies, negative oracles and rollback were reviewed. No new third-party dependency is proposed.

**Coverage/limits:** Static specification review using the r23 repair artifact and candidate-bound CodeReviewer evidence, not its verdict as closure proof. No runtime checks ran or hashes were recomputed. AC21/T4 ingestion acceptance remains incomplete; no gate records or approvals were altered. Renew affected candidate-bound reviews after repair. If the substantive disagreement persists, escalate to configured non-OpenAI `spec_critic_escalated`. User checkpoints still govern execution.