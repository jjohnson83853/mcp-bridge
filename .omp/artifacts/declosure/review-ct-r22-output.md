### Verdict
REVISE

Spec ID: discovery-enrichment-closure
Revision: r22
Findings by ID: C11

**C11 — MAJOR; high confidence — Observability coverage overclaims delivery and omits required contracts.**

Sources: `.omp/artifacts/declosure/spec-r22.md:279-306`; `internal/observe/envelope.go:152-198`; `skill://observability-contract`.

Section 7 claims log delivery is verified by logger tests and assertions capturing emitted records. These prove application emission, not collector ingestion into Loki. Collector failure can therefore hide transition-storage degradation while every specified assertion passes.

Additionally, section 7 neither defines Loki retention nor provides an exception. It relies on the existing envelope without addressing required UTC timestamp, environment and version fields; the inspected envelope builder supplies none. Collector enrichment could satisfy these requirements, but it is not specified or evidenced. The dashboard/alert exception does not cover these gaps.

**Minimal amendment:** distinguish emission from ingestion. Bind proportionate delivery/enrichment verification to AC11/AC21 and their owning tasks, and state the existing retention policy; alternatively document explicit, justified exceptions with operational consequences for each unavailable requirement. Reuse existing infrastructure—no new stack or unrelated logger overhaul is requested.

This is a newly identified observability-contract gap, **not reopening C10/DC-54**. Earlier-miss reason is unknown.

**Verified closures and retained invariants**
- **C10/DC-54:** `spec-r22.md:20-24,64,94,164,264,304` separates uncertain increments from search-visible acked counts. Reviewed repeated uncertainty, restart/reopen reconciliation, disk-present eligibility and disk-absent discard. The two-session oracle falsifies premature exposure without falsely claiming rollback.
- **DC-49/DC-52:** `:30,72,182-186` preserves resource-qualified transitive retention-or-original fallback, including embedded cross-resource references; independently checked the fixture at `internal/catalog/schema_validation_test.go:176`.
- Owner C1 remains limited to gh18 AC3/AC4. Reviewed ticket correspondence, R→AC→T mappings, both projections, serialized task ownership, negative/integration oracles and rollback. No new third-party packages are proposed; dependency-file changes are prohibited.

**Coverage/limits:** Static specification review using the candidate-bound CodeReviewer observation, repair map and source spot-checks—not its verdict as closure evidence. No implementation tests ran or hashes were recomputed. C11 leaves T2/T3/T4 observability acceptance incomplete; no approvals or records were modified. Renew affected candidate-bound reviews after amendment. If the substantive observability disagreement remains unresolved, request coordinator escalation to configured non-OpenAI `spec_critic_escalated`. User checkpoints still govern execution.