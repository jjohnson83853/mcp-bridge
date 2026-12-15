### Verdict
REVISE

Spec ID: discovery-enrichment-closure
Revision: r21
Findings by ID: C10

**C10 — MAJOR; high confidence — DC-40 permits boost after a storage write failure without owner authorization.**

Sources: `.omp/artifacts/declosure/spec-r21.md:24,88,162,235`; `tickets/gh17.md` AC-5.

GH17 requires storage read/write failure to “degrade to no boost.” DC-40 instead explicitly applies the increment after a post-rename directory-sync failure. AC11 acknowledges that the failed increment may appear. The supplied owner confirmation authorizes narrowing **gh18 AC3/AC4**, not gh17 AC5.

**Counterexample:** two sessions have last tool A. Session 1 successfully calls B; transition publication renames the file, then directory sync fails. DC-40 applies A→B in memory. Session 2 searches and receives a boost attributable to that failed write. The search succeeds, but the required no-boost degradation does not hold.

The underlying uncertain-commit diagnosis is correct: `internal/storage/store.go:253-277` renames before syncing the directory. However, preserving possibly committed storage state does not require exposing it immediately to ranking.

**Minimal amendment:** separate uncertain persistence state from ranking eligibility; suppress affected boosts until successful reconciliation establishes usable state. Retain truthful uncertain-commit reporting and never claim disk rollback. Reconcile R8, Design, T2, AC11 and operational verification; add a deterministic post-rename-failure search oracle. Alternatively, changing gh17 AC5 requires explicit owner confirmation and renewed reviews.

This is an adjacent acceptance/authority defect in DC-40, not reopening C9/DC-52. Earlier-miss reason is unknown.

**Verified closures**
- **C9/DC-52:** `:108,164,253` now cover embedded-resource retention transitively, both directions, URI/anchor/dynamic-anchor forms, resource-qualified identity, unrelated same-name pruning, and unsafe-resolution fallback. Checked against `internal/catalog/schema_validation_test.go:172-176`.
- **DC-53:** both projections (`:180,288`) restore AC4↔T4 ownership and current review paths; `:207,330` identify r21.
- Owner C1 narrowing remains explicit.

**Coverage/limits:** Static R→AC→T, W09E lifecycle/shared-state and repair assessment; observability emission/scraping tests and documented operational exceptions; rollback and negative/integration oracles. No new third-party packages proposed. No tests ran or hashes recomputed. Source-search timeout was bypassed using identified direct source anchors.

T2/T4 cannot establish unchanged gh17 AC5 as written. Amend and renew affected candidate-bound reviews. Request coordinator escalation to configured non-OpenAI `spec_critic_escalated` for the substantive contract disagreement with the supplied approval. No files, approvals or gate records changed.